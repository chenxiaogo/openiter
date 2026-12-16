package model

import (
	"strings"
	"testing"
)

// 停用清单要能精确命中、去重去空，且不影响未列出的工具。
func TestAssistantConfigDisabledTools(t *testing.T) {
	cfg := AssistantConfig{DisabledTools: []string{"openiter_decide", " openiter_decide ", "", "mcp_docs_search"}}
	cfg.Normalize()

	if len(cfg.DisabledTools) != 2 {
		t.Fatalf("去重去空后应为 2 条，实际 %v", cfg.DisabledTools)
	}
	if !cfg.ToolDisabled("openiter_decide") {
		t.Fatal("openiter_decide 应被停用")
	}
	if !cfg.ToolDisabled("mcp_docs_search") {
		t.Fatal("mcp_docs_search 应被停用")
	}
	if cfg.ToolDisabled("openiter_list_runs") {
		t.Fatal("未列出的工具不应被停用")
	}
	// 空配置不应误伤任何工具。
	empty := AssistantConfig{}
	empty.Normalize()
	if empty.ToolDisabled("openiter_decide") {
		t.Fatal("空停用清单不应停用任何工具")
	}
}

// 会话内勾选的技能要精确命中，且不受启用开关影响；未勾选时返回空串表示沿用默认。
func TestAssistantConfigSkillsTextByID(t *testing.T) {
	cfg := AssistantConfig{Skills: []AssistantSkill{
		{ID: "a", Name: "技能A", Content: "内容A", Enabled: true},
		{ID: "b", Name: "技能B", Content: "内容B", Enabled: false},
		{ID: "c", Name: "空内容", Content: "", Enabled: true},
	}}
	if got := cfg.SkillsTextByID(nil); got != "" {
		t.Fatalf("未勾选时应返回空串，实际 %q", got)
	}
	if got := cfg.SkillsTextByID([]string{" a ", "c", "missing"}); !strings.Contains(got, "内容A") || strings.Contains(got, "内容B") {
		t.Fatalf("应只命中勾选的 a，实际 %q", got)
	}
	if got := cfg.SkillsTextByID([]string{"b"}); !strings.Contains(got, "内容B") {
		t.Fatalf("显式勾选应忽略启用开关，实际 %q", got)
	}
}

// 工具清单要与实际注册给模型的工具同名，否则界面上关不掉。
func TestAssistantToolCatalogMatchesMCPTools(t *testing.T) {
	catalog := AssistantToolCatalog()
	if len(catalog) == 0 {
		t.Fatal("工具清单为空")
	}
	names := map[string]bool{}
	for _, tool := range catalog {
		if tool.Name == "" || tool.Description == "" {
			t.Fatalf("工具信息不完整：%+v", tool)
		}
		if names[tool.Name] {
			t.Fatalf("工具重复：%s", tool.Name)
		}
		names[tool.Name] = true
	}
	// 已知的只读工具与写工具都应在清单里，且风险标注正确。
	for _, want := range []struct{ name, risk string }{
		{"openiter_list_workflows", ""},
		{"openiter_list_runs", ""},
		{"openiter_get_run", ""},
		{"openiter_create_work_item", "high"},
	} {
		if !names[want.name] {
			t.Fatalf("缺少工具 %s", want.name)
		}
		for _, tool := range catalog {
			if tool.Name == want.name && tool.Risk != want.risk {
				t.Fatalf("%s 风险=%q 期望 %q", want.name, tool.Risk, want.risk)
			}
		}
	}
}

// 运维主机与本机项目工具必须带权限码，且权限码都要能在权限目录里查到，
// 否则运行时会因为未知权限码而永远拒绝，或界面标注与实际校验不一致。
func TestAssistantToolPermissionsAreValid(t *testing.T) {
	valid := map[string]bool{}
	for _, permission := range AllPermissions() {
		valid[permission.Code] = true
	}
	want := map[string]string{
		"openiter_list_hosts":      "integration:view",
		"openiter_exec_host":       "integration:edit",
		"openiter_list_host_files": "integration:view",
		"openiter_read_host_file":  "integration:view",
		"openiter_write_host_file": "integration:edit",
		"openiter_list_files":      "work:view",
		"openiter_read_file":       "work:view",
		"openiter_write_file":      "work:create",
		"openiter_run_script":      "work:create",
		"openiter_playwright":      "work:create",
	}
	for name, code := range want {
		if got := AssistantToolPermission(name); got != code {
			t.Fatalf("%s 权限码=%q 期望 %q", name, got, code)
		}
	}
	for _, tool := range AssistantToolCatalog() {
		if tool.Permission != "" && !valid[tool.Permission] {
			t.Fatalf("%s 的权限码 %q 不在权限目录中", tool.Name, tool.Permission)
		}
	}
}
