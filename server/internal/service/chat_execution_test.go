package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openiter/internal/model"
)

func TestResolveExecutionContextIssue(t *testing.T) {
	for _, tc := range []struct {
		name     string
		dispatch string
		request  string
		want     string
	}{
		{name: "派发优先于对话式", dispatch: " issue-dispatch ", request: "issue-chat", want: "issue-dispatch"},
		{name: "对话式用请求带的任务", dispatch: "  ", request: " issue-chat ", want: "issue-chat"},
		{name: "都没有则为空", dispatch: "", request: "  ", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveExecutionContextIssue(tc.dispatch, tc.request); got != tc.want {
				t.Fatalf("resolveExecutionContextIssue = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProjectTestsRequireSingleApproval(t *testing.T) {
	for _, tc := range []struct {
		name, status string
	}{
		{name: "approve", status: "passed"},
		{name: "deny", status: "skipped"},
		{name: "cancel", status: "skipped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := &Service{approvals: &assistantApprovalBroker{pending: map[uint]*assistantApproval{}}}
			user := testTriggerUser()
			dir := t.TempDir()
			marker := filepath.Join(dir, "ran")
			progress := &chatProgressBuffer{}
			app.chatExecutionProgress.Store("test-execution", progress)
			observe := app.ObserveChatExecutionProgress("test-execution")
			_, changed := observe(0)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			type result struct {
				status string
				output string
				err    error
			}
			done := make(chan result, 1)
			go func() {
				status, output, err := app.runApprovedProjectTests(ctx, model.ChatExecution{SessionID: "test-session"}, ChatExecutionRequest{
					approvalUser: user,
					TestCommand:  []string{"/bin/sh", "-c", "printf x >> ran; printf 'tests passed'"},
				}, dir, progress)
				done <- result{status, output, err}
			}()
			select {
			case <-changed:
			case <-ctx.Done():
				t.Fatal("timed out waiting for approval request")
			}
			snapshot, _ := observe(0)
			request := snapshot.Approval
			if request == nil || !strings.Contains(request.Args, dir) || !strings.Contains(request.Args, "printf x") {
				t.Fatalf("approval must include the actual directory and arguments: %+v", request)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("test should wait for approval, stat = %v", err)
			}
			other := user
			other.Name = "bob"
			if app.ResolveApproval(request.ID, other, true) {
				t.Fatal("another user resolved the approval")
			}
			if tc.name == "cancel" {
				cancel()
			} else if !app.ResolveApproval(request.ID, user, tc.name == "approve") {
				t.Fatal("owner could not resolve approval")
			}
			select {
			case got := <-done:
				if got.status != tc.status || got.err != nil || got.output == "" {
					t.Fatalf("test result = %+v, want %q and output", got, tc.status)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("test did not finish after decision")
			}
			if progress.Snapshot().Approval != nil || app.ResolveApproval(request.ID, user, true) {
				t.Fatal("resolved approval remained active")
			}
			contents, err := os.ReadFile(marker)
			if tc.name == "approve" && (err != nil || string(contents) != "x") {
				t.Fatalf("approved command did not run exactly once: %q, %v", contents, err)
			}
			if tc.name != "approve" && !os.IsNotExist(err) {
				t.Fatalf("command ran without approval: %q, %v", contents, err)
			}
		})
	}
}

func TestFinishChatExecutionTestGate(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nif [ -f README.md ]; then printf 'updated docs\\n' > README.md; fi\nprintf '%s\\n' '{\"type\":\"text\",\"part\":{\"text\":\"模拟执行完成\"}}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_OPENCODE_BIN", binary)

	for _, tc := range []struct {
		name       string
		testScript string
		wantExec   string
		wantTest   string
		wantIssue  string
		docs       bool
		mandatory  bool
	}{
		{name: "通过后进入评审", testScript: "printf 'simulated tests passed\\n'", wantExec: "completed", wantTest: "passed", wantIssue: model.IssueReview},
		{name: "失败后阻止评审", testScript: "printf 'simulated assertion failed\\n'; exit 1", wantExec: "failed", wantTest: "failed", wantIssue: model.IssueTodo},
		{name: "纯文档跳过失败的项目测试", testScript: "exit 1", docs: true, wantExec: "completed", wantTest: "skipped", wantIssue: model.IssueReview},
		{name: "强制测试任务仍执行", testScript: "printf 'simulated tests passed\\n'", docs: true, mandatory: true, wantExec: "completed", wantTest: "passed", wantIssue: model.IssueReview},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := newTriggerTestApp(t)
			user := testTriggerUser()
			projectDir := t.TempDir()
			if tc.docs {
				if err := os.WriteFile(filepath.Join(projectDir, "README.md"), []byte("original docs\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			const sessionID = "chat-test-gate"
			const executionID = "exec-test-gate"
			const issueID = "issue-test-gate"
			if err := app.Update(func(data *Data) error {
				data.Sessions[sessionID] = model.ChatSession{ID: sessionID, Owner: user.Name, Space: user.Space, Title: "模拟 TB 缺陷"}
				data.ChatExecutions[executionID] = model.ChatExecution{ID: executionID, SessionID: sessionID, Owner: user.Name, Executor: "OpenCode", Status: "running"}
				data.WorkIssues[issueID] = model.WorkIssue{ID: issueID, Title: "模拟缺陷", State: model.IssueRunning, Assignee: "opencode", SessionID: sessionID, ExecutionID: executionID, Owner: user.Name, Space: user.Space}
				return nil
			}); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithCancel(context.Background())
			app.finishChatExecution(ctx, cancel,
				model.ChatExecution{ID: executionID, SessionID: sessionID, Owner: user.Name, Executor: "OpenCode", Status: "running"},
				"opencode", projectDir, "模拟分析和修复", ChatExecutionRequest{
					Question: "模拟 TB 缺陷", Permission: "sandbox",
					TestCommand:          []string{"/bin/sh", "-c", tc.testScript},
					requiresProjectTests: tc.mandatory,
				}, &chatProgressBuffer{}, issueID, snapshotExecutionWorkspace(projectDir))

			data, err := app.Data()
			if err != nil {
				t.Fatal(err)
			}
			execution := data.ChatExecutions[executionID]
			if execution.Status != tc.wantExec || execution.TestStatus != tc.wantTest {
				t.Fatalf("execution status = %q, test status = %q; want %q/%q", execution.Status, execution.TestStatus, tc.wantExec, tc.wantTest)
			}
			wantOutput := "simulated"
			if tc.wantTest == "skipped" {
				wantOutput = "仅修改文档"
			}
			if !strings.Contains(execution.TestOutput, wantOutput) {
				t.Fatalf("test output not recorded: %q", execution.TestOutput)
			}
			if issue := data.WorkIssues[issueID]; issue.State != tc.wantIssue {
				t.Fatalf("issue state = %q, want %q (error: %s)", issue.State, tc.wantIssue, issue.Error)
			}
			messages := data.Messages[sessionID]
			if len(messages) != 1 || messages[0].TestStatus != tc.wantTest || !strings.Contains(messages[0].TestOutput, wantOutput) {
				t.Fatalf("test result missing from execution message: %+v", messages)
			}
		})
	}
}
