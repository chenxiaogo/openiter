package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/model"
	"openiter/internal/store"
)

func newBlockTestApp(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: st, Shutdown: context.Background()}
}

// 被阻塞的任务不允许派发：前置未完成时报错并列出阻塞者标题。
func TestDispatchBlockedIssue(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()
	first := model.WorkIssue{ID: "issue-first", Title: "前置任务", State: model.IssueRunning, Assignee: "codex", Space: user.Space, Owner: user.Name}
	second := model.WorkIssue{ID: "issue-second", Title: "后继任务", State: model.IssueTodo, Assignee: "codex", BlockedBy: []string{"issue-first"}, Space: user.Space, Owner: user.Name}
	if err := app.Update(func(d *Data) error {
		d.WorkIssues[first.ID] = first
		d.WorkIssues[second.ID] = second
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// 无执行器环境派发必然失败，但报错应是「被阻塞」而非执行器错误——证明闸门先生效。
	_, err := app.DispatchWorkIssue(context.Background(), user, "issue-second")
	if err == nil || !strings.Contains(err.Error(), "阻塞") {
		t.Fatalf("blocked dispatch should fail with blocker info, got: %v", err)
	}
	// 前置完成后闸门放行（报错变为执行器不可用一类，不再是阻塞）。
	if err := app.Update(func(d *Data) error {
		first.State = model.IssueDone
		d.WorkIssues[first.ID] = first
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, err = app.DispatchWorkIssue(context.Background(), user, "issue-second")
	if err != nil && strings.Contains(err.Error(), "阻塞") {
		t.Fatalf("unblocked dispatch should pass the gate, got: %v", err)
	}
}

// 评审通过触发解除阻塞：后继任务收到收件箱提醒并自动派发尝试。
func TestReviewApprovalWakesBlocked(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()
	first := model.WorkIssue{ID: "issue-a", Title: "前置", State: model.IssueReview, Space: user.Space, Owner: user.Name}
	second := model.WorkIssue{ID: "issue-b", Title: "后继", State: model.IssueTodo, BlockedBy: []string{"issue-a"}, Space: user.Space, Owner: user.Name}
	if err := app.Update(func(d *Data) error {
		d.WorkIssues[first.ID] = first
		d.WorkIssues[second.ID] = second
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ReviewWorkIssue(user, "issue-a", true, ""); err != nil {
		t.Fatalf("review: %v", err)
	}
	fresh, _ := app.Data()
	after := fresh.WorkIssues["issue-b"]
	if len(after.BlockedBy) != 0 {
		t.Fatalf("blockedBy should be cleared, got %v", after.BlockedBy)
	}
	// 收件箱应有一条「阻塞已解除」提醒。
	found := false
	for _, item := range fresh.WorkInbox {
		if item.IssueID == "issue-b" && item.Kind == "blocked" {
			found = true
		}
	}
	if !found {
		t.Fatal("inbox wake notice missing")
	}
	// 等异步自动派发落地（无执行器时失败并留 failed 提醒，不影响断言解除本身）。
}
