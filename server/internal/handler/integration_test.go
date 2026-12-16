package handler

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"openiter/internal/model"
	"openiter/internal/service"
	"openiter/internal/store"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testApp(t *testing.T) *Handler {
	store, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := &Handler{Service: service.New(store, map[string]User{}, false, &http.Client{}, context.Background())}
	return app
}

func TestBusinessIntakeArchitectureHandoff(t *testing.T) {
	t.Setenv("OPENITER_MODEL_URL", "")
	app := testApp(t)
	app.Demo = true
	business := User{Name: "business", Space: "test", Role: "member"}
	reviewer := User{Name: "reviewer", Space: business.Space, Role: "admin"}
	call := func(user User, handler http.HandlerFunc, path, issueID, action, body string, status int, out any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), userKey{}, user))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", issueID)
		req.SetPathValue("action", action)
		res := httptest.NewRecorder()
		handler(res, req)
		if res.Code != status {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
		if out != nil {
			if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	const acceptance = "可导出按日期筛选的订单"
	const runRequest = `{"workflow":"openspec-requirement","environment":"dev"}`
	var issue model.WorkIssue
	call(business, app.saveWorkIssue, "/api/work/issues", "", "", `{"title":"订单导出","body":"业务每日对账","acceptance":"`+acceptance+`"}`, 200, &issue)
	var run Run
	call(business, app.startWorkIssueWorkflow, "/api/work/issues/runs", issue.ID, "", runRequest, 202, &run)
	if run.Intent.Acceptance != acceptance || run.WorkIssueID != issue.ID {
		t.Fatalf("运行未继承任务验收标准或关联关系：%+v", run.Intent)
	}
	wait := func(check func(*Data) bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			data, err := app.Data()
			if err != nil {
				t.Fatal(err)
			}
			if check(&data) {
				return
			}
		}
		t.Fatal("任务或运行未达到预期状态")
	}
	wait(func(data *Data) bool { return data.Runs[run.ID].Status == "waiting" })
	var detail struct {
		Runs []issueWorkflowRun `json:"runs"`
	}
	call(business, app.getWorkIssue, "/api/work/issues/detail", issue.ID, "", "", 200, &detail)
	if len(detail.Runs) != 1 || detail.Runs[0].PendingApproval != "G1 · 方案评审" || !strings.HasPrefix(strings.Join(detail.Runs[0].Agents, ","), "analyst,architect,") {
		t.Fatalf("任务详情缺少方案评审或智能体交接：%+v", detail.Runs)
	}
	call(business, app.startWorkIssueWorkflow, "/api/work/issues/runs", issue.ID, "", runRequest, 400, nil)
	call(reviewer, app.runAction, "/api/runs/reject", run.ID, "reject", `{"node":"g1","reason":"补充导出字段定义"}`, 200, nil)
	wait(func(data *Data) bool {
		artifact := data.WorkArtifacts["artifact-workflow-"+run.ID]
		return data.WorkIssues[issue.ID].State == model.IssueTodo && strings.Contains(artifact.Content, "技术方案设计")
	})
	var rerun Run
	call(business, app.startWorkIssueWorkflow, "/api/work/issues/runs", issue.ID, "", runRequest, 202, &rerun)
	if rerun.WorkIssueID != issue.ID || rerun.Intent.Acceptance != acceptance || !strings.Contains(rerun.Intent.Description, "补充导出字段定义") {
		t.Fatalf("返工未带入原任务、验收标准或评审意见：%+v", rerun.Intent)
	}
	for _, gate := range []string{"g1", "g2", "cr"} {
		wait(func(data *Data) bool {
			for _, step := range data.Runs[rerun.ID].Steps {
				if step.ID == gate && step.Status == "waiting" {
					return true
				}
			}
			return false
		})
		call(reviewer, app.runAction, "/api/runs/approve", rerun.ID, "approve", `{"node":"`+gate+`"}`, 200, nil)
	}
	wait(func(data *Data) bool { return data.WorkIssues[issue.ID].State == model.IssueReview })
	call(business, app.dispatchWorkIssue, "/api/work/issues/dispatch", issue.ID, "", "", 400, nil)
	call(business, app.startWorkIssueWorkflow, "/api/work/issues/runs", issue.ID, "", runRequest, 400, nil)
	call(business, app.reviewWorkIssue, "/api/work/issues/review", issue.ID, "", `{"approved":true}`, 200, &issue)
	if issue.State != model.IssueDone {
		t.Fatalf("业务验收后任务状态为 %s", issue.State)
	}
}

