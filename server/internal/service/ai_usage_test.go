package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"openiter/internal/store"
	"testing"
	"time"
)

func TestAITokenAllowsModelAndExpiry(t *testing.T) {
	all := AIToken{Name: "all"}
	if !all.AllowsModel("any-model") {
		t.Fatal("未配置模型范围时应放行全部模型")
	}
	scoped := AIToken{Models: []string{"gpt-4o", "Qwen-Plus"}}
	if !scoped.AllowsModel("qwen-plus") {
		t.Fatal("模型白名单应大小写不敏感")
	}
	if scoped.AllowsModel("gpt-3.5") {
		t.Fatal("白名单外的模型应被拒绝")
	}
	if (AIToken{}).Expired(time.Now()) {
		t.Fatal("未设置过期时间应视为长期有效")
	}
	// 减 48 小时而不是 1 小时：凌晨执行时 -1h 仍落在当天，会误判为未过期。
	expired := AIToken{ExpiresAt: time.Now().Add(-48 * time.Hour).Format("2006-01-02")}
	if !expired.Expired(time.Now()) {
		t.Fatal("过期日期应判定为已过期")
	}
	future := AIToken{ExpiresAt: time.Now().Add(48 * time.Hour).Format("2006-01-02")}
	if future.Expired(time.Now()) {
		t.Fatal("未来日期不应判定为过期")
	}
}

func TestAIParseUsageAndCost(t *testing.T) {
	prompt, completion := AIParseUsage([]byte(`{"choices":[],"usage":{"prompt_tokens":120,"completion_tokens":80,"total_tokens":200}}`))
	if prompt != 120 || completion != 80 {
		t.Fatalf("用量解析错误：%d/%d", prompt, completion)
	}
	if prompt, completion := AIParseUsage([]byte(`not-json`)); prompt != 0 || completion != 0 {
		t.Fatal("非 JSON 响应应返回 0 用量")
	}
	model := LLMModel{PriceInput: 2, PriceOutput: 8}
	if cost := model.Cost(1_000_000, 500_000); cost != 6 {
		t.Fatalf("费用折算错误：%v", cost)
	}
	if cost := (LLMModel{}).Cost(1000, 1000); cost != 0 {
		t.Fatalf("未配置单价时费用应为 0：%v", cost)
	}
}

func TestBuildAIUsageSummary(t *testing.T) {
	now := time.Now()
	logs := []AIUsageLog{
		{ID: "1", At: now.Add(-2 * time.Hour).Format(time.RFC3339), Model: "m1", TokenID: "t1", TokenName: "默认令牌", Account: "p#0", AccountLabel: "主 Key", TotalTokens: 100, Cost: 0.1, LatencyMs: 200, Status: "success"},
		{ID: "2", At: now.Add(-1 * time.Hour).Format(time.RFC3339), Model: "m1", TokenID: "t1", TokenName: "默认令牌", Account: "p#0", AccountLabel: "主 Key", TotalTokens: 300, Cost: 0.3, LatencyMs: 400, Status: "failed"},
		{ID: "3", At: now.Add(-30 * 24 * time.Hour).Format(time.RFC3339), Model: "m2", TotalTokens: 999, Cost: 9, Status: "success"},
	}
	summary := BuildAIUsageSummary(logs, "7d", now.Add(-7*24*time.Hour), now)
	if summary.Requests != 2 || summary.Tokens != 400 {
		t.Fatalf("窗口内用量统计错误：%+v", summary)
	}
	if summary.Failed != 1 || summary.SuccessRate != 50 {
		t.Fatalf("成功率统计错误：%+v", summary)
	}
	if summary.AvgLatencyMs != 300 {
		t.Fatalf("平均耗时错误：%v", summary.AvgLatencyMs)
	}
	if len(summary.ByModel) != 1 || summary.ByModel[0].Key != "m1" {
		t.Fatalf("按模型聚合错误：%+v", summary.ByModel)
	}
	if len(summary.ByToken) != 1 || summary.ByToken[0].Requests != 2 {
		t.Fatalf("按令牌聚合错误：%+v", summary.ByToken)
	}
	if len(summary.Trend) != 8 {
		t.Fatalf("趋势应按自然日补齐 8 个点，实际 %d", len(summary.Trend))
	}
	if len(summary.Logs) != 2 || summary.Logs[0].ID != "2" {
		t.Fatalf("明细应按时间倒序：%+v", summary.Logs)
	}
	// 未知窗口回落到 7 天，避免前端传错参数时返回空数据。
	if fallback := BuildAIUsageSummary(logs, "unknown", now.Add(-7*24*time.Hour), now); fallback.Range != "7d" {
		t.Fatalf("未知窗口应回落到 7d：%s", fallback.Range)
	}
}

