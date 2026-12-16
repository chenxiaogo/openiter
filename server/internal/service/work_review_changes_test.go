package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/store"
)

// 驳回与需求澄清是两种独立结论：驳回按原需求重做，需求澄清修正需求后重做；
// 两者都退回待领取，但评审记录里的结论不同，且只有澄清会改需求。
func TestReviewWorkIssueRejectVersusClarify(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	user := model.User{Name: "alice", Space: "测试空间", Role: "admin", Active: true}
	app := &Service{Store: st, Shutdown: context.Background()}
	if err := app.Update(func(data *Data) error {
		data.WorkIssues["issue-reject"] = model.WorkIssue{ID: "issue-reject", Title: "原需求", Body: "原描述", State: model.IssueReview, Owner: user.Name, Space: user.Space, Created: time.Now().UTC()}
		data.WorkIssues["issue-clarify"] = model.WorkIssue{ID: "issue-clarify", Title: "原需求", Body: "原描述", Acceptance: "旧验收", State: model.IssueReview, Owner: user.Name, Space: user.Space, Created: time.Now().UTC()}
		data.Runs["run-reject"] = model.Run{ID: "run-reject", Status: model.RunWaitingForIssueReview, WorkIssueID: "issue-reject", Space: user.Space, OrgID: user.OrgID, Created: time.Now().UTC()}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	rejected, err := app.ReviewWorkIssue(user, "issue-reject", false, "测试没跑")
	if err != nil {
		t.Fatal(err)
	}
	if rejected.State != model.IssueCancelled || rejected.Review != "rejected" || rejected.Body != "原描述" {
		t.Fatalf("驳回应关闭任务且不改需求：%+v", rejected)
	}

	newTitle, newBody, newAcceptance := "登录页白屏", "补充：Chrome 也要修", "Safari + Chrome 均通过"
	clarified, err := app.ReviewWorkIssue(user, "issue-clarify", false, "验收范围写窄了", WorkReviewChanges{Kind: "clarify", Title: &newTitle, Body: &newBody, Acceptance: &newAcceptance})
	if err != nil {
		t.Fatal(err)
	}
	if clarified.State != model.IssueTodo || clarified.Review != "clarified" || clarified.Title != newTitle || clarified.Body != newBody || clarified.Acceptance != newAcceptance {
		t.Fatalf("需求澄清后应按新需求重做：%+v", clarified)
	}

	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if data.Runs["run-reject"].Status != "rejected" {
		t.Fatalf("驳回应关闭等待评审的工作流运行，实际 %s", data.Runs["run-reject"].Status)
	}
	foundReject, foundClarify := false, false
	for _, event := range data.WorkReviewEvents {
		switch event.IssueID {
		case "issue-reject":
			foundReject = event.Decision == "rejected" && strings.Contains(event.Note, "测试没跑")
		case "issue-clarify":
			foundClarify = event.Decision == "clarified" && strings.Contains(event.Note, "验收范围写窄了") && strings.Contains(event.Note, "需求已修改")
		}
	}
	if !foundReject || !foundClarify {
		t.Fatalf("评审记录结论错误：reject=%v clarify=%v", foundReject, foundClarify)
	}
	for _, comment := range data.WorkComments {
		if comment.IssueID == "issue-clarify" && !strings.Contains(comment.Content, "需求澄清") {
			t.Fatalf("澄清评论缺少标记：%s", comment.Content)
		}
	}
}
