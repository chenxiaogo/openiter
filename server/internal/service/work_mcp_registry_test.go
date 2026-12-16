package service

import (
	"strings"
	"testing"
)

// TestEveryDeclaredToolIsCallable 是「孤儿工具」的守门测试：
// MCPTools() 里声明的每个工具，都必须在 CallToolScoped 里有对应分支。
// 否则模型会看到这个工具、调用它，然后收到「未知工具」——比不声明更糟。
func TestEveryDeclaredToolIsCallable(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()
	for _, tool := range app.MCPTools() {
		// 参数故意留空：这里只关心「有没有分支」，不关心业务校验。
		// 真正的错误（缺参数/任务不存在）和「未知工具」能区分开。
		_, err := app.CallToolScoped(user, tool.Name, map[string]any{}, ChatScope{ID: "all", Kind: "all"})
		if err != nil && strings.Contains(err.Error(), "未知工具") {
			t.Errorf("工具 %s 已声明但 CallToolScoped 没有实现分支", tool.Name)
		}
	}
}

// TestDeclaredToolsHavePermissionMapping 保证每个工具都能被权限表覆盖：
// 没登记的工具在对话链路里会被判成「当前会话没有注册此工具」而静默失效。
func TestDeclaredToolsHavePermissionMapping(t *testing.T) {
	app := newBlockTestApp(t)
	// chat.go 的 boardTools 是本包之外的表，这里用一份镜像校验关键项，
	// 真正的一致性由 handler 包的测试保证。
	mapped := map[string]bool{
		"openiter_list_issues": true, "openiter_dispatch_issue": true,
		"openiter_review_issue": true, "openiter_update_issue": true,
		"openiter_move_issue": true, "openiter_comment_issue": true,
		"openiter_split_issue": true, "openiter_distill_issue": true,
		"openiter_list_inbox": true, "openiter_list_squads": true,
		"openiter_save_squad": true, "openiter_route_issue": true,
		"openiter_list_autopilots": true, "openiter_save_autopilot": true,
		"openiter_list_skills": true, "openiter_save_skill": true,
		"openiter_issue_usage": true, "openiter_issue_logs": true,
		"openiter_list_worktrees": true, "openiter_list_artifacts": true,
	}
	for _, tool := range app.MCPTools() {
		// 工作流类工具（list_workflows/get_run/list_runs/create_work_item/start_run/decide）
		// 由非看板分支处理，不在 boardTools 里，跳过。
		if strings.HasPrefix(tool.Name, "openiter_list_workflows") ||
			tool.Name == "openiter_get_run" || tool.Name == "openiter_list_runs" ||
			tool.Name == "openiter_create_work_item" || tool.Name == "openiter_start_run" ||
			tool.Name == "openiter_decide" {
			continue
		}
		if !mapped[tool.Name] {
			t.Errorf("工具 %s 未登记到权限表 boardTools，对话链路会静默失效", tool.Name)
		}
	}
}
