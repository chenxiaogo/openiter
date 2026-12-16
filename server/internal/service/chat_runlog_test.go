package service

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/store"
)

// 执行器实时回传链路（不依赖真实 CLI）：
// CLI 的 stream-json 输出 → chatCLIOutput 解析进 progress buffer →
// 工具调用落成可回放 RunLog + 执行结果回写 Issue/工作树状态。
// 这段正是 StartChatExecution 跑完后的收尾逻辑，真实 CLI 难在 CI 里跑，
// 这里用合成的执行器输出把接缝完整串起来验证。
func TestChatExecutorRunLogPipeline(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]model.User{}, true, nil, nil)
	user := model.User{Name: "demo-platform", Space: "OpenIter 平台团队", Role: "superadmin", IsSystemAdmin: true}
	issue, err := svc.SaveWorkIssue(user, "", WorkIssueInput{Title: "回传链路验证"})
	if err != nil {
		t.Fatal(err)
	}
	const execID = "exec-runlog-1"
	// 把执行 ID 关联到 Issue 和工作树，模拟 worker 正在跑。
	if err := svc.Update(func(data *Data) error {
		current := data.WorkIssues[issue.ID]
		current.ExecutionID = execID
		data.WorkIssues[issue.ID] = current
		data.WorkWorktrees["wt-1"] = model.WorkWorktree{ID: "wt-1", IssueID: issue.ID, Executor: "codex", Branch: "openiter/wt-1", Status: "running", ExecutionID: execID, Space: user.Space, Owner: user.Name, Created: time.Now().UTC()}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 1) 合成执行器输出喂进解析器，验证工具/文本/usage 落到 progress buffer。
	buf := &chatProgressBuffer{}
	svc.chatExecutionProgress.Store(execID, buf)
	out := &chatCLIOutput{executor: "codex", progress: buf}
	stream := strings.Join([]string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./..."}},{"type":"text","text":"先跑测试"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":false}]}}`,
		`{"type":"result","result":"全部通过","usage":{"input_tokens":120,"output_tokens":30}}`,
	}, "\n")
	if _, err := out.Write([]byte(stream)); err != nil {
		t.Fatal(err)
	}
	output, err := out.finish()
	if err != nil {
		t.Fatal(err)
	}
	if output != "全部通过" {
		t.Fatalf("finish 应取 result 文本，got %q", output)
	}
	steps, ok := svc.ChatExecutionProgress(execID)
	if !ok {
		t.Fatal("progress buffer 应可读")
	}
	if len(steps.Tools) != 1 || steps.Tools[0].Name != "Bash" || steps.Tools[0].Status != "completed" || steps.Tools[0].Detail != "go test ./..." {
		t.Fatalf("工具调用解析异常：%+v", steps.Tools)
	}
	if steps.PromptTokens != 120 || steps.OutputTokens != 30 {
		t.Fatalf("token 用量应累加：%d/%d", steps.PromptTokens, steps.OutputTokens)
	}

	// 2) 复刻 finishChatExecution 的回写：工具→RunLog，结果→Issue/工作树状态。
	for _, tool := range steps.Tools {
		svc.AppendWorkRunLog(model.WorkRunLog{IssueID: issue.ID, ExecutionID: execID, Executor: "codex", Kind: "tool", Name: tool.Name, Detail: tool.Detail, Status: tool.Status, At: time.Now().UTC()})
	}
	execution := model.ChatExecution{ID: execID, Executor: "codex", Status: "completed", Started: time.Now().UTC().Add(-3 * time.Second), Finished: time.Now().UTC()}
	svc.SyncWorkIssueExecution(execution, output)
	svc.SyncWorktreeExecution(execution, output)

	// 3) RunLog 应同时含工具条目与状态条目，且能按 Issue 回放。
	logs, err := svc.WorkRunLogs(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	var sawTool bool
	for _, item := range logs {
		kinds[item.Kind]++
		if item.Kind == "tool" && item.Name == "Bash" && item.Detail == "go test ./..." && item.Status == "completed" {
			sawTool = true
		}
	}
	if !sawTool {
		t.Fatalf("应回放过工具调用日志：%+v", logs)
	}
	if kinds["status"] == 0 {
		t.Fatalf("SyncWorkIssueExecution 应写状态日志：%+v", logs)
	}

	// 4) Issue 进评审、工作树就绪、执行结果留评论。
	got, _, err := svc.WorkIssue(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != model.IssueReview {
		t.Fatalf("执行成功后任务应进评审：%+v", got)
	}
	trees, err := svc.WorkWorktrees(user, issue.ID)
	if err != nil || len(trees) != 1 || trees[0].Status != "ready" {
		t.Fatalf("工作树应进入待评审就绪：%+v %v", trees, err)
	}
	detail, comments, err := svc.WorkIssue(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = detail
	var sawAgentComment bool
	for _, comment := range comments {
		if comment.Role == "agent" && comment.Content == "全部通过" {
			sawAgentComment = true
		}
	}
	if !sawAgentComment {
		t.Fatalf("执行结果应作为 agent 评论留痕：%+v", comments)
	}
}

// 执行器常在每段思考后带多个换行，实时流与最终内容都应只保留一个空行。
func TestChatExecutorTextCollapsesBlankLines(t *testing.T) {
	if got := tidyExecutorText("a\n\n\n\n\nb\n\n\n"); got != "a\n\nb\n\n" {
		t.Fatalf("tidyExecutorText = %q", got)
	}
	buf := &chatProgressBuffer{}
	out := &chatCLIOutput{executor: "opencode", progress: buf}
	stream := strings.Join([]string{
		`{"type":"text","part":{"type":"text","text":"第一段\n\n\n\n\n"}}`,
		`{"type":"text","part":{"type":"text","text":"\n\n第二段"}}`,
	}, "\n")
	if _, err := out.Write([]byte(stream)); err != nil {
		t.Fatal(err)
	}
	output, err := out.finish()
	if err != nil {
		t.Fatal(err)
	}
	if output != "第一段\n\n第二段" {
		t.Fatalf("finish 应收敛多余空行，got %q", output)
	}
	if progress := buf.Snapshot(); strings.TrimSpace(progress.Text) != output {
		t.Fatalf("progress 与最终结果应一致：%q / %q", progress.Text, output)
	}
}

// 失败执行：worker 跑挂时工作树应丢弃、任务带原因退回待领取，并记失败状态日志。
func TestChatExecutorFailureRollback(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]model.User{}, true, nil, nil)
	user := model.User{Name: "demo-platform", Space: "OpenIter 平台团队", Role: "superadmin", IsSystemAdmin: true}
	issue, err := svc.SaveWorkIssue(user, "", WorkIssueInput{Title: "失败回退验证"})
	if err != nil {
		t.Fatal(err)
	}
	const execID = "exec-fail-1"
	if err := svc.Update(func(data *Data) error {
		current := data.WorkIssues[issue.ID]
		current.ExecutionID = execID
		data.WorkIssues[issue.ID] = current
		data.WorkWorktrees["wt-fail"] = model.WorkWorktree{ID: "wt-fail", IssueID: issue.ID, Executor: "codex", Branch: "openiter/wt-fail", Status: "running", ExecutionID: execID, Space: user.Space, Owner: user.Name, Created: time.Now().UTC()}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	execution := model.ChatExecution{ID: execID, Executor: "codex", Status: "failed", Error: "执行器返回失败结果", Started: time.Now().UTC(), Finished: time.Now().UTC()}
	svc.SyncWorkIssueExecution(execution, "")
	svc.SyncWorktreeExecution(execution, "")

	got, _, err := svc.WorkIssue(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != model.IssueTodo || got.Error == "" {
		t.Fatalf("失败应退回待领取并带原因：%+v", got)
	}
	trees, err := svc.WorkWorktrees(user, issue.ID)
	if err != nil || len(trees) != 1 || trees[0].Status != "discarded" {
		t.Fatalf("失败 worker 的工作树应丢弃：%+v %v", trees, err)
	}
	logs, err := svc.WorkRunLogs(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sawFailed bool
	for _, item := range logs {
		if item.Kind == "status" && item.Name == "failed" {
			sawFailed = true
		}
	}
	if !sawFailed {
		t.Fatalf("应记录失败状态日志：%+v", logs)
	}
}
