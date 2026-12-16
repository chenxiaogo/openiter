package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/store"
)

// sseUpstream 模拟 OpenAI 兼容的流式端点：逐块推送 delta，最后补一条用量。
func sseUpstream(chunks ...string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for _, chunk := range chunks {
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", chunk)
			if flusher != nil {
				flusher.Flush()
			}
		}
		_, _ = fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
}

// newStreamService 构造一个只挂单个账号的 Service，便于验证流式调用。
func newStreamService(t *testing.T, upstream *httptest.Server) *Service {
	t.Helper()
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Update(func(d *Data) error {
		d.LLMProviders = []LLMProvider{{Code: "p", Name: "P", BaseURL: upstream.URL, Enabled: true, APIKey: "sk-1234567890"}}
		d.LLMModels = []LLMModel{{Name: "m", Default: true, Bindings: []LLMBinding{{Account: "p#0"}}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return &Service{Store: state, Client: upstream.Client()}
}

// 流式调用要边收边回调增量，并把用量落库（否则「实时渲染」和成本统计都会失真）。
func TestCallChatCompletionsStreamPushesDeltas(t *testing.T) {
	resetAIRuntime()
	upstream := sseUpstream("你", "好", "，世界")
	defer upstream.Close()
	app := newStreamService(t, upstream)

	var deltas []string
	text, err := app.CallChatCompletionsStream(context.Background(), "m", map[string]any{"messages": []any{}}, AIUsageMeta{Source: "chat"}, func(delta string) {
		deltas = append(deltas, delta)
	})
	if err != nil {
		t.Fatalf("流式调用失败：%v", err)
	}
	if text != "你好，世界" {
		t.Fatalf("完整正文 = %q", text)
	}
	if len(deltas) != 3 || deltas[0] != "你" || deltas[2] != "，世界" {
		t.Fatalf("增量回调 = %v", deltas)
	}
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.AIUsage) != 1 {
		t.Fatalf("应记录一条用量，实际 %d", len(data.AIUsage))
	}
	if entry := data.AIUsage[0]; entry.PromptTokens != 10 || entry.OutputTokens != 5 || entry.Status != "success" {
		t.Fatalf("流式用量记录错误：%+v", entry)
	}
}

// 网关忽略 stream=true 直接返回完整 JSON 时，不能把 JSON 当 SSE 读空。
func TestCallChatCompletionsStreamFallsBackToJSON(t *testing.T) {
	resetAIRuntime()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"完整回复"}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`))
	}))
	defer upstream.Close()
	app := newStreamService(t, upstream)

	text, err := app.CallChatCompletionsStream(context.Background(), "m", map[string]any{"messages": []any{}}, AIUsageMeta{Source: "chat"}, nil)
	if err != nil {
		t.Fatalf("非流式兜底失败：%v", err)
	}
	if text != "完整回复" {
		t.Fatalf("正文 = %q", text)
	}
}

// 迟迟不出字：超时后换下一个账号，而不是无限等（这次 3 分钟卡死的直接原因）。
func TestSilentTimeoutSwitchesToNextAccount(t *testing.T) {
	resetAIRuntime()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer sk-slow-0001" {
			time.Sleep(2 * time.Second)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer upstream.Close()
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Update(func(d *Data) error {
		d.LLMProviders = []LLMProvider{{
			Code: "p", Name: "P", BaseURL: upstream.URL, Enabled: true, APIKey: "sk-slow-0001",
			Accounts: []LLMAccount{{Label: "fast", APIKey: "sk-fast-0001"}},
		}}
		d.LLMModels = []LLMModel{{Name: "m", Default: true, Bindings: []LLMBinding{{Account: "p#0"}, {Account: "p#1"}}}}
		d.RouteSettings.OnSilent = "1"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app := &Service{Store: state, Client: upstream.Client()}

	started := time.Now()
	content, err := app.CallChatCompletions(context.Background(), "m", map[string]any{"messages": []any{}})
	if err != nil {
		t.Fatalf("静默超时后应切到健康账号：%v", err)
	}
	if string(content) == "" {
		t.Fatal("应返回健康账号的响应")
	}
	if elapsed := time.Since(started); elapsed > 1900*time.Millisecond {
		t.Fatalf("静默超时未生效，耗时 %v", elapsed)
	}
	if !aiCooling("p#0") {
		t.Fatal("超时账号应进入冷却")
	}
}

// 用户停止 / 连接断开要翻译成「已中止」，不能把 context canceled 抛给用户。
func TestCancelledStreamMapsToErrAICancelled(t *testing.T) {
	resetAIRuntime()
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-release
	}))
	defer func() { close(release); upstream.Close() }()
	app := newStreamService(t, upstream)

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	_, err := app.CallChatCompletionsStream(ctx, "m", map[string]any{"messages": []any{}}, AIUsageMeta{Source: "chat"}, nil)
	if !errors.Is(err, ErrAICancelled) {
		t.Fatalf("取消应映射为 ErrAICancelled，实际 %v", err)
	}
}

// 「迟迟不出字」不再默认一直等：老数据里的 wait 迁移成 2 分钟上限。
func TestRouteSettingsSilentDefault(t *testing.T) {
	settings := AIRouteSettings{OnSilent: "wait"}
	settings.Normalize()
	if settings.OnSilent != "120" {
		t.Fatalf("wait 应迁移成 120 秒，实际 %q", settings.OnSilent)
	}
	if timeout := settings.SilentTimeout(); timeout != 2*time.Minute {
		t.Fatalf("静默超时 = %v", timeout)
	}
	// 显式配置仍然生效。
	explicit := AIRouteSettings{OnSilent: "60"}
	explicit.Normalize()
	if timeout := explicit.SilentTimeout(); timeout != time.Minute {
		t.Fatalf("显式配置被覆盖：%v", timeout)
	}
}

// 阶段执行被中止时，状态要标成 cancelled（而不是 failed），并保留已产出的部分。
func TestRunPipelineMarksCancelledStage(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(st, map[string]model.User{}, false, &http.Client{}, context.Background())
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"## 结论\"}}]}\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-release
	}))
	defer func() { close(release); upstream.Close() }()
	t.Setenv("OPENITER_MODEL_URL", upstream.URL)
	t.Setenv("OPENITER_MODEL_KEY", "test-key")
	t.Setenv("OPENITER_MODEL", "test-model")

	user := User{Name: "dev", Space: "team-a", OrgID: "org-a", Role: "admin"}
	if err := app.Update(func(d *Data) error {
		d.Configs["team-a-line"] = Config{ID: "team-a-line", Name: "研发交付", Kind: "agent-line",
			Capabilities: []model.AgentCapability{
				{ID: "requirement", Name: "需求理解"},
				{ID: "coding", Name: "功能开发"},
			}}
		d.Configs["agent-req"] = Config{ID: "agent-req", Name: "需求分析", Kind: "agent", Group: "team-a-line", Category: "requirement", Version: 1}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	var events []string
	if err := app.RunPipeline(ctx, PipelineRequest{User: user, Question: "给订单列表加筛选", Group: "team-a-line"}, func(event string, _ any) {
		events = append(events, event)
	}); err != nil {
		t.Fatal(err)
	}

	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	var found *ChatSession
	for _, session := range data.Sessions {
		if session.Pipeline != nil && session.Owner == user.Name {
			s := session
			found = &s
			break
		}
	}
	if found == nil {
		t.Fatal("未创建流水线会话")
	}
	first := found.Pipeline.Stages[0]
	if first.Status != "cancelled" {
		t.Fatalf("中止阶段状态 = %q，期望 cancelled", first.Status)
	}
	if first.Error != ErrAICancelled.Error() {
		t.Fatalf("中止文案 = %q", first.Error)
	}
	if first.Output != "## 结论" {
		t.Fatalf("已产出的部分应保留，实际 %q", first.Output)
	}
	// 后续阶段不应继续执行。
	if found.Pipeline.Stages[1].Status != "pending" {
		t.Fatalf("中止后不应继续执行：%q", found.Pipeline.Stages[1].Status)
	}
	// 增量事件要真的推给前端，否则「边生成边渲染」无从谈起。
	hasDelta := false
	for _, event := range events {
		if event == "stage_delta" {
			hasDelta = true
		}
	}
	if !hasDelta {
		t.Fatalf("缺少 stage_delta 事件：%v", events)
	}
}
