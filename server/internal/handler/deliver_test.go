package handler

import (
	"strings"
	"testing"
)

// 自然语言入口不应强迫用户手填验收标准：留空时按描述自动兜底。
func TestDefaultAcceptance(t *testing.T) {
	bug := defaultAcceptance(Intent{Title: "订单列表偶发空白", Type: "bug"})
	if !strings.Contains(bug, "不再复现") || !strings.Contains(bug, "订单列表偶发空白") {
		t.Fatalf("bug acceptance = %q", bug)
	}
	req := defaultAcceptance(Intent{Title: "加筛选", Type: "requirement"})
	if !strings.Contains(req, "自动化测试") || !strings.Contains(req, "加筛选") {
		t.Fatalf("requirement acceptance = %q", req)
	}
	// 标题为空时退回描述，不能产出空串。
	fallback := defaultAcceptance(Intent{Description: "只有描述没有标题", Type: "requirement"})
	if strings.TrimSpace(fallback) == "" {
		t.Fatal("acceptance empty when only description provided")
	}
	// 超长标题要截断，避免兜底文案过长。
	long := defaultAcceptance(Intent{Title: strings.Repeat("长", 200), Type: "requirement"})
	if len([]rune(long)) > 120 {
		t.Fatalf("acceptance too long: %d runes", len([]rune(long)))
	}
}

// Intent 类型与工作流错配时应自动换到同框架下的兄弟工作流，而不是直接失败。
func TestPickSiblingWorkflow(t *testing.T) {
	flows := map[string]Workflow{
		"openspec-requirement": {ID: "openspec-requirement", Framework: "openspec", Type: "requirement"},
		"openspec-bug":         {ID: "openspec-bug", Framework: "openspec", Type: "bug"},
	}
	sibling, ok := pickSiblingWorkflow(flows, flows["openspec-requirement"], "bug")
	if !ok || sibling.ID != "openspec-bug" {
		t.Fatalf("sibling = %+v, ok = %v", sibling, ok)
	}
	// 框架下没有对应类型时返回 false，由上层给出可操作提示。
	if _, ok := pickSiblingWorkflow(flows, flows["openspec-requirement"], "epic"); ok {
		t.Fatal("matched a non-existent type")
	}
}

// 工作流审批模式与 AI 助手同口径：默认逐步审批，放宽到全权执行需要管理员。
func TestRunApprovalModePolicy(t *testing.T) {
	cases := []struct{ requested, configured, role, want string }{
		{"", "", "member", "manual"},
		{"manual", "", "admin", "manual"},
		{"full_access", "", "member", "manual"},
		{"full_access", "", "admin", "full_access"},
		{"full_access", "", "superadmin", "full_access"},
		{"full_access", "manual", "owner", "full_access"},
		{"full_access", "full_access", "member", "full_access"},
	}
	for _, item := range cases {
		got := RunApprovalMode(item.requested, item.configured, item.role)
		if got != item.want {
			t.Fatalf("RunApprovalMode(%q,%q,%q)=%q 期望 %q", item.requested, item.configured, item.role, got, item.want)
		}
	}
}

func TestIntentTypeName(t *testing.T) {
	if got := intentTypeName("bug"); got != "缺陷" {
		t.Fatalf("bug name = %q", got)
	}
	if got := intentTypeName("requirement"); got != "需求" {
		t.Fatalf("requirement name = %q", got)
	}
	if got := intentTypeName(""); got != "需求" {
		t.Fatalf("empty name = %q", got)
	}
}
