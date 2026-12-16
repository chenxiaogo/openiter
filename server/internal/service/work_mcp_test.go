package service

import (
	"strings"
	"testing"

	"openiter/internal/model"
)

// 助手看板工具：list_issues 只读列出；dispatch/review 走既有闸门（阻塞/评审门禁）。
func TestMCPWorkIssuesTools(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()
	running := model.WorkIssue{ID: "issue-r", Title: "执行中的任务", State: model.IssueRunning, Assignee: "codex", Space: user.Space, Owner: user.Name}
	blocked := model.WorkIssue{ID: "issue-b", Title: "被阻塞任务", State: model.IssueTodo, Assignee: "codex", BlockedBy: []string{"issue-r"}, Space: user.Space, Owner: user.Name}
	if err := app.Update(func(d *Data) error {
		d.WorkIssues[running.ID] = running
		d.WorkIssues[blocked.ID] = blocked
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// list：全部可见，阻塞任务带标记。
	out, err := app.CallTool(user, "openiter_list_issues", nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "issue-r") || !strings.Contains(out, "阻塞") {
		t.Fatalf("list output incomplete: %s", out)
	}
	// list：按状态过滤。
	out, err = app.CallTool(user, "openiter_list_issues", map[string]any{"state": "todo"})
	if err != nil || !strings.Contains(out, "issue-b") || strings.Contains(out, "issue-r") {
		t.Fatalf("filtered list wrong: %s, %v", out, err)
	}

	// dispatch：被阻塞的任务拒绝。
	if _, err := app.CallTool(user, "openiter_dispatch_issue", map[string]any{"issueId": "issue-b"}); err == nil || !strings.Contains(err.Error(), "阻塞") {
		t.Fatalf("blocked dispatch should fail: %v", err)
	}

	// review：approved 参数非法拒绝。
	if _, err := app.CallTool(user, "openiter_review_issue", map[string]any{"issueId": "issue-r", "approved": "yes"}); err == nil {
		t.Fatal("invalid approved should fail")
	}
	// review：驳回=需求不做，任务关闭（reviewNote 提供默认文案）。
	out, err = app.CallTool(user, "openiter_review_issue", map[string]any{"issueId": "issue-r", "approved": "false", "note": ""})
	if err != nil || !strings.Contains(out, "驳回") {
		t.Fatalf("reject: %s, %v", out, err)
	}
	data, _ := app.Data()
	if data.WorkIssues["issue-r"].State != model.IssueCancelled {
		t.Fatalf("rejected issue should be cancelled, got %s", data.WorkIssues["issue-r"].State)
	}
	// 把 issue-r 恢复成 review 态，供下一步「通过」用例。
	if err := app.Update(func(d *Data) error {
		issue := d.WorkIssues["issue-r"]
		issue.State = model.IssueReview
		d.WorkIssues["issue-r"] = issue
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// review：通过关闭。
	out, err = app.CallTool(user, "openiter_review_issue", map[string]any{"issueId": "issue-r", "approved": "true"})
	if err != nil || !strings.Contains(out, "通过关闭") {
		t.Fatalf("approve: %s, %v", out, err)
	}
	// 通过后解除阻塞：issue-b 不再被阻塞。
	data, _ = app.Data()
	if len(data.WorkIssues["issue-b"].BlockedBy) != 0 {
		t.Fatalf("blocker should be cleared: %v", data.WorkIssues["issue-b"].BlockedBy)
	}
}

// AssigneeLabel：空=平台助手，已知执行器给可读名，未知原样返回。
func TestWorkIssueAssigneeLabel(t *testing.T) {
	cases := map[string]string{"": "平台助手", "codex": "Codex CLI", "mystery": "mystery"}
	for assignee, want := range cases {
		if got := (model.WorkIssue{Assignee: assignee}).AssigneeLabel(); got != want {
			t.Fatalf("assignee %q label = %q, want %q", assignee, got, want)
		}
	}
}
