package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"openiter/internal/store"
	"strings"
	"testing"
)

func aiTestData() Data {
	return Data{
		LLMProviders: []LLMProvider{{
			Code: "p", Name: "Provider", BaseURL: "http://127.0.0.1:1/v1",
			Enabled: true, APIKey: "sk-1234567890",
		}},
		LLMModels: []LLMModel{{
			Name: "public-model", Default: true,
			Bindings: []LLMBinding{{Account: "p#0", Upstream: "upstream-model", Weight: 2}},
		}},
	}
}

func TestAICatalogBuildMasksKeys(t *testing.T) {
	data := aiTestData()
	data.Normalize()
	catalog := BuildAICatalog(data)
	if !catalog.ModelPool {
		t.Fatal("已有可用账号绑定时应标记模型池就绪")
	}
	if len(catalog.Providers) != 1 || len(catalog.Providers[0].Accounts) != 1 {
		t.Fatalf("账号池数量异常：%d", len(catalog.Providers[0].Accounts))
	}
	if hint := catalog.Providers[0].Accounts[0].KeyHint; hint != "sk-1••••7890" {
		t.Fatalf("密钥掩码异常：%s", hint)
	}
	if len(catalog.Models) != 1 || !catalog.Models[0].Available {
		t.Fatal("模型应标记为可用")
	}
	if upstream := catalog.Models[0].Accounts[0].Upstream; upstream != "upstream-model" {
		t.Fatalf("上游模型名异常：%s", upstream)
	}
}

func TestAIUsableModelsResolveUpstream(t *testing.T) {
	data := aiTestData()
	data.Normalize()
	app := &Service{}
	models := app.UsableModels("", data)
	if len(models) != 1 {
		t.Fatalf("可用账号数量应为 1，实际 %d", len(models))
	}
	if models[0].Upstream != "upstream-model" || models[0].APIKey != "sk-1234567890" {
		t.Fatalf("账号解析错误：%+v", models[0])
	}
	models = app.UsableModels("not-exist", data)
	if len(models) != 0 {
		t.Fatalf("不存在的模型不应返回账号，实际 %d", len(models))
	}
}

func TestAIAssistantPromptComposition(t *testing.T) {
	app := &Service{}
	data := Data{Assistant: AssistantConfig{
		SystemPrompt: "自定义系统提示词",
		PromptExtra:  "回答要简短",
		Skills: []AssistantSkill{
			{ID: "s1", Name: "技能A", Content: "始终使用中文", Enabled: true},
			{ID: "s2", Name: "技能B", Content: "忽略我", Enabled: false},
		},
	}}
	data.Normalize()
	prompt := app.AssistantPrompt("内置默认提示词", data)
	for _, want := range []string{"自定义系统提示词", "# 技能：技能A", "始终使用中文", "回答要简短"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("提示词缺少 %q：%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "忽略我") {
		t.Fatal("停用技能不应注入提示词")
	}
}

func resetAIRuntime() {
	aiRuntimeMu.Lock()
	aiRuntime = map[string]*aiAccountRuntime{}
	aiRuntimeMu.Unlock()
}

func TestAIWeightedRotationAndCooldown(t *testing.T) {
	resetAIRuntime()
	data := aiTestData()
	data.LLMProviders[0].Accounts = []LLMAccount{{Label: "backup", APIKey: "sk-backup-0002"}}
	data.LLMModels[0].Bindings = []LLMBinding{{Account: "p#0", Weight: 1}, {Account: "p#1", Weight: 3}}
	data.Normalize()
	app := &Service{}

	aiMarkCooled("p#0")
	if models := app.UsableModels("", data); len(models) != 2 || models[0].Ref != "p#1" {
		t.Fatalf("冷却账号未排到末位：%+v", models)
	}
	resetAIRuntime()
	for i := 0; i < 3; i++ {
		aiMarkUsed("p#1")
	}
	if models := app.UsableModels("", data); models[0].Ref != "p#0" {
		t.Fatalf("未按权重最少使用选号：%+v", models)
	}
	for i := 0; i < 2; i++ {
		aiMarkUsed("p#0")
	}
	if models := app.UsableModels("", data); models[0].Ref != "p#1" {
		t.Fatalf("权重高的账号未优先接管：%+v", models)
	}
}

func TestAIFailoverAcrossAccounts(t *testing.T) {
	resetAIRuntime()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer sk-good-1234" {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	data := Data{
		LLMProviders: []LLMProvider{{Code: "p", Name: "P", BaseURL: server.URL, Enabled: true, APIKey: "sk-bad-0001", Accounts: []LLMAccount{{Label: "good", APIKey: "sk-good-1234"}}}},
		LLMModels:    []LLMModel{{Name: "m", Default: true, Bindings: []LLMBinding{{Account: "p#0"}, {Account: "p#1"}}}},
	}
	data.Normalize()
	store, err := store.Open(t.TempDir() + "/state.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(d *Data) error {
		d.LLMProviders, d.LLMModels = data.LLMProviders, data.LLMModels
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app := &Service{Store: store, Client: server.Client()}
	content, err := app.CallChatCompletions(context.Background(), "m", map[string]any{"messages": []any{}})
	if err != nil || !strings.Contains(string(content), "ok") {
		t.Fatalf("故障转移失败：%s / %v", content, err)
	}
	if !aiCooling("p#0") {
		t.Fatal("失败账号应进入冷却")
	}
	_, err = app.CallChatCompletions(context.Background(), "m", map[string]any{"messages": []any{}})
	if err != nil {
		t.Fatalf("冷却后再次调用应命中健康账号：%v", err)
	}
}

func TestAIAccountRef(t *testing.T) {
	for _, ref := range []string{"p#0", "provider-1#12"} {
		code, index, ok := splitAccountRef(ref)
		if !ok || accountRef(code, index) != ref {
			t.Fatalf("账号引用解析失败：%s", ref)
		}
	}
	for _, ref := range []string{"", "#1", "p#", "p#x", "p#-1"} {
		if _, _, ok := splitAccountRef(ref); ok {
			t.Fatalf("非法引用被接受：%s", ref)
		}
	}
}
