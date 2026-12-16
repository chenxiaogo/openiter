package handler

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/service"
	"openiter/internal/store"
)

// 输入框执行器目录必须同时出现在独立接口与 bootstrap 里，
// 前端才能在首屏直接渲染下拉，并在安装/卸载 CLI 后刷新。
func TestChatExecutorCatalogExposed(t *testing.T) {
	state, err := store.Open(t.TempDir() + "/state.json")
	if err != nil {
		t.Fatal(err)
	}
	app := &Handler{Service: service.New(state, map[string]User{}, true, &http.Client{}, context.Background())}
	router := app.Routes()
	call := func(path string, target any) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Demo-Role", "platform_admin")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), target); err != nil {
			t.Fatalf("%s 响应无法解析：%v", path, err)
		}
	}
	var list []service.ChatExecutor
	call("/api/chat/executors", &list)
	if len(list) == 0 || list[0].ID != service.ChatExecutorBuiltin {
		t.Fatalf("执行器目录应以系统自带开头：%+v", list)
	}
	ids := map[string]bool{}
	for _, item := range list {
		ids[item.ID] = true
	}
	for _, want := range []string{"codex", "opencode", "codebuddy", "claude", "gemini", "copilot", "qwen", "cursor", "droid", "crush", "goose", "aider"} {
		if !ids[want] {
			t.Fatalf("执行器目录缺少 %s：%+v", want, list)
		}
	}
	var boot struct {
		Executors []service.ChatExecutor `json:"executors"`
	}
	call("/api/chat/bootstrap", &boot)
	if len(boot.Executors) == 0 {
		t.Fatal("bootstrap 未下发执行器目录")
	}
}

