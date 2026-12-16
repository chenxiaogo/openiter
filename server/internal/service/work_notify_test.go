package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"openiter/internal/model"
	"openiter/internal/store"
)

// newNotifyTestApp 构造带 webhook 渠道的服务实例。
func newNotifyTestApp(t *testing.T, handler http.HandlerFunc) (*Service, *httptest.Server) {
	t.Helper()
	upstream := httptest.NewServer(handler)
	t.Cleanup(upstream.Close)
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(func(d *Data) error {
		d.Channels["hook"] = Channel{ID: "hook", Name: "测试渠道", Type: "webhook", URLRef: "OPENITER_TEST_WORK_HOOK", Enabled: true, Events: []string{"work"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_TEST_WORK_HOOK", upstream.URL)
	return &Service{Store: st, Client: upstream.Client(), Shutdown: context.Background()}, upstream
}

// 看板事件通知：订阅了 work 的渠道应收到载荷，并落一条 delivered 投递记录。
func TestNotifyWorkEventDelivers(t *testing.T) {
	received := make(chan []byte, 1)
	app, _ := newNotifyTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 4096)
		n, _ := r.Body.Read(body)
		received <- body[:n]
		w.WriteHeader(200)
	})
	user := testTriggerUser()
	issue := model.WorkIssue{ID: "issue-notify", Title: "通知测试", State: model.IssueReview, Space: user.Space, Owner: user.Name}
	if err := app.Update(func(d *Data) error { d.WorkIssues[issue.ID] = issue; return nil }); err != nil {
		t.Fatal(err)
	}

	app.NotifyWorkEvent(issue, "review", issue.Title, "等待评审")

	select {
	case body := <-received:
		if string(body) == "" {
			t.Fatal("empty webhook payload")
		}
	default:
		t.Fatal("webhook was not called")
	}
	data, _ := app.Data()
	found := false
	for _, item := range data.Deliveries {
		if item.RunID == issue.ID && item.Status == "delivered" {
			found = true
		}
	}
	if !found {
		t.Fatal("delivered record missing")
	}
}

// 未订阅 work 的渠道不应收到看板事件。
func TestNotifyWorkEventSkipsUnsubscribed(t *testing.T) {
	called := false
	app, _ := newNotifyTestApp(t, func(w http.ResponseWriter, r *http.Request) { called = true })
	app.Users = map[string]model.User{}
	if err := app.Update(func(d *Data) error {
		d.Channels["hook"] = Channel{ID: "hook", Name: "测试渠道", Type: "webhook", URLRef: "OPENITER_TEST_WORK_HOOK", Enabled: true, Events: []string{"approval"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.NotifyWorkEvent(model.WorkIssue{ID: "issue-x", Title: "t"}, "review", "t", "")
	if called {
		t.Fatal("unsubscribed channel should not be called")
	}
}

// 评论唤醒：done 状态的任务收到人类评论后回到待领取。
func TestAddWorkCommentWakesDoneIssue(t *testing.T) {
	app, _ := newNotifyTestApp(t, func(w http.ResponseWriter, r *http.Request) {})
	user := testTriggerUser()
	issue := model.WorkIssue{ID: "issue-wake", Title: "已关闭任务", State: model.IssueDone, Assignee: "codex", Space: user.Space, Owner: user.Name, Review: "approved", ReviewBy: "bob"}
	if err := app.Update(func(d *Data) error { d.WorkIssues[issue.ID] = issue; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AddWorkComment(user, issue.ID, user.Name, "human", "这里还有个问题"); err != nil {
		t.Fatalf("comment: %v", err)
	}
	fresh, _, err := app.WorkIssue(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.State != model.IssueTodo || fresh.Review != "" {
		t.Fatalf("issue should be woken to todo, got state=%s review=%q", fresh.State, fresh.Review)
	}
}
