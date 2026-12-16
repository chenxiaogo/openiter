package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/model"
	"openiter/internal/store"
)

// newTriggerTestApp 构造只依赖本地状态的服务实例（对齐 local_project_test 做法）。
func newTriggerTestApp(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: st, Shutdown: context.Background()}
}

func testTriggerUser() model.User {
	return model.User{Name: "alice", Space: "测试空间", Role: "admin", Active: true}
}

func TestWorkChannelTriggerCRUD(t *testing.T) {
	app := newTriggerTestApp(t)
	user := testTriggerUser()

	// 自动派发必须先选执行器。
	if _, err := app.SaveWorkChannelTrigger(user, "", WorkChannelTriggerInput{Name: "监控告警", AutoDispatch: true, Enabled: true}, false); err == nil {
		t.Fatal("autoDispatch without assignee should fail")
	}

	trigger, err := app.SaveWorkChannelTrigger(user, "", WorkChannelTriggerInput{
		Name: "监控告警", Source: "monitoring", DefaultAssignee: "codex",
		DefaultLabels: []string{"线上问题", "", "线上问题"}, Enabled: true,
	}, false)
	if err != nil {
		t.Fatalf("save trigger: %v", err)
	}
	if trigger.ID == "" || trigger.Key == "" || len(trigger.DefaultLabels) != 1 {
		t.Fatalf("trigger not normalized: %+v", trigger)
	}

	// 列表按空间可见。
	list, err := app.WorkChannelTriggers(user)
	if err != nil || len(list) != 1 {
		t.Fatalf("list triggers: %v, %d", err, len(list))
	}

	// 重置密钥后旧 key 失效。
	rotated, err := app.RotateWorkChannelTriggerKey(user, trigger.ID)
	if err != nil || rotated.Key == trigger.Key {
		t.Fatalf("rotate key: %v", err)
	}
	if err := app.DeleteWorkChannelTrigger(user, trigger.ID); err != nil {
		t.Fatalf("delete trigger: %v", err)
	}
}

func TestCreateWorkIssueFromTrigger(t *testing.T) {
	app := newTriggerTestApp(t)
	user := testTriggerUser()
	trigger, err := app.SaveWorkChannelTrigger(user, "", WorkChannelTriggerInput{
		Name: "钉钉反馈", Source: "dingtalk", DefaultLabels: []string{"客户反馈"}, Enabled: true,
	}, false)
	if err != nil {
		t.Fatalf("save trigger: %v", err)
	}

	payload := TriggerWorkIssuePayload{
		Title: "登录页 502", Body: "来自监控", Priority: "P1",
		Labels: []string{"线上"}, ExternalRef: "alert-123",
	}

	// 密钥错误拒绝。
	if _, err := app.CreateWorkIssueFromTrigger(context.Background(), trigger.ID, "bad-key", payload, "dingtalk"); err == nil {
		t.Fatal("wrong key should fail")
	}

	issue, err := app.CreateWorkIssueFromTrigger(context.Background(), trigger.ID, trigger.Key, payload, "dingtalk")
	if err != nil {
		t.Fatalf("create issue: %v", err)
	}
	if issue.State != model.IssueBacklog || !issue.Triage {
		t.Fatalf("issue should be triaged backlog: %+v", issue)
	}
	if len(issue.Labels) != 2 || issue.Priority != "P1" {
		t.Fatalf("labels/priority not merged: %+v", issue)
	}

	// 幂等：同一 externalRef 重复推送不重复建单。
	again, err := app.CreateWorkIssueFromTrigger(context.Background(), trigger.ID, trigger.Key, payload, "dingtalk")
	if err != nil || again.ID != issue.ID {
		t.Fatalf("duplicate push should reuse issue: %v, %s vs %s", err, again.ID, issue.ID)
	}
	_, comments, _ := app.WorkIssue(user, issue.ID)
	foundDedupe := false
	for _, comment := range comments {
		if strings.Contains(comment.Content, "重复推送") {
			foundDedupe = true
		}
	}
	if !foundDedupe {
		t.Fatal("duplicate push should add a system comment")
	}

	// 渠道触发计数。
	fresh, _ := app.Data()
	if fresh.WorkChannelTriggers[trigger.ID].Events != 2 {
		t.Fatalf("trigger events = %d, want 2", fresh.WorkChannelTriggers[trigger.ID].Events)
	}

	// 缺 title 拒绝。
	if _, err := app.CreateWorkIssueFromTrigger(context.Background(), trigger.ID, trigger.Key, TriggerWorkIssuePayload{}, "dingtalk"); err == nil {
		t.Fatal("missing title should fail")
	}
}

func TestCreateWorkIssueFromTriggerAutoDispatch(t *testing.T) {
	app := newTriggerTestApp(t)
	user := testTriggerUser()
	trigger, err := app.SaveWorkChannelTrigger(user, "", WorkChannelTriggerInput{
		Name: "CI 缺陷", Source: "jenkins", DefaultAssignee: "codex", AutoDispatch: true, Enabled: true,
	}, false)
	if err != nil {
		t.Fatalf("save trigger: %v", err)
	}
	issue, err := app.CreateWorkIssueFromTrigger(context.Background(), trigger.ID, trigger.Key, TriggerWorkIssuePayload{Title: "构建失败自动建单"}, "jenkins")
	if err != nil {
		t.Fatalf("create issue: %v", err)
	}
	if issue.Triage {
		t.Fatal("autoDispatch issue should not be triaged")
	}
	if issue.State != model.IssueTodo {
		t.Fatalf("autoDispatch issue should be todo, got %s", issue.State)
	}
}

func TestParseTriggerPayload(t *testing.T) {
	// 直接 JSON。
	payload, err := parseTriggerPayload([]byte(`{"title":"A","body":"B"}`))
	if err != nil || payload.Title != "A" {
		t.Fatalf("direct json: %v %+v", err, payload)
	}
	// 包装 JSON（IM 机器人转发）。
	payload, err = parseTriggerPayload([]byte(`{"payload":"{\"title\":\"C\"}"}`))
	if err != nil || payload.Title != "C" {
		t.Fatalf("wrapped json: %v %+v", err, payload)
	}
	// 缺 title。
	if _, err := parseTriggerPayload([]byte(`{"body":"no title"}`)); err == nil {
		t.Fatal("missing title should fail")
	}
}
