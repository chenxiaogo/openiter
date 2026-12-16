package handler

import (
	"testing"
)

// 停用的工具不应注册给模型；未停用的工具保持原样与顺序。
func TestFilterDisabledTools(t *testing.T) {
	tools := []MCPTool{
		{Name: "openiter_list_workflows"},
		{Name: "openiter_decide"},
		{Name: "openiter_list_runs"},
		{Name: "mcp_docs_search"},
	}
	cfg := AssistantConfig{DisabledTools: []string{"openiter_decide", "mcp_docs_search"}}

	kept := filterDisabledTools(tools, cfg)
	if len(kept) != 2 {
		t.Fatalf("过滤后应剩 2 个，实际 %d：%+v", len(kept), kept)
	}
	if kept[0].Name != "openiter_list_workflows" || kept[1].Name != "openiter_list_runs" {
		t.Fatalf("保留的工具或顺序不对：%+v", kept)
	}

	// 空清单不做任何过滤，且返回原始切片（避免无谓分配）。
	none := filterDisabledTools(tools, AssistantConfig{})
	if len(none) != len(tools) {
		t.Fatalf("空清单不应过滤，实际 %d", len(none))
	}
}
