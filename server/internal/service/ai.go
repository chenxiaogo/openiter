package service

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// AI 管理：把 k8s 平台「大模型服务」的账号池 + 模型绑定口径移植到 OpenIter。
// 数据放在同一份 JSON Store 里，运行时读取同一份配置，无需额外服务。

const aiCooldown = 45 * time.Second

var (
	aiRuntimeMu sync.Mutex
	aiRuntime   = map[string]*aiAccountRuntime{}
)

// aiAccountRuntime 记录账号调用次数与故障冷却，实现按权重的最少使用选号 + 失败切换。
type aiAccountRuntime struct {
	uses      atomic.Uint64
	coolUntil atomic.Int64
}

func aiRuntimeFor(ref string) *aiAccountRuntime {
	aiRuntimeMu.Lock()
	defer aiRuntimeMu.Unlock()
	state := aiRuntime[ref]
	if state == nil {
		state = &aiAccountRuntime{}
		aiRuntime[ref] = state
	}
	return state
}

func aiCooling(ref string) bool {
	return aiRuntimeFor(ref).coolUntil.Load() > time.Now().UnixNano()
}

func aiMarkCooled(ref string) {
	aiRuntimeFor(ref).coolUntil.Store(time.Now().Add(aiCooldown).UnixNano())
}

func aiMarkUsed(ref string) { aiRuntimeFor(ref).uses.Add(1) }

// UsableModel 是某个对外模型下可真正调用的账号。
type UsableModel struct {
	Ref      string
	Public   string
	Upstream string
	BaseURL  string
	APIKey   string
	Label    string
	Weight   int
	Cooling  bool
}

// usableModels 返回指定模型下可调用的账号：冷却中的账号降级到末位；
// 其余按「已用次数 / 权重」升序排列，实现 k8s 同款加权最少使用选号。
func (a *Service) UsableModels(name string, data Data) []UsableModel {
	models := data.LLMModels
	if strings.TrimSpace(name) == "" {
		for _, model := range models {
			if model.Default {
				name = model.Name
				break
			}
		}
	}
	healthy := make([]UsableModel, 0)
	cooling := make([]UsableModel, 0)
	for _, model := range models {
		if strings.TrimSpace(name) != "" && !strings.EqualFold(model.Name, name) {
			continue
		}
		for _, binding := range model.Bindings {
			if !binding.IsEnabled() {
				continue
			}
			code, index, ok := SplitAccountRef(binding.Account)
			if !ok {
				continue
			}
			provider, exists := ProviderByCode(data, code)
			if !exists || !provider.Routable() {
				continue
			}
			account, exists := provider.AccountAt(index)
			if !exists || !account.IsEnabled() {
				continue
			}
			item := UsableModel{
				Ref: AccountRef(code, index), Public: model.Name, Upstream: binding.UpstreamModel(model.Name),
				BaseURL: provider.BaseURL, APIKey: strings.TrimSpace(account.APIKey), Label: account.Label,
				Weight: binding.WeightValue(),
			}
			item.Cooling = aiCooling(item.Ref)
			if item.Cooling {
				cooling = append(cooling, item)
			} else {
				healthy = append(healthy, item)
			}
		}
	}
	out := append(healthy, cooling...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Cooling != out[j].Cooling {
			return !out[i].Cooling
		}
		left := float64(aiRuntimeFor(out[i].Ref).uses.Load()) / float64(out[i].Weight)
		right := float64(aiRuntimeFor(out[j].Ref).uses.Load()) / float64(out[j].Weight)
		if left != right {
			return left < right
		}
		return out[i].Ref < out[j].Ref
	})
	if len(out) == 0 && os.Getenv("OPENITER_MODEL_URL") != "" {
		modelName := strings.TrimSpace(name)
		if modelName == "" {
			modelName = os.Getenv("OPENITER_MODEL")
		}
		out = append(out, UsableModel{Ref: "env", Public: modelName, Upstream: modelName, BaseURL: os.Getenv("OPENITER_MODEL_URL"), APIKey: os.Getenv("OPENITER_MODEL_KEY"), Label: "环境变量", Weight: 1})
	}
	return out
}

