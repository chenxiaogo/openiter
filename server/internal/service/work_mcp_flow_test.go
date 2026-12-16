package service

import (
	"strings"
	"testing"

	"openiter/internal/model"
)

// 补齐「AI 说了就要做到」的看板闭环工具：改单、挪状态、评论交接、拆子任务、看收件箱、沉淀经验。
// 这些工具此前缺失，导致助手只能口头答应而无法落库——这是用户反馈的断点。
func TestMCPWorkIssueFlowTools(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()
	issue := model.WorkIssue{
		ID: "issue-flow", Title: "原始标题", Body: "原始描述", State: model.IssueBacklog,
		Assignee: "codex", Space: user.Space, Owner: user.Name,
	}
	if err := app.Update(func(d *Data) error {
		d.WorkIssues[issue.ID] = issue
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// update：只改标题与优先级，其余字段必须保持原值（不能被整体覆盖清空）。
	out, err := app.CallTool(user, "openiter_update_issue", map[string]any{
		"issueId": "issue-flow", "title": "新标题", "priority": "P0",
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !strings.Contains(out, "已更新") {
		t.Fatalf("update output: %s", out)
	}
	data, _ := app.Data()
	updated := data.WorkIssues["issue-flow"]
	if updated.Title != "新标题" || updated.Priority != "P0" {
		t.Fatalf("update 未生效：%+v", updated)
	}
	// 关键：未传的 body / assignee 必须保留，否则「只改标题」会把描述清空。
	if updated.Body != "原始描述" || updated.Assignee != "codex" {
		t.Fatalf("未传字段被清空：body=%q assignee=%q", updated.Body, updated.Assignee)
	}

	// update：无任何可改字段时应明确报错，而不是静默成功。
	if _, err := app.CallTool(user, "openiter_update_issue", map[string]any{"issueId": "issue-flow"}); err == nil {
		t.Fatal("没有任何修改字段时应报错")
	}

	// move：待规划 → 待评审。
	if _, err := app.CallTool(user, "openiter_move_issue", map[string]any{"issueId": "issue-flow", "state": "review"}); err != nil {
		t.Fatalf("move: %v", err)
	}
	data, _ = app.Data()
	if data.WorkIssues["issue-flow"].State != model.IssueReview {
		t.Fatalf("move 未生效：%s", data.WorkIssues["issue-flow"].State)
	}
	// 进入评审应产生收件箱提醒（list_inbox 要能看到）。
	inboxOut, err := app.CallTool(user, "openiter_list_inbox", nil)
	if err != nil {
		t.Fatalf("list_inbox: %v", err)
	}
	if !strings.Contains(inboxOut, "issue-flow") {
		t.Fatalf("进入评审后收件箱应包含该任务：%s", inboxOut)
	}

	// comment：追加评论后应落库，且能在任务详情里读到。
	if _, err := app.CallTool(user, "openiter_comment_issue", map[string]any{
		"issueId": "issue-flow", "content": "请补充回归测试",
	}); err != nil {
		t.Fatalf("comment: %v", err)
	}
	_, comments, err := app.WorkIssue(user, "issue-flow")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, comment := range comments {
		if strings.Contains(comment.Content, "请补充回归测试") {
			found = true
		}
	}
	if !found {
		t.Fatalf("评论未落库：%+v", comments)
	}

	// split：拆成两个有序子任务。
	out, err = app.CallTool(user, "openiter_split_issue", map[string]any{
		"issueId": "issue-flow", "parts": "1. 补测试用例\n2. 更新文档",
	})
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if !strings.Contains(out, "2 个子任务") {
		t.Fatalf("split output: %s", out)
	}
	data, _ = app.Data()
	children := 0
	for _, item := range data.WorkIssues {
		if item.ParentID == "issue-flow" {
			children++
		}
	}
	if children != 2 {
		t.Fatalf("子任务数量应为 2，got %d", children)
	}

	// distill：只允许对已完成任务沉淀经验，未完成时要给出明确原因。
	if _, err := app.CallTool(user, "openiter_distill_issue", map[string]any{"issueId": "issue-flow"}); err == nil {
		t.Fatal("未完成任务不应能沉淀经验")
	}
}

// 只读模式必须拦住全部写工具：新增工具后若漏登记，外部 MCP 客户端能在只读模式改任务。
func TestMCPReadOnlyBlocksAllBoardWrites(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()
	writes := []string{
		"openiter_create_issue", "openiter_update_issue", "openiter_move_issue",
		"openiter_comment_issue", "openiter_split_issue", "openiter_distill_issue",
		"openiter_dispatch_issue", "openiter_review_issue",
	}
	for _, name := range writes {
		_, err := app.MCPDispatch(MCPRequest{
			Method: "tools/call",
			Params: map[string]any{"name": name, "arguments": map[string]any{}},
		}, true, user)
		if err == nil || !strings.Contains(err.Error(), "只读") {
			t.Fatalf("%s 应在只读模式下被拦截，got %v", name, err)
		}
	}
}