func TestBuildAITokenDTOsQuota(t *testing.T) {
	data := Data{
		AITokens: []AIToken{
			{ID: "t1", Name: "限额", KeyHint: "sk-o••••1234", Quota: 1},
			{ID: "t2", Name: "不限", KeyHint: "sk-o••••5678"},
		},
		AIUsage: []AIUsageLog{
			{TokenID: "t1", Cost: 0.4, TotalTokens: 100},
			{TokenID: "t1", Cost: 0.8, TotalTokens: 200},
		},
	}
	rows := BuildAITokenDTOs(data)
	if len(rows) != 2 {
		t.Fatalf("令牌数量异常：%d", len(rows))
	}
	byID := map[string]AITokenDTO{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	if used := byID["t1"].Used; used != 1.2 {
		t.Fatalf("已用额度错误：%v", used)
	}
	if remaining := byID["t1"].Remaining; remaining != 0 {
		t.Fatalf("超额后剩余额度应为 0：%v", remaining)
	}
	if byID["t1"].Requests != 2 || byID["t1"].Tokens != 300 {
		t.Fatalf("令牌用量聚合错误：%+v", byID["t1"])
	}
	if remaining := byID["t2"].Remaining; remaining != -1 {
		t.Fatalf("不限额度应返回 -1：%v", remaining)
	}
}

func TestCallChatCompletionsRecordsUsage(t *testing.T) {
	resetAIRuntime()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":1000,"completion_tokens":500}}`))
	}))
	defer upstream.Close()
	state, err := store.Open(t.TempDir() + "/state.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Update(func(d *Data) error {
		d.LLMProviders = []LLMProvider{{Code: "p", Name: "P", BaseURL: upstream.URL, Enabled: true, APIKey: "sk-1234567890"}}
		d.LLMModels = []LLMModel{{Name: "m", Default: true, PriceInput: 2, PriceOutput: 8, Bindings: []LLMBinding{{Account: "p#0"}}}}
		d.AITokens = []AIToken{{ID: "t1", Name: "默认令牌", Key: "sk-openiter-test", Enabled: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app := &Service{Store: state, Client: upstream.Client()}
	if _, err := app.CallChatCompletionsTracked(context.Background(), "m", map[string]any{"messages": []any{}}, AIUsageMeta{Source: "api", TokenID: "t1", TokenName: "默认令牌"}); err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.AIUsage) != 1 {
		t.Fatalf("应记录一条用量明细，实际 %d", len(data.AIUsage))
	}
	entry := data.AIUsage[0]
	if entry.PromptTokens != 1000 || entry.OutputTokens != 500 || entry.TotalTokens != 1500 {
		t.Fatalf("token 用量记录错误：%+v", entry)
	}
	if entry.Cost != 0.006 {
		t.Fatalf("费用记录错误：%v", entry.Cost)
	}
	if entry.TokenID != "t1" || entry.Source != "api" || entry.Account != "p#0" {
		t.Fatalf("用量归属错误：%+v", entry)
	}
	if data.AITokens[0].LastUsedAt == "" {
		t.Fatal("调用后应回写令牌最后使用时间")
	}
}

func TestResolveAIToken(t *testing.T) {
	state, err := store.Open(t.TempDir() + "/state.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Update(func(d *Data) error {
		d.AITokens = []AIToken{
			{ID: "ok", Name: "可用", Key: "sk-openiter-ok", Enabled: true},
			{ID: "off", Name: "停用", Key: "sk-openiter-off", Enabled: false},
			{ID: "old", Name: "过期", Key: "sk-openiter-old", Enabled: true, ExpiresAt: "2020-01-01"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app := &Service{Store: state}
	if token, _, err := app.ResolveAIToken("sk-openiter-ok"); err != nil || token.ID != "ok" {
		t.Fatalf("有效令牌应通过：%+v / %v", token, err)
	}
	for _, key := range []string{"", "sk-openiter-missing", "sk-openiter-off", "sk-openiter-old"} {
		if _, _, err := app.ResolveAIToken(key); err == nil {
			t.Fatalf("非法令牌应被拒绝：%s", key)
		}
	}
}