// ChatModelTarget resolves the name passed to the shared completion router.
func (a *Service) ChatModelTarget(name string, data Data) (string, bool) {
	if group, ok := RouteGroupByName(data, name); ok {
		for _, member := range RouteModelOrder(group, data, 0, nil) {
			for _, account := range a.UsableModels(member, data) {
				if account.Ref != "env" {
					return group.Name, true
				}
			}
		}
		return "", false
	}
	for _, group := range data.AIRouteGroups {
		if strings.EqualFold(group.Name, strings.TrimSpace(name)) {
			return "", false
		}
	}
	if accounts := a.UsableModels(name, data); len(accounts) > 0 {
		return accounts[0].Public, true
	}
	return "", false
}

// ErrAICancelled 表示模型调用被取消：用户停止任务或连接断开。
// 单独定义是为了让上层（流水线 / 对话）能把它翻译成「已中止」，
// 而不是把 context canceled 原样抛给用户。
var ErrAICancelled = errors.New("已中止：任务被手动停止或连接已断开")

// aiCallResult 是一次账号调用的结果：Content 用于解析用量，Text 是模型回复正文。
type aiCallResult struct {
	Content []byte
	Text    string
	Started bool
}

// aiCaller 调用单个账号；silent 是「迟迟不出字」的等待上限（0 表示一直等）。
type aiCaller func(ctx context.Context, account UsableModel, payload map[string]any, silent time.Duration) (aiCallResult, error)

// silentTimeoutError 把静默超时翻译成可读文案。
func silentTimeoutError(silent time.Duration) error {
	return fmt.Errorf("模型 %s 没有响应，已切换账号", humanDuration(silent))
}

// humanDuration 把超时配置转成「30 秒 / 2 分钟」这类文案。
func humanDuration(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return strconv.Itoa(int(d/time.Minute)) + " 分钟"
	}
	return strconv.Itoa(int(d.Seconds())) + " 秒"
}

// aiAccountError 把底层调用错误翻译成用户能看懂的文案：
// 取消（用户停止 / 连接断开）与静默超时都不该原样抛出 context canceled。
func aiAccountError(label string, err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return ErrAICancelled
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("账号 %s 响应超时，已切换下一个账号", label)
	}
	return fmt.Errorf("账号 %s %w", label, err)
}

// idleTimeoutReader 在每次读到数据后重置静默计时器：
// 只有「连续 silent 没有任何数据」才判定卡死，正常的长文本生成不会被误杀。
type idleTimeoutReader struct {
	reader io.Reader
	timer  *time.Timer
	silent time.Duration
}

func (r *idleTimeoutReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 && r.timer != nil {
		r.timer.Reset(r.silent)
	}
	return n, err
}

// AICallAccount 以非流式方式调用账号：等到完整响应再返回。
// silent 是「迟迟不出字」的等待上限，覆盖等响应头与读响应体两段。
func (a *Service) AICallAccount(ctx context.Context, account UsableModel, payload map[string]any, silent time.Duration) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(account.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("模型地址无效")
	}
	request.Header.Set("Content-Type", "application/json")
	if account.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+account.APIKey)
	}
	callCtx, cancel := ctx, context.CancelFunc(func() {})
	var timer *time.Timer
	if silent > 0 {
		callCtx, cancel = context.WithCancel(ctx)
		timer = time.AfterFunc(silent, cancel)
	}
	defer func() {
		if timer != nil {
			timer.Stop()
		}
		cancel()
	}()
	response, err := a.Client.Do(request.WithContext(callCtx))
	if err != nil {
		if callCtx.Err() != nil && ctx.Err() == nil {
			return nil, silentTimeoutError(silent)
		}
		return nil, fmt.Errorf("连接失败：%w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		content, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return nil, fmt.Errorf("HTTP %d：%s", response.StatusCode, strings.TrimSpace(string(content)))
	}
	var reader io.Reader = response.Body
	if timer != nil {
		reader = &idleTimeoutReader{reader: reader, timer: timer, silent: silent}
	}
	content, readErr := io.ReadAll(io.LimitReader(reader, 2<<20))
	if readErr != nil {
		if callCtx.Err() != nil && ctx.Err() == nil {
			return nil, silentTimeoutError(silent)
		}
		return nil, readErr
	}
	if _, err := aiCompletionText(content); err != nil {
		return nil, err
	}
	return content, nil
}

