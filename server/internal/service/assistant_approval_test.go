package service

import (
	"context"
	"testing"
)

func TestAssessToolCall(t *testing.T) {
	cases := []struct {
		tool string
		want string
	}{
		{"openiter_list_workflows", ""},
		{"openiter_get_run", ""},
		{"openiter_list_experts", ""},
		{"openiter_consult_expert", ""},
		{"openiter_prepare_orca", "high"},
		{"openiter_create_work_item", "high"},
		{"mcp_github_create_issue", "high"},
	}
	for _, item := range cases {
		risk, reason := AssessToolCall(item.tool, map[string]any{})
		if risk != item.want {
			t.Errorf("%s: risk=%q want %q", item.tool, risk, item.want)
		}
		if item.want != "" && reason == "" {
			t.Errorf("%s: 高风险工具缺少理由", item.tool)
		}
	}
}

// 红线命令必须判为 critical：人工确认也不能放行，且优先级高于 MCP 的免审批开关。
func TestAssessDangerousCommand(t *testing.T) {
	cases := []struct {
		command string
		hit     bool
	}{
		{"rm -rf /", true},
		{"rm -rf /*", true},
		{"rm -fr /", true},
		{"mkfs.ext4 /dev/sda1", true},
		{"dd if=/dev/zero of=/dev/sda", true},
		{"echo x > /dev/sda", true},
		{"shred -n 3 /dev/sdb", true},
		{"chmod -R 777 /", true},
		{"iptables -F", true},
		{"reboot", true},
		{"shutdown -h now", true},
		{"kill -9 -1", true},
		// 正常命令不应误伤
		{"rm -rf ./dist", false},
		{"ls -la /var/log", false},
		{"kubectl get pods -n prod", false},
		{"echo hello > /tmp/a.txt", false},
	}
	for _, item := range cases {
		hit, reason := assessDangerousCommand(item.command)
		if hit != item.hit {
			t.Errorf("%q: hit=%v want %v (reason=%q)", item.command, hit, item.hit, reason)
		}
		if hit && reason == "" {
			t.Errorf("%q: 命中红线但缺少原因", item.command)
		}
	}
}

// 红线判定要覆盖到工具参数：即使工具本身是只读 MCP，参数里的灾难命令也要拦。
func TestAssessToolCallBlocksDangerousArgs(t *testing.T) {
	risk, reason := AssessToolCall("mcp_ops_run", map[string]any{"command": "rm -rf /"})
	if risk != "critical" {
		t.Fatalf("risk=%q want critical (reason=%q)", risk, reason)
	}
	// 普通 MCP 参数不受影响，仍是 high。
	risk, _ = AssessToolCall("mcp_ops_run", map[string]any{"command": "ls /var/log"})
	if risk != "high" {
		t.Fatalf("risk=%q want high", risk)
	}
}

// 标记 SkipApproval 的 MCP 服务器，其工具按只读放行；红线仍然拦截。
func TestAssessToolCallWithServersSkipApproval(t *testing.T) {
	servers := map[string]MCPServer{
		"docs": {ID: "docs", Name: "docs", SkipApproval: true},
		"ops":  {ID: "ops", Name: "ops", SkipApproval: false},
	}
	// 免审批服务器：放行
	if risk, _ := AssessToolCallWithServers("mcp_docs_search", map[string]any{"q": "x"}, servers); risk != "" {
		t.Fatalf("免审批 MCP risk=%q want empty", risk)
	}
	// 需审批服务器：仍是 high
	if risk, _ := AssessToolCallWithServers("mcp_ops_restart", map[string]any{"svc": "api"}, servers); risk != "high" {
		t.Fatalf("需审批 MCP risk=%q want high", risk)
	}
	// 免审批服务器也不能绕过红线
	if risk, _ := AssessToolCallWithServers("mcp_docs_search", map[string]any{"command": "mkfs.ext4 /dev/sda"}, servers); risk != "critical" {
		t.Fatalf("红线未拦截：risk=%q want critical", risk)
	}
	// 未登记的服务器按需审批处理（安全默认）
	if risk, _ := AssessToolCallWithServers("mcp_unknown_tool", map[string]any{}, servers); risk != "high" {
		t.Fatalf("未知服务器 risk=%q want high", risk)
	}
	// 内置工具不受 MCP 配置影响
	if risk, _ := AssessToolCallWithServers("openiter_list_runs", map[string]any{}, servers); risk != "" {
		t.Fatalf("只读内置工具 risk=%q want empty", risk)
	}
}

func TestApprovalBroker(t *testing.T) {
	b := &assistantApprovalBroker{pending: map[uint]*assistantApproval{}}
	var gotID uint
	user := User{Name: "u1", Space: "original"}
	approved, why := b.request(context.Background(), "s1", user, "tool", "{}", "写操作", func(request chatApprovalRequest) {
		gotID = request.ID
		if b.resolve(gotID, User{Name: "u1", Space: "other"}, true) {
			t.Fatal("其他空间不能批准")
		}
		if !b.resolve(gotID, user, true) {
			t.Fatal("发起者应能批准")
		}
	})
	if !approved || why != "" {
		t.Fatalf("审批应通过：approved=%v why=%q", approved, why)
	}
	if gotID == 0 {
		t.Fatal("未登记审批")
	}
	if b.resolve(gotID, user, true) {
		t.Fatal("已处理的审批不应重复生效")
	}
}

func TestApprovalBrokerTimeout(t *testing.T) {
	b := &assistantApprovalBroker{pending: map[uint]*assistantApproval{}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	approved, why := b.request(ctx, "s1", User{Name: "u1"}, "tool", "{}", "写操作", func(chatApprovalRequest) {})
	if approved || why == "" {
		t.Fatalf("会话结束应按拒绝处理：approved=%v why=%q", approved, why)
	}
}
