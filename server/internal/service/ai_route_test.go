package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"openiter/internal/store"
	"testing"
)

func routeTestData() Data {
	return Data{
		LLMProviders: []LLMProvider{
			{Code: "strong", Name: "Strong", BaseURL: "http://127.0.0.1:1/v1", Enabled: true, APIKey: "sk-strong-0001", Priority: 10},
			{Code: "cheap", Name: "Cheap", BaseURL: "http://127.0.0.1:2/v1", Enabled: true, APIKey: "sk-cheap-0001", Priority: 1},
		},
		LLMModels: []LLMModel{
			{Name: "gpt-4o", PriceInput: 10, PriceOutput: 30, Bindings: []LLMBinding{{Account: "strong#0"}}},
			{Name: "gpt-4o-mini", PriceInput: 1, PriceOutput: 3, Bindings: []LLMBinding{{Account: "cheap#0"}}},
		},
		AIRouteGroups: []AIRouteGroup{{
			ID: "g1", Name: "smart-route", Strategy: RouteStrategySmart, Enabled: true,
			Models: []string{"gpt-4o", "gpt-4o-mini"},
		}},
	}
}

func TestRouteModelOrder(t *testing.T) {
	data := routeTestData()
	data.Normalize()
	group, ok := RouteGroupByName(data, "SMART-ROUTE")
	if !ok {
		t.Fatal("路由组应按名称大小写不敏感命中")
	}
	// 短请求：便宜优先。
	short := RouteModelOrder(group, data, 100, nil)
	if len(short) != 2 || short[0] != "gpt-4o-mini" {
		t.Fatalf("短请求应先走便宜模型：%v", short)
	}
	// 长请求：强模型优先。
	long := RouteModelOrder(group, data, 4000, nil)
	if long[0] != "gpt-4o" {
		t.Fatalf("长请求应先走强模型：%v", long)
	}
	// 便宜优先策略：按单价升序。
	cheapGroup := group
	cheapGroup.Strategy = RouteStrategyCheap
	if order := RouteModelOrder(cheapGroup, data, 4000, nil); order[0] != "gpt-4o-mini" {
		t.Fatalf("cheap 策略应按单价升序：%v", order)
	}
	// 最快优先：按实测延迟升序，未知延迟排后面。
	fastGroup := group
	fastGroup.Strategy = RouteStrategyFast
	if order := RouteModelOrder(fastGroup, data, 0, map[string]float64{"gpt-4o-mini": 900}); order[0] != "gpt-4o-mini" {
		t.Fatalf("fast 策略应按延迟升序：%v", order)
	}
	// 计划优先：供应商优先级高的排前面。
	planGroup := group
	planGroup.Strategy = RouteStrategyPlan
	if order := RouteModelOrder(planGroup, data, 0, nil); order[0] != "gpt-4o" {
		t.Fatalf("plan 策略应优先高优先级账号：%v", order)
	}
	// 成员模型不存在时被过滤，全部失效则返回空链。
	missing := group
	missing.Models = []string{"not-exist"}
	if order := RouteModelOrder(missing, data, 0, nil); len(order) != 0 {
		t.Fatalf("不存在的成员应被过滤：%v", order)
	}
}

func TestPromptChars(t *testing.T) {
	payload := map[string]any{"messages": []any{
		map[string]any{"role": "system", "content": "你好"},
		map[string]any{"role": "user", "content": "帮我把这个需求拆成任务"},
	}}
	if chars := PromptChars(payload); chars != 13 {
		t.Fatalf("字符估算错误：%d", chars)
	}
	if chars := PromptChars(map[string]any{"prompt": "abc"}); chars != 3 {
		t.Fatalf("prompt 字段估算错误：%d", chars)
	}
}

func TestAIRouteTemplates(t *testing.T) {
	templates := AIRouteTemplates(routeTestData())
	if len(templates) != 6 {
		t.Fatalf("模板数量应为 6，实际 %d", len(templates))
	}
	for _, template := range templates {
		if template.Name == "" || template.Description == "" || !ValidRouteStrategy(template.Strategy) {
			t.Fatalf("模板定义不完整：%+v", template)
		}
		if len(template.Suggested) == 0 {
			t.Fatalf("模板应给出建议成员：%s", template.ID)
		}
	}
}

func TestCallChatCompletionsThroughRouteGroup(t *testing.T) {
	resetAIRuntime()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"fallback-ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer good.Close()
	state, err := store.Open(t.TempDir() + "/state.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Update(func(d *Data) error {
		d.LLMProviders = []LLMProvider{
			{Code: "dead", Name: "Dead", BaseURL: "http://127.0.0.1:1/v1", Enabled: true, APIKey: "sk-dead-0001"},
			{Code: "live", Name: "Live", BaseURL: good.URL, Enabled: true, APIKey: "sk-live-0001"},
		}
		d.LLMModels = []LLMModel{
			{Name: "primary-model", PriceInput: 1, PriceOutput: 1, Bindings: []LLMBinding{{Account: "dead#0"}}},
			{Name: "backup-model", PriceInput: 2, PriceOutput: 4, Bindings: []LLMBinding{{Account: "live#0"}}},
		}
		d.AIRouteGroups = []AIRouteGroup{{ID: "g1", Name: "永不卡住", Strategy: RouteStrategyFailover, Enabled: true, Models: []string{"primary-model", "backup-model"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app := &Service{Store: state, Client: good.Client()}
	content, err := app.CallChatCompletions(context.Background(), "永不卡住", map[string]any{"messages": []any{}})
	if err != nil {
		t.Fatalf("路由组应兜底到可用模型：%v", err)
	}
	if string(content) == "" {
		t.Fatal("应返回兜底模型的响应")
	}
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.AIUsage) != 1 || data.AIUsage[0].Model != "backup-model" {
		t.Fatalf("用量应归属实际命中的模型：%+v", data.AIUsage)
	}
	// 排除供应商后可用链为空，应明确报错而不是静默成功。
	if err := state.Update(func(d *Data) error {
		d.RouteSettings.ExcludeProviders = []string{"live"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CallChatCompletions(context.Background(), "永不卡住", map[string]any{"messages": []any{}}); err == nil {
		t.Fatal("排除全部供应商后应报错")
	}
}
