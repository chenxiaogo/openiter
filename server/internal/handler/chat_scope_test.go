package handler

import (
	"strings"
	"testing"
	"time"
)

func TestChatScopesBuildAndResolve(t *testing.T) {
	data := Data{
		Configs: map[string]Config{"dev": {ID: "dev", Name: "开发环境", Kind: "environment"}},
		Workflows: map[string]Workflow{
			"openspec-requirement": {ID: "openspec-requirement", Name: "需求交付"},
		},
		Runs: map[string]Run{
			"run-1": {ID: "run-1", Space: "研发体验空间", Workflow: "openspec-requirement", Environment: "dev", Intent: Intent{Title: "CSV 导出"}, Created: time.Now()},
			"run-2": {ID: "run-2", Space: "其它空间", Workflow: "openspec-requirement", Intent: Intent{Title: "越权运行"}},
		},
	}
	scopes := BuildChatScopes(data, "研发体验空间")
	ids := map[string]bool{}
	for _, scope := range scopes {
		ids[scope.ID] = true
	}
	for _, want := range []string{"all", "workflow:openspec-requirement", "environment:dev", "run:run-1"} {
		if !ids[want] {
			t.Fatalf("作用域缺失 %q：%+v", want, scopes)
		}
	}
	if ids["run:run-2"] {
		t.Fatal("不应暴露其它空间运行记录")
	}
	scope, err := ResolveChatScope(data, "研发体验空间", "workflow:openspec-requirement")
	if err != nil || scope.Kind != "workflow" || !strings.Contains(scope.Prompt(), "需求交付") {
		t.Fatalf("解析工作流作用域失败：%+v %v", scope, err)
	}
	if _, err := ResolveChatScope(data, "研发体验空间", "run:run-2"); err == nil {
		t.Fatal("越权作用域未拒绝")
	}
	if _, err := ResolveChatScope(data, "研发体验空间", "bogus:x"); err == nil {
		t.Fatal("无效作用域未拒绝")
	}
	all, err := ResolveChatScope(data, "研发体验空间", "")
	if err != nil || all.Kind != "all" || all.Prompt() != "" {
		t.Fatalf("空作用域应回落全部：%+v %v", all, err)
	}
}

func TestChatApprovalModePolicy(t *testing.T) {
	cases := []struct{ requested, configured, role, want string }{
		{"", "manual", "developer", "manual"},
		{"full_access", "manual", "developer", "manual"},
		{"full_access", "manual", "admin", "full_access"},
		{"manual", "full_access", "admin", "manual"},
		{"", "full_access", "developer", "full_access"},
	}
	for _, item := range cases {
		got := ChatApprovalMode(item.requested, item.configured, item.role)
		if got != item.want {
			t.Fatalf("ChatApprovalMode(%q,%q,%q)=%q 期望 %q", item.requested, item.configured, item.role, got, item.want)
		}
	}
}
