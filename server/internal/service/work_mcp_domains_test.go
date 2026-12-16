package service

import (
	"strings"
	"testing"

	"openiter/internal/model"
)

// 此前 AI 完全触达不到的能力域：小队 / 定时任务 / Playbook / 用量 / 日志 / 工作树 / 产物。
// 用户说「建个小队」「每天九点跑一次」「看看这任务花了多少」时助手只能拒绝，
// 这就是「能力孤儿」——后端有实现，但没有任何工具入口。
func TestMCPDomainToolsSquadAndAutopilot(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()

	// 小队：新建 → 列表 → 更新。
	out, err := app.CallTool(user, "openiter_save_squad", map[string]any{
		"name": "交付小队", "purpose": "负责前端交付",
		"members": "codex,claude", "leader": "codex",
	})
	if err != nil {
		t.Fatalf("save_squad: %v", err)
	}
	if !strings.Contains(out, "交付小队") || !strings.Contains(out, "2 名成员") {
		t.Fatalf("save_squad output: %s", out)
	}
	listOut, err := app.CallTool(user, "openiter_list_squads", nil)
	if err != nil || !strings.Contains(listOut, "交付小队") || !strings.Contains(listOut, "leader=codex") {
		t.Fatalf("list_squads: %s, %v", listOut, err)
	}
	// 成员为空必须拒绝，不能建出一个永远路由不到人的小队。
	if _, err := app.CallTool(user, "openiter_save_squad", map[string]any{"name": "空小队", "members": " "}); err == nil {
		t.Fatal("没有成员时应拒绝")
	}

	// 定时任务：新建 → 列表。
	out, err = app.CallTool(user, "openiter_save_autopilot", map[string]any{
		"name": "每日巡检", "schedule": "0 9 * * 1-5", "prompt": "检查失败任务", "enabled": "true",
	})
	if err != nil {
		t.Fatalf("save_autopilot: %v", err)
	}
	if !strings.Contains(out, "每日巡检") || !strings.Contains(out, "已启用") {
		t.Fatalf("save_autopilot output: %s", out)
	}
	listOut, err = app.CallTool(user, "openiter_list_autopilots", nil)
	if err != nil || !strings.Contains(listOut, "每日巡检") || !strings.Contains(listOut, "0 9 * * 1-5") {
		t.Fatalf("list_autopilots: %s, %v", listOut, err)
	}
	// cron 非法必须拒绝（后端 SaveWorkAutopilot 会校验）。
	if _, err := app.CallTool(user, "openiter_save_autopilot", map[string]any{"name": "坏调度", "schedule": "bad", "prompt": "x"}); err == nil {
		t.Fatal("非法 cron 应被拒绝")
	}
}

func TestMCPDomainToolsPlaybookAndObservability(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()
	issue := model.WorkIssue{
		ID: "issue-dom", Title: "登录审计", State: model.IssueDone,
		Assignee: "codex", Space: user.Space, Owner: user.Name,
	}
	if err := app.Update(func(d *Data) error {
		d.WorkIssues[issue.ID] = issue
		d.WorkRunLog["log-1"] = model.WorkRunLog{
			ID: "log-1", IssueID: issue.ID, Executor: "codex",
			Kind: "tool", Name: "go test", Detail: "全部通过", Status: "ok",
		}
		d.WorkWorktrees["wt-1"] = model.WorkWorktree{
			ID: "wt-1", IssueID: issue.ID, Executor: "codex", Branch: "wt-1",
			Status: "ready", Variant: "保守修复", Space: user.Space, Owner: user.Name,
		}
		d.WorkArtifacts["art-1"] = model.WorkArtifact{
			ID: "art-1", Name: "审计报告", ContentType: "text/markdown", Content: "# 报告",
			IssueID: issue.ID, Space: user.Space, Owner: user.Name,
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Playbook：新建 → 列表。
	out, err := app.CallTool(user, "openiter_save_skill", map[string]any{
		"name": "登录审计经验", "content": "先查失败日志再补计数", "tags": "codex",
	})
	if err != nil || !strings.Contains(out, "登录审计经验") {
		t.Fatalf("save_skill: %s, %v", out, err)
	}
	listOut, err := app.CallTool(user, "openiter_list_skills", nil)
	if err != nil || !strings.Contains(listOut, "登录审计经验") {
		t.Fatalf("list_skills: %s, %v", listOut, err)
	}

	// 观测：用量 / 日志 / 工作树 / 产物 都要能读到。
	usageOut, err := app.CallTool(user, "openiter_issue_usage", map[string]any{"issueId": issue.ID})
	if err != nil || !strings.Contains(usageOut, issue.ID) {
		t.Fatalf("issue_usage: %s, %v", usageOut, err)
	}
	logsOut, err := app.CallTool(user, "openiter_issue_logs", map[string]any{"issueId": issue.ID})
	if err != nil || !strings.Contains(logsOut, "go test") {
		t.Fatalf("issue_logs: %s, %v", logsOut, err)
	}
	treeOut, err := app.CallTool(user, "openiter_list_worktrees", map[string]any{"issueId": issue.ID})
	if err != nil || !strings.Contains(treeOut, "保守修复") {
		t.Fatalf("list_worktrees: %s, %v", treeOut, err)
	}
	artOut, err := app.CallTool(user, "openiter_list_artifacts", map[string]any{"issueId": issue.ID})
	if err != nil || !strings.Contains(artOut, "审计报告") {
		t.Fatalf("list_artifacts: %s, %v", artOut, err)
	}
}

// 新增写工具必须全部登记在 writeTools 里，否则只读模式会被绕过。
func TestWriteToolsCoversAllNewWrites(t *testing.T) {
	required := []string{
		"openiter_create_issue", "openiter_update_issue", "openiter_move_issue",
		"openiter_comment_issue", "openiter_split_issue", "openiter_distill_issue",
		"openiter_dispatch_issue", "openiter_review_issue",
		"openiter_save_squad", "openiter_route_issue",
		"openiter_save_autopilot", "openiter_save_skill",
	}
	for _, name := range required {
		if !writeTools[name] {
			t.Fatalf("%s 是写工具但未登记在 writeTools，只读模式会漏拦", name)
		}
	}
	// 反向：只读工具不能误登记成写工具，否则正常查询会被拦。
	for _, name := range []string{"openiter_list_issues", "openiter_list_inbox", "openiter_issue_usage", "openiter_list_skills", "openiter_list_squads", "openiter_list_autopilots"} {
		if writeTools[name] {
			t.Fatalf("%s 是只读工具却被登记为写工具", name)
		}
	}
}
