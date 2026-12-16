package handler

import "testing"

// TestDedupeToolsKeepsFirstOccurrence 上游网关要求 tools[].function.name 唯一，
// 重复会整请求 400（报 "Tool names must be unique"）。去重必须保序保留第一个。
func TestDedupeToolsKeepsFirstOccurrence(t *testing.T) {
	tools := []MCPTool{
		{Name: "openiter_list_issues", Description: "第一次出现的定义"},
		{Name: "openiter_start_run", Description: "第一次出现"},
		{Name: "openiter_list_issues", Description: "重复定义，应被丢弃"},
		{Name: "openiter_start_run", Description: "重复定义，应被丢弃"},
		{Name: "openiter_run_orca"},
	}
	got := dedupeTools(tools)
	if len(got) != 3 {
		t.Fatalf("去重后应剩 3 个工具，实际 %d：%+v", len(got), got)
	}
	wantOrder := []string{"openiter_list_issues", "openiter_start_run", "openiter_run_orca"}
	for i, name := range wantOrder {
		if got[i].Name != name {
			t.Fatalf("第 %d 个工具应为 %s，实际 %s", i, name, got[i].Name)
		}
	}
	if got[0].Description != "第一次出现的定义" {
		t.Fatalf("应保留第一次出现的定义，实际 %q", got[0].Description)
	}
}

// TestDedupeToolsDropsBlankNames 空名字工具无法被模型调用，直接剔除。
func TestDedupeToolsDropsBlankNames(t *testing.T) {
	got := dedupeTools([]MCPTool{{Name: "  "}, {Name: "openiter_list_runs"}, {Name: ""}})
	if len(got) != 1 || got[0].Name != "openiter_list_runs" {
		t.Fatalf("空名字应被剔除，实际 %+v", got)
	}
}

// TestPlatformToolsDoNotDuplicateBoardTools 复现真实故障场景：
// 看板任务会话先按白名单从 MCPTools 加了 openiter_start_run，
// 平台工具分支又把它加一次，导致上游 400。
func TestPlatformToolsDoNotDuplicateBoardTools(t *testing.T) {
	a := &Handler{}
	board := a.MCPTools()
	platform := a.platformChatTools()
	merged := append(append([]MCPTool{}, board...), platform...)
	deduped := dedupeTools(merged)
	count := 0
	for _, tool := range deduped {
		if tool.Name == "openiter_start_run" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("openiter_start_run 应只出现一次，实际 %d 次", count)
	}
	if len(deduped) == len(merged) {
		t.Fatal("合并后确实存在重名工具，去重没有生效")
	}
}
