package service

import (
	"path/filepath"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/store"
)

// TestConversationalIssueSync 验证「让助手接手」这类对话式执行结束后的看板联动：
// 会话通过 WorkIssueID 绑定任务（没有 ExecutionID 锚点），执行成功后任务进待评审、
// 失败退回待领取，并把最新状态回传到会话的回复消息里，让用户在对话里直接看到。
func TestConversationalIssueSync(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]model.User{}, true, nil, nil)
	user := model.User{Name: "demo-platform", Space: "OpenIter 平台团队", Role: "superadmin", IsSystemAdmin: true}
	issue, err := svc.SaveWorkIssue(user, "", WorkIssueInput{Title: "创建一个txt"})
	if err != nil {
		t.Fatal(err)
	}
	const sessionID = "chat-conversation-1"
	const execID = "exec-conversation-1"
	// 模拟对话式执行：会话绑定任务，但任务没有 ExecutionID（正式派发才有）。
	if err := svc.Update(func(data *Data) error {
		data.Sessions[sessionID] = ChatSession{ID: sessionID, Owner: user.Name, Space: user.Space, Title: "创建一个txt", WorkIssueID: issue.ID, Created: time.Now().UTC()}
		data.Messages[sessionID] = append(data.Messages[sessionID], ChatMessage{
			ID: model.ChatExecutionReplyID(execID), SessionID: sessionID, Role: "assistant", Agent: "CodeBuddy", Content: "已创建 txt 文件", At: time.Now().UTC(),
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 1) 执行成功：任务进待评审，状态回传到对话消息。
	execution := model.ChatExecution{ID: execID, SessionID: sessionID, Owner: user.Name, Executor: "CodeBuddy", Status: "completed", Started: time.Now().UTC().Add(-time.Minute), Finished: time.Now().UTC()}
	stateLabel := svc.SyncConversationalWorkIssueExecution(execution, "已创建 txt 文件", issue.ID)
	if stateLabel != model.IssueReview {
		t.Fatalf("成功执行回传状态应为 review，got %q", stateLabel)
	}
	got, _, err := svc.WorkIssue(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != model.IssueReview {
		t.Fatalf("成功执行后任务应进待评审，got %s", got.State)
	}
	data, err := svc.Data()
	if err != nil {
		t.Fatal(err)
	}
	var reply *ChatMessage
	for i := range data.Messages[sessionID] {
		if data.Messages[sessionID][i].ID == model.ChatExecutionReplyID(execID) {
			reply = &data.Messages[sessionID][i]
			break
		}
	}
	if reply == nil || reply.WorkIssueID != issue.ID || reply.WorkIssueState != model.IssueReview {
		t.Fatalf("状态未回传到对话回复消息：%+v", reply)
	}
	// 收件箱应有待评审通知。
	inbox, _ := svc.WorkInbox(user)
	if len(inbox) == 0 {
		t.Fatal("成功执行应产生待评审收件箱通知")
	}

	// 2) 幂等：再次同步不应重复产生评论/通知（任务已是待评审）。
	before, _, _ := svc.WorkIssue(user, issue.ID)
	svc.SyncConversationalWorkIssueExecution(execution, "已创建 txt 文件", issue.ID)
	after, _, _ := svc.WorkIssue(user, issue.ID)
	if before.Updated.After(after.Updated) {
		t.Fatal("重复同步不应再次改动任务")
	}

	// 3) 失败执行：任务退回待领取，状态回传为 todo。
	failedExec := model.ChatExecution{ID: "exec-conversation-2", SessionID: sessionID, Owner: user.Name, Executor: "CodeBuddy", Status: "failed", Error: "测试失败", Started: time.Now().UTC(), Finished: time.Now().UTC()}
	stateLabel = svc.SyncConversationalWorkIssueExecution(failedExec, "", issue.ID)
	if stateLabel != model.IssueTodo {
		t.Fatalf("失败执行回传状态应为 todo，got %q", stateLabel)
	}
	got, _, err = svc.WorkIssue(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != model.IssueTodo {
		t.Fatalf("失败执行后任务应退回待领取，got %s", got.State)
	}
	if got.Error != "测试失败" {
		t.Fatalf("失败原因应写入任务，got %q", got.Error)
	}
}

// TestConversationalIssueSyncSkipsFormalDispatch 验证正式派发的执行（有 ExecutionID 锚点）
// 不会被对话式同步重复处理，仍由 SyncWorkIssueExecution 负责。
func TestConversationalIssueSyncSkipsFormalDispatch(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]model.User{}, true, nil, nil)
	user := model.User{Name: "demo-platform", Space: "OpenIter 平台团队", Role: "superadmin", IsSystemAdmin: true}
	issue, err := svc.SaveWorkIssue(user, "", WorkIssueInput{Title: "正式派发任务"})
	if err != nil {
		t.Fatal(err)
	}
	const sessionID = "chat-formal-1"
	const execID = "exec-formal-1"
	if err := svc.Update(func(data *Data) error {
		current := data.WorkIssues[issue.ID]
		current.ExecutionID = execID
		current.State = model.IssueRunning
		data.WorkIssues[issue.ID] = current
		data.Sessions[sessionID] = ChatSession{ID: sessionID, Owner: user.Name, Space: user.Space, WorkIssueID: issue.ID, Created: time.Now().UTC()}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	execution := model.ChatExecution{ID: execID, SessionID: sessionID, Owner: user.Name, Executor: "codex", Status: "completed", Finished: time.Now().UTC()}
	// 正式派发应被跳过（返回空串），不改变任务状态。
	if state := svc.SyncConversationalWorkIssueExecution(execution, "", issue.ID); state != "" {
		t.Fatalf("正式派发不应被对话式同步处理，got %q", state)
	}
	got, _, err := svc.WorkIssue(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != model.IssueRunning {
		t.Fatalf("正式派发任务状态不应被对话式同步改动，got %s", got.State)
	}
}