func TestBoardAssistantReviewAndContinue(t *testing.T) {
	const issueID = "issue-review"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string           `json:"model"`
			Messages []map[string]any `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "upstream-review" || len(req.Messages) < 2 || !strings.Contains(req.Messages[0]["content"].(string), issueID) {
			http.Error(w, "missing board context", 400)
			return
		}
		if len(req.Messages) == 2 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":null,"tool_calls":[{"id":"call-review","type":"function","function":{"name":"openiter_review_issue","arguments":"{\"issueId\":\"issue-review\",\"approved\":\"true\"}"}}]}}]}`))
			return
		}
		paired := false
		for i, msg := range req.Messages {
			if msg["role"] == "tool" {
				if i == 0 || msg["tool_call_id"] != "call-review" || req.Messages[i-1]["tool_calls"] == nil {
					http.Error(w, "unpaired tool response", 400)
					return
				}
				paired = true
			}
		}
		if !paired {
			http.Error(w, "missing previous tool result", 400)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"review-complete"}}]}`))
	}))
	defer upstream.Close()
	app := testApp(t)
	user := User{Name: "reviewer", Space: "test", Role: "admin"}
	if err := app.Update(func(d *Data) error {
		d.WorkIssues[issueID] = model.WorkIssue{ID: issueID, Title: "回归验收", State: model.IssueReview, Space: user.Space}
		d.LLMProviders = []LLMProvider{{Code: "board-review", BaseURL: upstream.URL, Enabled: true, APIKey: "test-key"}}
		d.LLMModels = []model.LLMModel{{Name: "review-model", Bindings: []model.LLMBinding{{Account: "board-review#0", Upstream: "upstream-review"}}}}
		d.AIRouteGroups = []model.AIRouteGroup{{ID: "review-route", Name: "review-route", Enabled: true, Models: []string{"review-model"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	withUser := func(handler http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			handler(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /chat", withUser(app.chatStream))
	mux.HandleFunc("POST /approval/{id}", withUser(app.resolveApproval))
	server := httptest.NewServer(mux)
	defer server.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	var sessionID string
	chat := func(body string, approve bool) {
		t.Helper()
		res, err := client.Post(server.URL+"/chat", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		scanner := bufio.NewScanner(res.Body)
		var event string
		answered := false
		for scanner.Scan() {
			line := scanner.Text()
			if value, ok := strings.CutPrefix(line, "event: "); ok {
				event = value
				continue
			}
			data, ok := strings.CutPrefix(line, "data: ")
			if !ok {
				continue
			}
			switch event {
			case "session":
				var session ChatSession
				if json.Unmarshal([]byte(data), &session) != nil || session.WorkIssueID != issueID {
					t.Fatalf("session binding: %s", data)
				}
				sessionID = session.ID
			case "approval_request":
				var item struct{ ID json.Number }
				if !approve || json.Unmarshal([]byte(data), &item) != nil {
					t.Fatalf("unexpected approval: %s", data)
				}
				issue, _, _ := app.WorkIssue(user, issueID)
				if issue.State != model.IssueReview {
					t.Fatal("issue changed before approval")
				}
				decision, err := client.Post(server.URL+"/approval/"+item.ID.String(), "application/json", strings.NewReader(`{"approved":true}`))
				if err != nil {
					t.Fatal(err)
				}
				decision.Body.Close()
				if decision.StatusCode != http.StatusOK {
					t.Fatalf("approval returned %d", decision.StatusCode)
				}
			case "answer":
				answered = strings.Contains(data, "review-complete")
			case "error":
				t.Fatalf("assistant returned %s", data)
			}
		}
		if res.StatusCode != http.StatusOK || scanner.Err() != nil || !answered {
			t.Fatalf("status=%d answered=%t err=%v", res.StatusCode, answered, scanner.Err())
		}
	}
	chat(`{"question":"确认通过评审","workIssueId":"issue-review","model":"review-route","conversationOnly":true}`, true)
	issue, _, _ := app.WorkIssue(user, issueID)
	if issue.State != model.IssueDone || sessionID == "" {
		t.Fatalf("issue state=%s session=%q", issue.State, sessionID)
	}
	if err := app.AppendMessage(sessionID, ChatMessage{Role: "tool", ToolCallID: "legacy", Content: "孤立旧记录"}); err != nil {
		t.Fatal(err)
	}
	chat(`{"question":"继续说明结果","sessionId":"`+sessionID+`","model":"review-route","conversationOnly":true}`, false)
}

func TestAssistantOrcaBoardWorkflowChain(t *testing.T) {
	projectDir := t.TempDir()
	binary := filepath.Join(projectDir, "opencode")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\ndir=\"\"\nwhile [ $# -gt 0 ]; do\n  if [ \"$1\" = \"--dir\" ]; then dir=\"$2\"; shift 2; else shift; fi\ndone\nif [ -n \"$dir\" ]; then printf 'fixed\\n' > \"$dir/fix.txt\"; fi\nprintf '%s\\n' '{\"type\":\"text\",\"part\":{\"text\":\"Orca 方案与验收结果\"}}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init"}, {"config", "user.email", "openiter@example.test"}, {"config", "user.name", "OpenIter Test"}, {"add", "opencode"}, {"commit", "-m", "fixture"}} {
		command := exec.Command("git", append([]string{"-C", projectDir}, args...)...)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\\n%s", args, err, output)
		}
	}
	t.Setenv("OPENITER_OPENCODE_BIN", binary)
	t.Setenv("OPENITER_PLUGIN_WORKDIR", t.TempDir())
	user := User{Name: "operator", Space: "test", Role: "admin"}
	var linkedExpertSessionID, linkedConversationID, createdIssueID string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools    []json.RawMessage `json:"tools"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if len(req.Tools) == 0 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"专家阶段产物：需求、实现方案与测试验收"}}]}`))
			return
		}
		var results []string
		for _, message := range req.Messages {
			if message.Role == "tool" {
				results = append(results, message.Content)
			}
		}
		var tool string
		args := map[string]any{}
		switch len(results) {
		case 0:
			tool, args = "openiter_run_orca", map[string]any{"tool": "plan", "prompt": "拆解导出 CSV 需求"}
		case 1:
			if !strings.Contains(results[0], "Orca 方案与验收结果") {
				http.Error(w, "missing Orca output", 400)
				return
			}
			tool, args = "openiter_consult_expert", map[string]any{"group": "delivery", "question": "交付 CSV 导出修复", "context": results[0]}
		case 2:
			var expert struct {
				SessionID      string `json:"sessionId"`
				ConversationID string `json:"conversationId"`
				Summary        string `json:"summary"`
				Status         string `json:"status"`
			}
			if json.Unmarshal([]byte(results[1]), &expert) != nil || expert.SessionID == "" || expert.ConversationID == "" || expert.Status != "completed" || !strings.Contains(expert.Summary, "专家阶段产物") {
				http.Error(w, "missing expert output or linked session", 400)
				return
			}
			linkedExpertSessionID, linkedConversationID = expert.SessionID, expert.ConversationID
			tool, args = "openiter_create_issue", map[string]any{"title": "导出 CSV", "body": results[0] + "\n\n专家结论：\n" + expert.Summary, "assignee": "opencode", "labels": "expert:delivery"}
		case 3, 4:
			var issue model.WorkIssue
			if json.Unmarshal([]byte(results[2]), &issue) != nil || issue.ID == "" || issue.SessionID == "" {
				http.Error(w, "missing created issue or linked conversation", 400)
				return
			}
			createdIssueID = issue.ID
			if len(results) == 3 {
				tool, args = "openiter_start_run", map[string]any{"workflow": "csv-flow", "environment": "dev", "issueId": issue.ID, "afterReview": true}
			} else {
				tool, args = "openiter_dispatch_issue", map[string]any{"issueId": issue.ID}
			}
		default:
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"已派发，等待看板评审"}}]}`))
			return
		}
		encodedArgs, _ := json.Marshal(args)
		message := map[string]any{"tool_calls": []any{map[string]any{"id": "call-" + tool, "type": "function", "function": map[string]string{"name": tool, "arguments": string(encodedArgs)}}}}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": message}}})
	}))
	defer upstream.Close()
	app := testApp(t)
	if err := app.Update(func(d *Data) error {
		d.Assistant.ApprovalMode = "full_access"
		d.LocalProjects["csv-project"] = LocalProject{ID: "csv-project", Name: "CSV", ProjectDir: projectDir, TestCommand: []string{"/bin/true"}, Space: user.Space}
		d.Configs["coder"] = model.Config{ID: "coder", Name: "代码执行器", Kind: "agent", Group: "delivery", Category: "coding"}
		d.Configs["tester"] = model.Config{ID: "tester", Name: "测试执行器", Kind: "agent", Group: "delivery", Category: "testing"}
		d.Workflows["csv-flow"] = Workflow{ID: "csv-flow", Name: "CSV 本地交付", Framework: model.LocalDevelopment, Type: "bug", Nodes: []Node{
			{ID: "code", Name: "代码修改", Kind: "agent", Agent: "coder", Command: model.LocalCodeCommand},
			{ID: "test", Name: "自动化测试", Kind: "agent", Agent: "tester", Command: model.LocalTestCommand, Needs: []string{"code"}},
		}}
		d.LLMProviders = []LLMProvider{{Code: "platform", BaseURL: upstream.URL, Enabled: true, APIKey: "test-key"}}
		d.LLMModels = []model.LLMModel{{Name: "platform-model", Bindings: []model.LLMBinding{{Account: "platform#0", Upstream: "platform-model"}}}}
		d.AIRouteGroups = []model.AIRouteGroup{{ID: "platform-route", Name: "platform-route", Enabled: true, Models: []string{"platform-model"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), userKey{}, user), 5*time.Second)
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, "/api/chat/stream", strings.NewReader(`{"question":"用 Orca 拆方案并派发看板任务，评审通过后运行 dev 工作流","model":"platform-route","conversationOnly":true,"platformActions":true,"workspaceId":"csv-project"}`)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.chatStream(rec, req)
	if body := rec.Body.String(); !strings.Contains(body, `"error":false`) || !strings.Contains(body, `"workIssueId":"issue-`) || !strings.Contains(body, `"runId":"run-`) || !strings.Contains(body, "event: tool_progress") || !strings.Contains(body, "event: expert_session") {
		t.Fatalf("chain response: %s", body)
	}
	issues, err := app.WorkIssues(user)
	if err != nil || len(issues) != 1 || !strings.Contains(issues[0].Body, "Orca 方案") {
		t.Fatalf("issues=%+v, err=%v", issues, err)
	}
	issueID := issues[0].ID
	linked, err := app.issueWorkflowRuns(user, issueID)
	if err != nil || len(linked) != 1 || linked[0].Status != model.RunWaitingForIssueReview {
		t.Fatalf("linked runs=%+v, err=%v", linked, err)
	}
	runID := linked[0].ID
	waitFor := func(check func(*Data) bool) {
		t.Helper()
		for ctx.Err() == nil {
			data, err := app.Data()
			if err == nil && check(&data) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		data, _ := app.Data()
		t.Fatalf("期待的状态未出现；issue=%+v run=%+v", data.WorkIssues[issueID], data.Runs[runID])
	}
	waitFor(func(data *Data) bool { return data.WorkIssues[issueID].State == model.IssueReview })
	review := httptest.NewRequest(http.MethodPost, "/api/work/issues/"+issueID+"/review", strings.NewReader(`{"approved":true}`)).WithContext(ctx)
	review.SetPathValue("id", issueID)
	review.Header.Set("Content-Type", "application/json")
	decision := httptest.NewRecorder()
	app.reviewWorkIssue(decision, review)
	if decision.Code != http.StatusOK {
		t.Fatalf("review failed: %d %s", decision.Code, decision.Body.String())
	}
	waitFor(func(data *Data) bool { return data.Runs[runID].Status == "completed" })
	finished, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	steps := finished.Runs[runID].Steps
	if len(steps) != 2 || steps[0].Status != "completed" || steps[1].Status != "completed" || !strings.Contains(steps[1].Output, "$ true") {
		t.Fatalf("本地代码与测试阶段未完整执行：%+v", steps)
	}
	if !SlicesContains(steps[1].Files, "report.json") || !SlicesContains(steps[1].Files, "source.patch") {
		t.Fatalf("测试阶段缺少报告或已验证代码补丁：%+v", steps[1].Files)
	}
	issue := finished.WorkIssues[createdIssueID]
	conversation := finished.Sessions[linkedConversationID]
	expertSession := finished.Sessions[linkedExpertSessionID]
	if issue.ID == "" || issue.SessionID != conversation.ID || conversation.WorkIssueID != issue.ID || expertSession.ConversationID != conversation.ID || !strings.Contains(issue.Body, "专家阶段产物") {
		t.Fatalf("专家产出未完整关联到看板和聊天：issue=%+v conversation=%+v expert=%+v", issue, conversation, expertSession)
	}
}

func TestCallbackSignatureIdempotentAndResumes(t *testing.T) {
	t.Setenv("OPENITER_CALLBACK_SECRET", "callback-secret")
	app := testApp(t)
	app.Users["reviewer"] = User{Name: "reviewer", Role: "admin", Space: "test"}
	run := Run{ID: "run-1", Space: "test", Owner: "author", Status: "waiting", Intent: Intent{Title: "Export"}, Steps: []Step{
		{Node: Node{ID: "g1", Name: "G1", Kind: "approval"}, Status: "waiting"},
		{Node: Node{ID: "archive", Name: "归档", Kind: "archive", Needs: []string{"g1"}}, Status: "pending"},
	}}
	if err := app.Update(func(d *Data) error { d.Runs[run.ID] = run; return nil }); err != nil {
		t.Fatal(err)
	}
	query := url.Values{}
	query.Set("run_id", run.ID)
	query.Set("node", "g1")
	query.Set("decision", "approve")
	query.Set("operator", "reviewer")
	query.Set("timestamp", strconv.FormatInt(time.Now().UnixMilli(), 10))
	query.Set("sign", callbackSign(os.Getenv("OPENITER_CALLBACK_SECRET"), query.Get("timestamp"), run.ID, "g1", "approve", "reviewer"))
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/public/callbacks/decision?"+query.Encode(), nil)
		result := httptest.NewRecorder()
		app.Routes().ServeHTTP(result, req)
		return result
	}
	first := request()
	if !strings.Contains(first.Body.String(), "审批成功") {
		t.Fatalf("first callback: %s", first.Body.String())
	}
	data, _ := app.Data()
	if data.Runs["run-1"].Status == "waiting" {
		t.Fatal("run still waiting")
	}
	if len(data.Runs["run-1"].Decisions) != 1 {
		t.Fatalf("decisions: %d", len(data.Runs["run-1"].Decisions))
	}
	second := request()
	if !strings.Contains(second.Body.String(), "未重复执行") {
		t.Fatalf("duplicate: %s", second.Body.String())
	}
	data, _ = app.Data()
	if len(data.Runs["run-1"].Decisions) != 1 {
		t.Fatal("duplicate decision written")
	}
	bad := url.Values{}
	for key, values := range query {
		for _, value := range values {
			bad.Set(key, value)
		}
	}
	bad.Set("sign", "bad")
	req := httptest.NewRequest("GET", "/public/callbacks/decision?"+bad.Encode(), nil)
	result := httptest.NewRecorder()
	app.publicCallback(result, req)
	if !strings.Contains(result.Body.String(), "签名无效") {
		t.Fatalf("bad signature: %s", result.Body.String())
	}
}

func TestEventRuleHMACCreatesRunOnce(t *testing.T) {
	t.Setenv("OPENITER_LOCAL_WORKSPACES", "")
	t.Setenv("OPENITER_PROJECT_DIR", t.TempDir())
	app := testApp(t)
	t.Setenv("OPENITER_TEST_EVENT_SECRET", "event-test-secret")
	rule := EventRule{ID: "tb-bug", Name: "TB 缺陷", Source: "TB", WorkflowID: "openspec-bug", Environment: "dev", Priority: "P1", Type: "bug", Enabled: true, SecretRef: "OPENITER_TEST_EVENT_SECRET", Space: "test"}
	_ = app.Update(func(d *Data) error { d.EventRules[rule.ID] = rule; return nil })
	body := `{"event_id":"TB-1","title":"导出失败","description":"CSV 导出 500","acceptance":"导出成功"}`
	mac := hmac.New(sha256.New, []byte("event-test-secret"))
	_, _ = mac.Write([]byte(body))
	signature := hex.EncodeToString(mac.Sum(nil))
	request := func(sign string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/events/"+rule.ID+"/ingest", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-OpenIter-Signature", sign)
		result := httptest.NewRecorder()
		app.Routes().ServeHTTP(result, req)
		return result
	}
	if unsigned := request(""); unsigned.Code != http.StatusUnauthorized || unsigned.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("unsigned event: %d %s", unsigned.Code, unsigned.Body.String())
	}
	first := request(signature)
	if first.Code != http.StatusCreated {
		t.Fatalf("first: %d %s", first.Code, first.Body.String())
	}
	second := request(signature)
	var response map[string]string
	_ = json.Unmarshal(second.Body.Bytes(), &response)
	if response["status"] != "duplicate" {
		t.Fatalf("second: %s", second.Body.String())
	}
	data, _ := app.Data()
	if len(data.Runs) != 1 {
		t.Fatalf("runs: %d", len(data.Runs))
	}
	time.Sleep(400 * time.Millisecond)
}

