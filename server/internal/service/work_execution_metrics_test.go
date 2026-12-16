package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/store"
)

// 日常派发的 Agent 执行必须登记成 Run：效能看板与报告归档都读 data.Runs，
// 过去只写 ChatExecution，导致任务执行跟这两块完全无关。
func TestSyncWorkIssueExecutionRegistersRun(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	user := model.User{Name: "alice", Space: "测试空间", Role: "admin", Active: true}
	app := &Service{Store: st, Shutdown: context.Background()}

	var issue model.WorkIssue
	if err := app.Update(func(data *Data) error {
		issue = model.WorkIssue{ID: "issue-metrics-1", Title: "登录页崩溃修复", Body: "修复 Safari 下的登录崩溃", State: model.IssueRunning,
			Assignee: "codebuddy", Owner: user.Name, Space: user.Space, ExecutionID: "exec-metrics-1", Attempts: 1, Created: time.Now().UTC()}
		data.WorkIssues[issue.ID] = issue
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	execution := model.ChatExecution{
		ID: "exec-metrics-1", SessionID: "session-1", Owner: user.Name, Executor: "codebuddy",
		Status: "completed", TestStatus: "passed", Started: now.Add(-3 * time.Minute), Finished: now,
	}
	app.SyncWorkIssueExecution(execution, "已修复并完成验证，自动化测试通过。")

	var run model.Run
	var ok bool
	if err := app.Update(func(data *Data) error {
		run, ok = data.Runs["run-exec-exec-metrics-1"]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("任务执行完成未登记 Run，效能看板不会有数据")
	}
	if run.WorkIssueID != issue.ID || run.Owner != user.Name || run.Space != user.Space {
		t.Fatalf("Run 未关联回任务/归属：%+v", run)
	}
	if run.Status != "completed" || run.Mode != "live" {
		t.Fatalf("Run 状态或模式不对：%+v", run)
	}
	if len(run.Steps) != 2 || run.Steps[0].Kind != "agent" || run.Steps[1].Kind != "post-test" {
		t.Fatalf("Run 缺少 Agent/测试节点：%+v", run.Steps)
	}
	if run.Steps[0].Status != "completed" || run.Steps[0].Attempts != 1 {
		t.Fatalf("Agent 节点结果不对：%+v", run.Steps[0])
	}

	// 失败执行应登记失败 Run，供「变更失败率 / 重试率」统计。
	failed := model.ChatExecution{ID: "exec-metrics-2", SessionID: "session-2", Owner: user.Name, Executor: "codebuddy",
		Status: "failed", Error: "测试未通过", TestStatus: "failed", Started: now.Add(-2 * time.Minute), Finished: now}
	if err := app.Update(func(data *Data) error {
		data.WorkIssues["issue-metrics-2"] = model.WorkIssue{ID: "issue-metrics-2", Title: "失败任务", State: model.IssueRunning,
			Owner: user.Name, Space: user.Space, ExecutionID: failed.ID, Attempts: 2, Created: now}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.SyncWorkIssueExecution(failed, "执行失败")
	if err := app.Update(func(data *Data) error {
		run, ok = data.Runs["run-exec-exec-metrics-2"]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !ok || run.Status != "failed" || run.Steps[0].Attempts != 2 {
		t.Fatalf("失败执行未正确登记：%+v", run)
	}

	// 重复回写同一执行不应新增 Run（幂等）。
	if err := app.Update(func(data *Data) error {
		data.WorkIssues["issue-metrics-1"] = issue
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.SyncWorkIssueExecution(execution, "重复回写")
	if err := app.Update(func(data *Data) error {
		if _, exists := data.Runs["run-exec-exec-metrics-1"]; !exists {
			t.Fatal("重复回写把 Run 弄丢了")
		}
		if got := len(data.Runs); got != 2 {
			t.Fatalf("重复回写产生了多余 Run：%d", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