// AICallAccountStream 以流式方式调用账号：边收边回调增量文本，返回完整正文与用量。
// 静默超时按「两次数据之间」计算：模型连续 silent 没有任何输出才判定卡死，
// 因此正常的长文档生成不会被误杀（这正是非流式调用做不到的）。
func (a *Service) AICallAccountStream(ctx context.Context, account UsableModel, payload map[string]any, onDelta func(string), silent time.Duration) (aiCallResult, error) {
	return a.aiCallAccountStream(ctx, account, payload, onDelta, nil, silent)
}

func (a *Service) aiCallAccountStream(ctx context.Context, account UsableModel, payload map[string]any, onDelta func(string), onChunk func(string) error, silent time.Duration) (aiCallResult, error) {
	streamPayload := make(map[string]any, len(payload)+2)
	for key, value := range payload {
		streamPayload[key] = value
	}
	streamPayload["stream"] = true
	// 让上游在最后一个 chunk 里带上 usage，用量统计才准确；不支持的网关会忽略。
	if _, supplied := streamPayload["stream_options"]; !supplied {
		streamPayload["stream_options"] = map[string]any{"include_usage": true}
	}
	body, err := json.Marshal(streamPayload)
	if err != nil {
		return aiCallResult{}, err
	}
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var idle *time.Timer
	if silent > 0 {
		idle = time.AfterFunc(silent, cancel)
		defer idle.Stop()
	}
	request, err := http.NewRequestWithContext(callCtx, http.MethodPost, strings.TrimRight(account.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return aiCallResult{}, errors.New("模型地址无效")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream")
	if account.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+account.APIKey)
	}
	response, err := a.Client.Do(request)
	if err != nil {
		if callCtx.Err() != nil && ctx.Err() == nil {
			return aiCallResult{}, silentTimeoutError(silent)
		}
		return aiCallResult{}, fmt.Errorf("连接失败：%w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		content, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return aiCallResult{}, fmt.Errorf("HTTP %d：%s", response.StatusCode, strings.TrimSpace(string(content)))
	}
	// 部分网关忽略 stream=true 直接返回完整 JSON：按非流式解析，避免把 JSON 当 SSE 读空。
	if !strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "event-stream") {
		if onChunk != nil {
			return aiCallResult{}, errors.New("上游未返回流式响应")
		}
		content, readErr := io.ReadAll(io.LimitReader(response.Body, 2<<20))
		if readErr != nil {
			return aiCallResult{}, readErr
		}
		text, parseErr := aiCompletionText(content)
		if parseErr != nil {
			return aiCallResult{}, parseErr
		}
		if onDelta != nil && text != "" {
			onDelta(text)
		}
		return aiCallResult{Content: content, Text: text}, nil
	}
	var text strings.Builder
	var result aiCallResult
	reader := &idleTimeoutReader{reader: response.Body, timer: idle, silent: silent}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), 2<<20)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			if onChunk != nil && !result.Started {
				return result, errors.New("上游未返回流式内容")
			}
			result.Text = text.String()
			return result, nil
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage json.RawMessage `json:"usage"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return result, errors.New("模型流式响应格式无效")
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			return result, errors.New("模型在生成流式响应时返回错误")
		}
		if len(chunk.Usage) > 0 && string(chunk.Usage) != "null" {
			result.Content = []byte(`{"usage":` + string(chunk.Usage) + `}`)
		}
		if onChunk != nil {
			result.Started = true
			if err := onChunk(data); err != nil {
				return result, err
			}
			continue
		}
		for _, choice := range chunk.Choices {
			if choice.Delta.Content == "" {
				continue
			}
			text.WriteString(choice.Delta.Content)
			if onDelta != nil {
				onDelta(choice.Delta.Content)
			}
		}
	}
	if callCtx.Err() != nil && ctx.Err() == nil {
		return result, silentTimeoutError(silent)
	}
	if err := scanner.Err(); err != nil {
		return result, err
	}
	if onChunk != nil {
		return result, errors.New("上游流式响应提前结束")
	}
	result.Text = text.String()
	return result, nil
}

// aiCompletionText 从非流式响应里取出正文。
func aiCompletionText(content []byte) (string, error) {
	var response struct {
		Choices []struct {
			Message *struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(content, &response); err != nil {
		return "", errors.New("模型响应格式无效")
	}
	if len(response.Choices) == 0 || response.Choices[0].Message == nil {
		return "", errors.New("模型未返回有效的补全消息")
	}
	return strings.TrimSpace(response.Choices[0].Message.Content), nil
}

// AIUsageMeta 标识一次调用的来源，用于把用量归属到令牌与渠道。
type AIUsageMeta struct {
	Source    string
	TokenID   string
	TokenName string
}

// aiUsageLimit 是内存 JSON Store 里保留的用量明细条数上限，避免文件无限增长。
const aiUsageLimit = 2000

// callChatCompletions 按账号池逐个尝试 OpenAI 兼容端点：失败账号进入冷却，
// 后续请求自动改用其它账号，并在冷却结束后恢复参与选号。
func (a *Service) CallChatCompletions(ctx context.Context, name string, payload map[string]any) ([]byte, error) {
	return a.CallChatCompletionsTracked(ctx, name, payload, AIUsageMeta{Source: "chat"})
}

// CallChatCompletionsTracked 在调用成功后记录一条用量明细（令牌 → 模型 → 账号）。
// 模型名可以是对外模型，也可以是「路由组」名称：路由组会按策略展开成一条候选链，
// 依次尝试模型 → 账号，并遵守路由设置里的排除供应商、迟迟不出字、成员全都忙。
func (a *Service) CallChatCompletionsTracked(ctx context.Context, name string, payload map[string]any, meta AIUsageMeta) ([]byte, error) {
	result, err := a.callChatCompletions(ctx, name, payload, meta, func(ctx context.Context, account UsableModel, payload map[string]any, silent time.Duration) (aiCallResult, error) {
		content, callErr := a.AICallAccount(ctx, account, payload, silent)
		if callErr != nil {
			return aiCallResult{}, callErr
		}
		return aiCallResult{Content: content}, nil
	})
	return result.Content, err
}

// CallChatCompletionsStream 以流式方式调用模型：边生成边回调增量文本，返回完整正文。
// 流水线阶段用它把「正在写文档」实时推给前端，避免长文档阶段界面一动不动。
func (a *Service) CallChatCompletionsStream(ctx context.Context, name string, payload map[string]any, meta AIUsageMeta, onDelta func(string)) (string, error) {
	result, err := a.callChatCompletions(ctx, name, payload, meta, func(ctx context.Context, account UsableModel, payload map[string]any, silent time.Duration) (aiCallResult, error) {
		return a.AICallAccountStream(ctx, account, payload, onDelta, silent)
	})
	return result.Text, err
}

func (a *Service) ForwardChatCompletionChunks(ctx context.Context, name string, payload map[string]any, meta AIUsageMeta, onChunk func(string) error) error {
	_, err := a.callChatCompletions(ctx, name, payload, meta, func(ctx context.Context, account UsableModel, payload map[string]any, silent time.Duration) (aiCallResult, error) {
		return a.aiCallAccountStream(ctx, account, payload, nil, onChunk, silent)
	})
	return err
}

// callChatCompletions 是流式 / 非流式共用的选号与重试骨架。
func (a *Service) callChatCompletions(ctx context.Context, name string, payload map[string]any, meta AIUsageMeta, call aiCaller) (aiCallResult, error) {
	data, err := a.Data()
	if err != nil {
		return aiCallResult{}, err
	}
	group, isGroup := RouteGroupByName(data, name)
	settings := data.RouteSettings
	settings.Normalize()
	models := []string{name}
	if isGroup {
		models = RouteModelOrder(group, data, PromptChars(payload), ModelLatency(data.AIUsage))
		if len(models) == 0 {
			return aiCallResult{}, fmt.Errorf("路由组「%s」没有可用成员模型，请先在「模型绑定」添加模型", group.Name)
		}
	}
	excluded := map[string]bool{}
	for _, code := range settings.ExcludeProviders {
		excluded[strings.ToLower(strings.TrimSpace(code))] = true
	}
	started := time.Now()
	busyDeadline := time.Now().Add(settings.BusyWindow())
	for {
		result, account, callErr := a.tryRouteModels(ctx, data, models, payload, excluded, settings, isGroup, call)
		if callErr == nil {
			a.recordAIUsage(data, meta, account, result.Content, time.Since(started), "success", "")
			return result, nil
		}
		if result.Started {
			a.recordAIUsage(data, meta, account, result.Content, time.Since(started), "failed", callErr.Error())
			return result, callErr
		}
		// 成员全都忙：在窗口内按秒级间隔重试，避免高峰期直接失败。
		if settings.BusyWindow() <= 0 || time.Now().After(busyDeadline) || ctx.Err() != nil {
			a.recordAIUsage(data, meta, UsableModel{Public: name}, nil, time.Since(started), "failed", callErr.Error())
			return aiCallResult{}, callErr
		}
		select {
		case <-ctx.Done():
			a.recordAIUsage(data, meta, UsableModel{Public: name}, nil, time.Since(started), "failed", callErr.Error())
			return aiCallResult{}, callErr
		case <-time.After(time.Second):
		}
		if fresh, readErr := a.Data(); readErr == nil {
			data = fresh
		}
	}
}

// tryRouteModels 依次尝试候选模型与其账号，返回第一个成功的响应。
func (a *Service) tryRouteModels(ctx context.Context, data Data, models []string, payload map[string]any, excluded map[string]bool, settings AIRouteSettings, isGroup bool, call aiCaller) (aiCallResult, UsableModel, error) {
	var lastErr error
	silent := settings.SilentTimeout()
	for _, model := range models {
		accounts := a.UsableModels(model, data)
		if len(accounts) == 0 {
			lastErr = fmt.Errorf("模型 %s 没有可用账号", model)
			continue
		}
		if settings.OnRateLimit == "keep" {
			// 保持原位：冷却账号不后移，仍按声明顺序尝试。
			sort.SliceStable(accounts, func(i, j int) bool { return accountIndex(accounts[i].Ref) < accountIndex(accounts[j].Ref) })
		}
		for _, account := range accounts {
			if err := ctx.Err(); err != nil {
				return aiCallResult{}, UsableModel{}, ErrAICancelled
			}
			if isGroup && account.Ref == "env" {
				lastErr = fmt.Errorf("路由成员 %s 没有绑定可用账号", model)
				continue
			}
			if code, _, ok := SplitAccountRef(account.Ref); ok && excluded[strings.ToLower(code)] {
				continue
			}
			payload["model"] = account.Upstream
			result, callErr := call(ctx, account, payload, silent)
			if callErr != nil {
				if ctx.Err() == nil {
					aiMarkCooled(account.Ref)
				}
				lastErr = aiAccountError(account.Label, callErr)
				if result.Started {
					return result, account, lastErr
				}
				continue
			}
			aiMarkUsed(account.Ref)
			return result, account, nil
		}
	}
	if lastErr == nil {
		lastErr = errors.New("模型调用失败")
	}
	return aiCallResult{}, UsableModel{}, lastErr
}

// accountIndex 取出账号引用里的序号，用于「被限流时保持原位」。
func accountIndex(ref string) int {
	_, index, ok := SplitAccountRef(ref)
	if !ok {
		return 1 << 30
	}
	return index
}

// recordAIUsage 落一条用量明细：按模型单价折算费用，并回写令牌的最后使用时间。
func (a *Service) recordAIUsage(data Data, meta AIUsageMeta, account UsableModel, content []byte, latency time.Duration, status, detail string) {
	promptTokens, outputTokens := AIParseUsage(content)
	model := strings.TrimSpace(account.Public)
	if model == "" {
		model = strings.TrimSpace(account.Upstream)
	}
	cost := 0.0
	if definition, ok := AIModelByName(data, model); ok {
		cost = definition.Cost(promptTokens, outputTokens)
	}
	now := time.Now().UTC()
	entry := AIUsageLog{
		ID: id(), At: now.Format(time.RFC3339), Source: meta.Source,
		TokenID: meta.TokenID, TokenName: meta.TokenName, Model: model,
		Account: account.Ref, AccountLabel: account.Label,
		PromptTokens: promptTokens, OutputTokens: outputTokens, TotalTokens: promptTokens + outputTokens,
		Cost: cost, LatencyMs: latency.Milliseconds(), Status: status, Detail: detail,
	}
	_ = a.Update(func(current *Data) error {
		current.AIUsage = append(current.AIUsage, entry)
		if len(current.AIUsage) > aiUsageLimit {
			current.AIUsage = current.AIUsage[len(current.AIUsage)-aiUsageLimit:]
		}
		if meta.TokenID != "" {
			for i := range current.AITokens {
				if current.AITokens[i].ID == meta.TokenID {
					current.AITokens[i].LastUsedAt = entry.At
				}
			}
		}
		return nil
	})
}

// ResolveAIToken 校验对外调用令牌：存在、启用、未过期，并返回当前数据快照。
func (a *Service) ResolveAIToken(key string) (AIToken, Data, error) {
	key = strings.TrimSpace(key)
	data, err := a.Data()
	if err != nil {
		return AIToken{}, Data{}, err
	}
	if key == "" {
		return AIToken{}, data, errors.New("缺少调用令牌：请在 Authorization 头携带 Bearer <令牌>")
	}
	for _, token := range data.AITokens {
		if subtle.ConstantTimeCompare([]byte(token.Key), []byte(key)) != 1 {
			continue
		}
		if !token.Enabled {
			return AIToken{}, data, errors.New("该令牌已停用")
		}
		if token.Expired(time.Now()) {
			return AIToken{}, data, errors.New("该令牌已过期")
		}
		return token, data, nil
	}
	return AIToken{}, data, errors.New("调用令牌无效")
}

// AITokenQuota 返回令牌已用额度与剩余额度（quota<=0 表示不限，remaining=-1）。
func (a *Service) AITokenQuota(data Data, tokenID string) (used, remaining float64) {
	for _, log := range data.AIUsage {
		if log.TokenID == tokenID {
			used += log.Cost
		}
	}
	for _, token := range data.AITokens {
		if token.ID != tokenID || token.Quota <= 0 {
			continue
		}
		remaining = token.Quota - used
		if remaining < 0 {
			remaining = 0
		}
		return used, remaining
	}
	return used, -1
}

// assistantPrompt 生成助手系统提示词：可覆盖内置默认，并追加技能与平台补充要求。
func (a *Service) AssistantPrompt(defaultPrompt string, data Data) string {
	prompt := strings.TrimSpace(data.Assistant.SystemPrompt)
	if prompt == "" {
		prompt = defaultPrompt
	}
	if skills := data.Assistant.SkillsText(); skills != "" {
		prompt += "\n\n" + skills
	}
	if extra := strings.TrimSpace(data.Assistant.PromptExtra); extra != "" {
		prompt += "\n\n平台要求：" + extra
	}
	return prompt
}