func TestMCPReadOnlyAndWrite(t *testing.T) {
	t.Setenv("OPENITER_LOCAL_WORKSPACES", "")
	t.Setenv("OPENITER_PROJECT_DIR", t.TempDir())
	app := testApp(t)
	user := User{Name: "tester", Space: "test", Role: "member"}
	call := func(method string, params map[string]any) MCPResponse {
		payload, _ := json.Marshal(MCPRequest{JSONRPC: "2.0", ID: 1, Method: method, Params: params})
		req := httptest.NewRequest("POST", "/", strings.NewReader(string(payload)))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(context.WithValue(req.Context(), userKey{}, user))
		result := httptest.NewRecorder()
		app.mcpHandle(result, req)
		var response MCPResponse
		_ = json.Unmarshal(result.Body.Bytes(), &response)
		return response
	}
	if response := call("tools/list", nil); response.Error != nil {
		t.Fatalf("tools/list: %v", response.Error)
	}
	if response := call("tools/call", map[string]any{"name": "openiter_create_work_item", "arguments": map[string]any{"title": "T", "acceptance": "A"}}); response.Error == nil {
		t.Fatal("write allowed without key")
	}
	t.Setenv("OPENITER_MCP_KEY", "mcp-key")
	req, _ := json.Marshal(MCPRequest{JSONRPC: "2.0", ID: 1, Method: "tools/call", Params: map[string]any{"name": "openiter_create_work_item", "arguments": map[string]any{"title": "T", "acceptance": "A"}}})
	authorized := httptest.NewRequest("POST", "/", strings.NewReader(string(req)))
	authorized.Header.Set("Content-Type", "application/json")
	authorized.Header.Set("X-Api-Key", "mcp-key")
	authorized = authorized.WithContext(context.WithValue(authorized.Context(), userKey{}, user))
	result := httptest.NewRecorder()
	app.mcpHandle(result, authorized)
	if result.Code != http.StatusOK {
		t.Fatalf("authorized status: %d", result.Code)
	}
	data, _ := app.Data()
	if len(data.Runs) != 1 {
		t.Fatalf("runs: %d", len(data.Runs))
	}
}