func TestChatExecutionSurvivesDisconnectAndDeduplicates(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(service.New(state, nil, true, http.DefaultClient, context.Background()))
	owner := demoIdentities[model.UserTypePlatformAdmin]
	legacy := model.ChatSession{
		ID: "legacy-pipeline", Owner: owner.Name, Space: owner.Space, OrgID: owner.OrgID,
		Kind: "group", Mode: model.ChatModePipeline, Title: "旧研发会话",
		Pipeline: &model.PipelineState{Status: "completed", Stages: []model.PipelineStage{{ID: "requirement", Status: "completed", Output: "原有产物"}}},
	}
	if err := app.Update(func(data *model.Data) error {
		data.Sessions[legacy.ID] = legacy
		data.Messages[legacy.ID] = []model.ChatMessage{{ID: "previous-message", SessionID: legacy.ID, Role: "user", Content: "原有记录"}}
		child := legacy
		child.ID, child.ConversationID = "child-pipeline", legacy.ID
		data.Sessions[child.ID] = child
		other := legacy
		other.ID, other.Owner = "another-owner", "another-user"
		data.Sessions[other.ID] = other
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	project, err := app.SaveLocalProject(owner, service.LocalProjectInput{Name: "测试项目", ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	probeLog := filepath.Join(t.TempDir(), "probe.log")
	binary := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$OPENITER_TEST_PROBE_LOG\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_TEST_PROBE_LOG", probeLog)
	t.Setenv("OPENITER_CODEX_BIN", binary)
	command, err := json.Marshal([]string{"sh", "-c", `printf x >> count
printf '%s\n' '{"type":"item.completed","item":{"id":"read","type":"command_execution","status":"completed"}}'
for i in $(seq 1 100); do [ -f release ] && break; sleep 0.05; done
[ -f release ] && printf '%s\n' '{"type":"item.completed","item":{"id":"reply","type":"agent_message","text":"执行完成"}}'`})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_EXECUTOR_CMD_CODEX", string(command))
	router := app.Routes()
	body, err := json.Marshal(service.ChatExecutionRequest{ID: "exec-reconnect", Executor: "codex", WorkspaceID: project.ID, Question: "查看项目"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(ctx context.Context, method, path, role, body string, want int) []byte {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		req.Header.Set("X-Demo-Role", role)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d: %s", method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	ctx, disconnect := context.WithCancel(context.Background())
	defer disconnect()
	first := request(ctx, http.MethodPost, "/api/chat/executions", owner.Type, string(body), http.StatusAccepted)
	if output, err := os.ReadFile(probeLog); !os.IsNotExist(err) {
		t.Fatalf("接收执行任务不应探测版本或模型：%q, %v", output, err)
	}
	disconnect()
	second := request(context.Background(), http.MethodPost, "/api/chat/executions", owner.Type, string(body), http.StatusAccepted)
	var initial, latest model.ChatExecution
	if err := json.Unmarshal(first, &initial); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(second, &latest); err != nil || latest.SessionID != initial.SessionID {
		t.Fatalf("重复请求应返回同一个会话: %+v, %v", latest, err)
	}
	statusPath := "/api/chat/executions/" + initial.ID
	request(context.Background(), http.MethodGet, statusPath, model.UserTypeEnterpriseMember, "", http.StatusNotFound)
	streamServer := httptest.NewServer(router)
	defer streamServer.Close()
	streamCtx, cancelStream := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelStream()
	streamReq, err := http.NewRequestWithContext(streamCtx, http.MethodGet, streamServer.URL+statusPath+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	streamReq.Header.Set("X-Demo-Role", owner.Type)
	stream, err := streamServer.Client().Do(streamReq)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	if stream.StatusCode != http.StatusOK {
		t.Fatalf("进展流状态码：%d", stream.StatusCode)
	}
	var event string
	var sawTool, sawFinalText, sawDone bool
	scanner := bufio.NewScanner(stream.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if name, ok := strings.CutPrefix(line, "event: "); ok {
			event = name
			continue
		}
		value, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		switch event {
		case "progress":
			if !sawTool && strings.Contains(value, `"id":"read"`) {
				sawTool = true
				if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			sawFinalText = sawFinalText || strings.Contains(value, "执行完成")
		case "done":
			if !sawFinalText || !strings.Contains(value, `"status":"completed"`) {
				t.Fatalf("终态前应收到最后的正文进度：%s", value)
			}
			sawDone = true
		}
	}
	if err := scanner.Err(); err != nil || !sawTool || !sawDone {
		t.Fatalf("进展流未完整送达：执行中工具=%t, 结束事件=%t, error=%v", sawTool, sawDone, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for latest.Status == "running" && time.Now().Before(deadline) {
		payload := request(context.Background(), http.MethodGet, statusPath, owner.Type, "", http.StatusOK)
		if err := json.Unmarshal(payload, &latest); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if latest.Status != "completed" {
		t.Fatalf("断开请求后任务应继续完成: %+v", latest)
	}
	var messages []model.ChatMessage
	payload := request(context.Background(), http.MethodGet, "/api/chat/sessions/"+initial.SessionID+"/messages", owner.Type, "", http.StatusOK)
	if err := json.Unmarshal(payload, &messages); err != nil || len(messages) != 2 || messages[1].Content != "执行完成" {
		t.Fatalf("应只保存一轮消息: %+v, %v", messages, err)
	}
	if reply := messages[1]; reply.ExecutionStatus != "completed" || len(reply.ExecutionTools) != 1 || reply.ExecutionTools[0].Status != "completed" {
		t.Fatalf("历史消息应保留执行结果及工具步骤: %+v", reply)
	}
	if count, err := os.ReadFile(filepath.Join(dir, "count")); err != nil || string(count) != "x" {
		t.Fatalf("命令应只执行一次: %q, %v", count, err)
	}

	t.Setenv("OPENITER_EXECUTOR_CMD_CODEX", `["sleep","30"]`)
	const stopID = "exec-stop"
	startIn := func(sessionID string, status int) []byte {
		t.Helper()
		body, err := json.Marshal(service.ChatExecutionRequest{ID: stopID, SessionID: sessionID, Executor: "codex", WorkspaceID: project.ID, Question: "继续旧会话"})
		if err != nil {
			t.Fatal(err)
		}
		return request(context.Background(), http.MethodPost, "/api/chat/executions", owner.Type, string(body), status)
	}
	startIn("child-pipeline", http.StatusBadRequest)
	startIn("another-owner", http.StatusBadRequest)
	payload = startIn(legacy.ID, http.StatusAccepted)
	if err := json.Unmarshal(payload, &latest); err != nil || latest.SessionID != legacy.ID {
		t.Fatalf("旧流水线主会话应原地继续: %+v, %v", latest, err)
	}
	stored, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if saved := stored.Sessions[legacy.ID]; saved.Pipeline == nil || saved.Pipeline.Stages[0].Output != "原有产物" {
		t.Fatalf("旧流水线产物应保留: %+v", saved)
	}
	if history := stored.Messages[legacy.ID]; len(history) != 2 || history[0].Content != "原有记录" || history[1].Content != "继续旧会话" {
		t.Fatalf("旧会话应保留历史并继续记录: %+v", history)
	}
	stopPath := "/api/chat/executions/" + stopID
	request(context.Background(), http.MethodPost, stopPath+"/stop", model.UserTypeEnterpriseMember, "", http.StatusNotFound)
	request(context.Background(), http.MethodPost, stopPath+"/stop", owner.Type, "", http.StatusOK)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		payload := request(context.Background(), http.MethodGet, stopPath, owner.Type, "", http.StatusOK)
		if err := json.Unmarshal(payload, &latest); err != nil {
			t.Fatal(err)
		}
		if latest.Status == "cancelled" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("主动停止应进入已停止状态: %+v", latest)
}

// 执行器图片附件：大于默认请求体上限的图片也要能提交；落盘路径进提示词，执行后清理。
func TestChatExecutionWithImages(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(service.New(state, nil, true, http.DefaultClient, context.Background()))
	owner := demoIdentities[model.UserTypePlatformAdmin]
	dir := t.TempDir()
	project, err := app.SaveLocalProject(owner, service.LocalProjectInput{Name: "图片项目", ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_CODEX_BIN", "sh")
	script := `printf '%s' "$0" > prompt.txt && path=$(grep -o '[^ ]*image-1\.png' prompt.txt | head -1) && cat "$path" > seen.txt`
	command, err := json.Marshal([]string{"sh", "-c", script, "{prompt}"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_EXECUTOR_CMD_CODEX", string(command))
	// 300KB dataURL 超过普通接口的 256KB 上限，用来守住图片接口的请求体上限。
	image := "data:image/png;base64," + strings.Repeat("A", 300<<10)
	body, err := json.Marshal(service.ChatExecutionRequest{ID: "exec-image", Executor: "codex", WorkspaceID: project.ID, Question: "看图改代码", Images: []string{image}})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Demo-Role", owner.Type)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.Routes().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d: %s", method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	var execution model.ChatExecution
	if err := json.Unmarshal(request(http.MethodPost, "/api/chat/executions", string(body), http.StatusAccepted), &execution); err != nil {
		t.Fatal(err)
	}
	path := "/api/chat/executions/" + execution.ID
	deadline := time.Now().Add(5 * time.Second)
	for execution.Status == "running" && time.Now().Before(deadline) {
		if err := json.Unmarshal(request(http.MethodGet, path, "", http.StatusOK), &execution); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if execution.Status != "completed" {
		t.Fatalf("带图片的执行应完成: %+v", execution)
	}
	prompt, err := os.ReadFile(filepath.Join(dir, "prompt.txt"))
	if err != nil || !strings.Contains(string(prompt), "【用户发送的图片附件】") || !strings.Contains(string(prompt), "image-1.png") {
		t.Fatalf("提示词应包含图片路径: %q %v", prompt, err)
	}
	if seen, err := os.ReadFile(filepath.Join(dir, "seen.txt")); err != nil || len(seen) == 0 {
		t.Fatalf("执行时图片文件应可读取: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".openiter-attachments-") {
			t.Fatalf("执行后应清理临时附件目录: %s", entry.Name())
		}
	}
	var messages []model.ChatMessage
	payload := request(http.MethodGet, "/api/chat/sessions/"+execution.SessionID+"/messages", "", http.StatusOK)
	if err := json.Unmarshal(payload, &messages); err != nil || len(messages) != 2 || messages[0].Role != "user" {
		t.Fatalf("应保留一轮完整消息: %+v %v", messages, err)
	}
	if !strings.Contains(messages[0].Images, "data:image/png") {
		t.Fatalf("用户消息应保存图片附件: %+v", messages[0])
	}
}