func TestBoundSkillsPreviewDownloadAndProjectInstall(t *testing.T) {
	t.Setenv("OPENITER_LOCAL_INSTALL", "1")
	app := testApp(t)
	app.Users["operator"] = User{Name: "operator", Password: "test-password", Role: "admin", Space: "test"}
	project := t.TempDir()
	if err := app.RememberDevice(app.Users["operator"], "skills-device", "Skills Device"); err != nil {
		t.Fatal(err)
	}
	if err := app.Update(func(data *Data) error {
		data.LocalProjects["local"] = model.LocalProject{ID: "local", Space: "test", ProjectDir: project}
		data.LocalProjects["remote"] = model.LocalProject{ID: "remote", Space: "test", DeviceID: "skills-device", ProjectDir: "/remote/project"}
		data.LocalProjects["other"] = model.LocalProject{ID: "other", Space: "another-space", ProjectDir: project}
		data.Configs["test-agent"] = Config{ID: "test-agent", Kind: "agent", SkillIDs: []string{"review", "disabled"}}
		data.Assistant.Skills = []model.AssistantSkill{
			{ID: "review", Name: "Review", Content: "Review the changes", Enabled: true},
			{ID: "unbound", Name: "Unbound", Content: "Unbound content", Enabled: true},
			{ID: "disabled", Name: "Disabled", Content: "Disabled content"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	router := app.Routes()
	request := func(method, action, payload string, wantStatus int) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/export/"+action+"/opencode?agent=test-agent", strings.NewReader(payload))
		req.SetBasicAuth("operator", "test-password")
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if out.Code != wantStatus {
			t.Fatalf("%s: %d %s", action, out.Code, out.Body.String())
		}
		return out
	}
	const skillPath = ".opencode/skills/review/SKILL.md"
	preview := request("GET", "preview", "", http.StatusOK)
	var bundle model.ExportBundle
	if err := json.Unmarshal(preview.Body.Bytes(), &bundle); err != nil {
		t.Fatal(err)
	}
	if len(bundle.Files) != 2 || bundle.Files[0].Path != skillPath {
		t.Fatalf("expected only the bound skill and install instructions: %+v", bundle.Files)
	}
	download := request("GET", "download", "", http.StatusOK).Body.Bytes()
	archive, err := zip.NewReader(bytes.NewReader(download), int64(len(download)))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 2 || archive.File[0].Name != "openiter-opencode/"+skillPath {
		t.Fatal("download does not match preview")
	}
	request("POST", "install", `{"projectId":"other"}`, http.StatusBadRequest)
	request("POST", "install", `{"projectId":"local","projectDir":"/stale"}`, http.StatusConflict)
	request("POST", "install", `{"projectId":"remote"}`, http.StatusConflict)
	request("POST", "install", `{"projectId":"local"}`, http.StatusOK)
	queued := request("POST", "dispatch", `{"projectId":"remote","queueOffline":true}`, http.StatusAccepted)
	var job model.ConfigDispatch
	if err := json.Unmarshal(queued.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.DeviceID != "skills-device" || job.ProjectDir != "/remote/project" || job.Scope != "project" || job.Status != "queued" {
		t.Fatalf("wrong project destination: %+v", job)
	}
	installed, err := os.ReadFile(filepath.Join(project, skillPath))
	if err != nil || string(installed) != bundle.Files[0].Content {
		t.Fatalf("installed skill does not match preview: %s, %v", installed, err)
	}
}

func TestChatPrepareOrcaInstallsAndConfiguresOpenCode(t *testing.T) {
	home := t.TempDir()
	binary := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\necho 'OpenCode test'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("OPENITER_OPENCODE_BIN", binary)
	t.Setenv("OPENITER_LOCAL_INSTALL", "1")

	app := testApp(t)
	user := User{Name: "operator", Role: "admin", Space: "test"}
	result, _, _, err := app.callPlatformChatTool(context.Background(), user, ChatScope{}, LocalProject{}, "", "", "", "", func(string, any) {}, ToolCall{Name: "openiter_prepare_orca", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	var setup struct {
		Available  bool `json:"available"`
		Configured bool `json:"configured"`
	}
	if err := json.Unmarshal([]byte(result), &setup); err != nil || !setup.Available || !setup.Configured {
		t.Fatalf("OpenCode/Orca setup result: %s, %v", result, err)
	}
	config := filepath.Join(home, ".config", "opencode", "opencode.json")
	if _, err := os.Stat(config); err != nil {
		t.Fatalf("OpenCode MCP/Skills 配置没有落盘：%v", err)
	}
	if !orcaUserConfigReady() {
		contents, _ := os.ReadFile(config)
		t.Fatalf("OpenIter MCP 配置就绪状态未识别：%s", contents)
	}
}
