package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (a *Handler) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !a.HasPermission(actor(r), "agent:edit") {
		fail(w, 403, "当前身份没有 AI 配置管理权限")
		return false
	}
	return true
}

func (a *Handler) aiCatalog(w http.ResponseWriter, r *http.Request) {
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取 AI 配置失败")
		return
	}
	send(w, 200, BuildAICatalog(data))
}

func (a *Handler) aiSaveProvider(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req aiProviderRequest
	if !read(w, r, &req) {
		return
	}
	code := strings.TrimSpace(req.Code)
	baseURL := strings.TrimSpace(req.BaseURL)
	if code == "" || baseURL == "" {
		fail(w, 400, "接入标识与上游地址不能为空")
		return
	}
	if !ValidID.MatchString(code) {
		fail(w, 400, "接入标识只能包含字母、数字、下划线和短横线")
		return
	}
	provider := LLMProvider{
		Code: code, Name: strings.TrimSpace(req.Name), BaseURL: baseURL,
		Protocol: strings.TrimSpace(req.Protocol), Description: strings.TrimSpace(req.Description),
		Priority: req.Priority, Enabled: req.Enabled, APIKey: strings.TrimSpace(req.APIKey),
		Accounts: req.Accounts,
	}
	if !provider.SupportsChat() {
		fail(w, 400, "账号接入仅支持 OpenAI Chat Completions，请使用兼容端点")
		return
	}
	if provider.Name == "" {
		provider.Name = code
	}
	err := a.Update(func(data *Data) error {
		replaced := false
		for i, item := range data.LLMProviders {
			if item.Code != code {
				continue
			}
			// 密钥留空表示沿用原值，避免前端掩码值覆盖真实密钥。
			if provider.APIKey == "" {
				provider.APIKey = item.APIKey
			}
			if len(provider.Accounts) == 0 && len(item.Accounts) > 0 {
				provider.Accounts = item.Accounts
			} else {
				for j := range provider.Accounts {
					if strings.TrimSpace(provider.Accounts[j].APIKey) == "" && j < len(item.Accounts) {
						provider.Accounts[j].APIKey = item.Accounts[j].APIKey
					}
				}
			}
			data.LLMProviders[i] = provider
			replaced = true
			break
		}
		if !replaced {
			// 主 Key 通过 AccountAt(0) 直接参与路由，不再复制进账号池，避免重复。
			data.LLMProviders = append(data.LLMProviders, provider)
		}
		NormalizeAICatalog(data)
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "ai.provider.save", code, "", "", r.Context())
	a.aiCatalog(w, r)
}

func (a *Handler) aiDeleteProvider(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req aiCodeRequest
	if !read(w, r, &req) {
		return
	}
	code := strings.TrimSpace(req.Code)
	err := a.Update(func(data *Data) error {
		kept := make([]LLMProvider, 0, len(data.LLMProviders))
		for _, item := range data.LLMProviders {
			if item.Code != code {
				kept = append(kept, item)
			}
		}
		if len(kept) == len(data.LLMProviders) {
			return errors.New("账号接入不存在")
		}
		data.LLMProviders = kept
		for i := range data.LLMModels {
			bindings := make([]LLMBinding, 0, len(data.LLMModels[i].Bindings))
			for _, binding := range data.LLMModels[i].Bindings {
				owner, _, ok := SplitAccountRef(binding.Account)
				if !ok || owner != code {
					bindings = append(bindings, binding)
				}
			}
			data.LLMModels[i].Bindings = bindings
		}
		NormalizeAICatalog(data)
		return nil
	})
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	a.Audit(actor(r).Name, "ai.provider.delete", code, "", "", r.Context())
	a.aiCatalog(w, r)
}

func (a *Handler) aiSaveModel(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req aiModelRequest
	if !read(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		fail(w, 400, "模型名称不能为空")
		return
	}
	err := a.Update(func(data *Data) error {
		bindings := make([]LLMBinding, 0, len(req.Accounts))
		seen := map[string]bool{}
		for _, item := range req.Accounts {
			ref := strings.TrimSpace(item.Ref)
			if ref == "" || seen[ref] {
				continue
			}
			code, index, ok := SplitAccountRef(ref)
			if !ok {
				return errors.New("账号引用无效：" + ref)
			}
			provider, exists := ProviderByCode(*data, code)
			if !exists {
				return errors.New("账号接入不存在：" + code)
			}
			if _, ok := provider.AccountAt(index); !ok {
				return errors.New("账号不存在或未配置密钥：" + ref)
			}
			seen[ref] = true
			bindings = append(bindings, LLMBinding{Account: ref, Upstream: strings.TrimSpace(item.Upstream), Weight: item.Weight})
		}
		position := -1
		for i, model := range data.LLMModels {
			if strings.EqualFold(model.Name, name) {
				position = i
				break
			}
		}
		if position < 0 {
			data.LLMModels = append(data.LLMModels, LLMModel{Name: name, Bindings: bindings, PriceInput: req.PriceInput, PriceOutput: req.PriceOutput})
			position = len(data.LLMModels) - 1
		} else {
			data.LLMModels[position].Bindings = bindings
			data.LLMModels[position].PriceInput = req.PriceInput
			data.LLMModels[position].PriceOutput = req.PriceOutput
		}
		if req.SetDefault {
			for i := range data.LLMModels {
				data.LLMModels[i].Default = i == position
			}
		}
		NormalizeAICatalog(data)
		// 开启「自动创建路由组」时，新模型直接生成一个同名路由组，省去手工建组。
		ensureAutoRouteGroup(data, name)
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "ai.model.save", name, "", "", r.Context())
	a.aiCatalog(w, r)
}

func (a *Handler) aiDeleteModel(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req aiNameRequest
	if !read(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	err := a.Update(func(data *Data) error {
		kept := make([]LLMModel, 0, len(data.LLMModels))
		for _, model := range data.LLMModels {
			if !strings.EqualFold(model.Name, name) {
				kept = append(kept, model)
			}
		}
		if len(kept) == len(data.LLMModels) {
			return errors.New("模型不存在")
		}
		data.LLMModels = kept
		NormalizeAICatalog(data)
		return nil
	})
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	a.Audit(actor(r).Name, "ai.model.delete", name, "", "", r.Context())
	a.aiCatalog(w, r)
}

func (a *Handler) aiTestModel(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req aiNameRequest
	if !read(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取 AI 配置失败")
		return
	}
	accounts := a.UsableModels(name, data)
	if len(accounts) == 0 {
		fail(w, 400, "该模型没有可用的账号：请先绑定一个已启用且配置了密钥的账号")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	payload := map[string]any{
		"model": accounts[0].Upstream, "max_tokens": 16, "messages": []map[string]string{{"role": "user", "content": "ping"}},
	}
	started := time.Now()
	_, testErr := a.CallChatCompletions(ctx, name, payload)
	result := map[string]any{
		"success": testErr == nil, "model": name, "account": accounts[0].Label,
		"latencyMs": time.Since(started).Milliseconds(),
	}
	if testErr != nil {
		result["detail"] = testErr.Error()
	} else {
		result["detail"] = "连通正常"
	}
	a.Audit(actor(r).Name, "ai.model.test", name, "", "", r.Context())
	send(w, 200, result)
}

// aiTestProvider 对齐 k8s 的「接入检测」：逐个账号发真实 ping，便于定位坏 Key / 坏端点。
func (a *Handler) aiTestProvider(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req aiCodeRequest
	if !read(w, r, &req) {
		return
	}
	code := strings.TrimSpace(req.Code)
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取 AI 配置失败")
		return
	}
	provider, exists := ProviderByCode(data, code)
	if !exists {
		fail(w, 404, "账号接入不存在")
		return
	}
	if !provider.SupportsChat() {
		fail(w, 400, "请将该接入改为 OpenAI Chat Completions 兼容端点后再测试")
		return
	}
	upstream := ""
	for _, model := range data.LLMModels {
		for _, binding := range model.Bindings {
			owner, _, ok := SplitAccountRef(binding.Account)
			if ok && owner == code {
				upstream = binding.UpstreamModel(model.Name)
				break
			}
		}
		if upstream != "" {
			break
		}
	}
	if upstream == "" {
		upstream = "ping"
	}
	accounts := make([]UsableModel, 0, len(provider.Accounts)+1)
	if key := strings.TrimSpace(provider.APIKey); key != "" {
		accounts = append(accounts, UsableModel{Ref: AccountRef(code, 0), Label: "主 Key", BaseURL: provider.BaseURL, APIKey: key})
	}
	for i, account := range provider.Accounts {
		key := strings.TrimSpace(account.APIKey)
		if key == "" {
			continue
		}
		label := strings.TrimSpace(account.Label)
		if label == "" {
			label = "账号 " + ItoaLocal(i+1)
		}
		accounts = append(accounts, UsableModel{Ref: AccountRef(code, i+1), Label: label, BaseURL: provider.BaseURL, APIKey: key})
	}
	if len(accounts) == 0 {
		fail(w, 400, "该接入尚未配置任何密钥")
		return
	}
	results := make([]aiProviderTestResult, 0, len(accounts))
	for _, account := range accounts {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		payload := map[string]any{"model": upstream, "max_tokens": 16, "messages": []map[string]string{{"role": "user", "content": "ping"}}}
		started := time.Now()
		_, callErr := a.AICallAccount(ctx, account, payload, 0)
		cancel()
		result := aiProviderTestResult{Ref: account.Ref, Label: account.Label, Success: callErr == nil, LatencyMs: time.Since(started).Milliseconds(), Detail: "连通正常"}
		if callErr != nil {
			result.Detail = callErr.Error()
		}
		results = append(results, result)
	}
	a.Audit(actor(r).Name, "ai.provider.test", code, "", "", r.Context())
	send(w, 200, results)
}

func (a *Handler) aiSaveAssistant(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req AssistantConfig
	if !read(w, r, &req) {
		return
	}
	err := a.Update(func(data *Data) error {
		data.Assistant = req
		data.Assistant.Normalize()
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "ai.assistant.save", "", "", "", r.Context())
	a.aiCatalog(w, r)
}

// ---------- 账号体系：调用令牌 ----------

// aiTokens 返回令牌列表（含累计用量与剩余额度），密钥只回显掩码。
func (a *Handler) aiTokens(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取 AI 配置失败")
		return
	}
	send(w, 200, BuildAITokenDTOs(data))
}

// aiSaveToken 新建或更新令牌：新建时返回一次明文密钥，之后只保留掩码。
func (a *Handler) aiSaveToken(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req aiTokenRequest
	if !read(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		fail(w, 400, "令牌名称不能为空")
		return
	}
	if req.Quota < 0 {
		fail(w, 400, "额度不能为负数（0 表示不限）")
		return
	}
	expiresAt := strings.TrimSpace(req.ExpiresAt)
	if expiresAt != "" {
		if _, err := time.Parse("2006-01-02", expiresAt); err != nil {
			if _, err = time.Parse(time.RFC3339, expiresAt); err != nil {
				fail(w, 400, "过期时间格式应为 YYYY-MM-DD")
				return
			}
		}
	}
	models := make([]string, 0, len(req.Models))
	seen := map[string]bool{}
	for _, item := range req.Models {
		item = strings.TrimSpace(item)
		if item == "" || seen[strings.ToLower(item)] {
			continue
		}
		seen[strings.ToLower(item)] = true
		models = append(models, item)
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	tokenID := strings.TrimSpace(req.ID)
	plain := ""
	err := a.Update(func(data *Data) error {
		if tokenID != "" {
			for i := range data.AITokens {
				if data.AITokens[i].ID != tokenID {
					continue
				}
				data.AITokens[i].Name = name
				data.AITokens[i].Models = models
				data.AITokens[i].Quota = req.Quota
				data.AITokens[i].ExpiresAt = expiresAt
				data.AITokens[i].Enabled = enabled
				return nil
			}
			return errors.New("令牌不存在")
		}
		plain = NewAITokenKey()
		data.AITokens = append(data.AITokens, AIToken{
			ID: id(), Name: name, Key: plain, KeyHint: AIMaskKey(plain), Models: models,
			Quota: req.Quota, ExpiresAt: expiresAt, Enabled: enabled,
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
		})
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取 AI 配置失败")
		return
	}
	a.Audit(actor(r).Name, "ai.token.save", name, "", "", r.Context())
	send(w, 200, map[string]any{"tokens": BuildAITokenDTOs(data), "key": plain})
}

// aiDeleteToken 删除令牌：历史用量明细保留，便于追溯已发生的成本。
func (a *Handler) aiDeleteToken(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req aiTokenIDRequest
	if !read(w, r, &req) {
		return
	}
	tokenID := strings.TrimSpace(req.ID)
	err := a.Update(func(data *Data) error {
		kept := make([]AIToken, 0, len(data.AITokens))
		for _, item := range data.AITokens {
			if item.ID != tokenID {
				kept = append(kept, item)
			}
		}
		if len(kept) == len(data.AITokens) {
			return errors.New("令牌不存在")
		}
		data.AITokens = kept
		return nil
	})
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取 AI 配置失败")
		return
	}
	a.Audit(actor(r).Name, "ai.token.delete", tokenID, "", "", r.Context())
	send(w, 200, BuildAITokenDTOs(data))
}

// ensureAutoRouteGroup 按全局设置自动为新模型建路由组（幂等，同名不重复建）。
func ensureAutoRouteGroup(data *Data, modelName string) {
	settings := data.RouteSettings
	settings.Normalize()
	if !settings.AutoCreate {
		return
	}
	name := strings.TrimSpace(modelName)
	if settings.NameInAgent == "custom" && strings.TrimSpace(settings.CustomName) != "" {
		name = strings.TrimSpace(settings.CustomName) + " · " + name
	}
	for _, group := range data.AIRouteGroups {
		if strings.EqualFold(strings.TrimSpace(group.Name), name) {
			return
		}
	}
	data.AIRouteGroups = append(data.AIRouteGroups, AIRouteGroup{
		ID: id(), Name: name, Template: "auto", Strategy: RouteStrategyFailover,
		Models: []string{modelName}, Enabled: true, CreatedAt: time.Now().UTC().Format(time.RFC3339),
	})
}

// ---------- 路由组 ----------

// aiSaveRouteGroup 新建或更新路由组：名称即对外 model，可直接被令牌/外部系统调用。
func (a *Handler) aiSaveRouteGroup(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req aiRouteGroupRequest
	if !read(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		fail(w, 400, "路由组名称不能为空")
		return
	}
	strategy := strings.TrimSpace(req.Strategy)
	if !ValidRouteStrategy(strategy) {
		strategy = RouteStrategyFailover
	}
	models := make([]string, 0, len(req.Models))
	seen := map[string]bool{}
	for _, item := range req.Models {
		item = strings.TrimSpace(item)
		if item == "" || seen[strings.ToLower(item)] {
			continue
		}
		seen[strings.ToLower(item)] = true
		models = append(models, item)
	}
	if len(models) == 0 {
		fail(w, 400, "请至少选择一个成员模型")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	groupID := strings.TrimSpace(req.ID)
	err := a.Update(func(data *Data) error {
		for _, other := range data.AIRouteGroups {
			if other.ID != groupID && strings.EqualFold(strings.TrimSpace(other.Name), name) {
				return fmt.Errorf("路由组名称「%s」已存在", name)
			}
		}
		if groupID != "" {
			for i := range data.AIRouteGroups {
				if data.AIRouteGroups[i].ID != groupID {
					continue
				}
				data.AIRouteGroups[i].Name = name
				data.AIRouteGroups[i].Template = strings.TrimSpace(req.Template)
				data.AIRouteGroups[i].Strategy = strategy
				data.AIRouteGroups[i].Models = models
				data.AIRouteGroups[i].Enabled = enabled
				return nil
			}
			return errors.New("路由组不存在")
		}
		data.AIRouteGroups = append(data.AIRouteGroups, AIRouteGroup{
			ID: id(), Name: name, Template: strings.TrimSpace(req.Template), Strategy: strategy,
			Models: models, Enabled: enabled, CreatedAt: time.Now().UTC().Format(time.RFC3339),
		})
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "ai.route-group.save", name, "", "", r.Context())
	a.aiCatalog(w, r)
}

// aiDeleteRouteGroup 删除路由组：名称不再可当作 model 使用。
func (a *Handler) aiDeleteRouteGroup(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req aiTokenIDRequest
	if !read(w, r, &req) {
		return
	}
	groupID := strings.TrimSpace(req.ID)
	err := a.Update(func(data *Data) error {
		kept := make([]AIRouteGroup, 0, len(data.AIRouteGroups))
		for _, item := range data.AIRouteGroups {
			if item.ID != groupID {
				kept = append(kept, item)
			}
		}
		if len(kept) == len(data.AIRouteGroups) {
			return errors.New("路由组不存在")
		}
		data.AIRouteGroups = kept
		return nil
	})
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	a.Audit(actor(r).Name, "ai.route-group.delete", groupID, "", "", r.Context())
	a.aiCatalog(w, r)
}

// aiSaveRouteSettings 保存全局路由偏好（自动成组、限流/静默/全忙处理）。
func (a *Handler) aiSaveRouteSettings(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	var req AIRouteSettings
	if !read(w, r, &req) {
		return
	}
	err := a.Update(func(data *Data) error {
		req.Normalize()
		data.RouteSettings = req
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "ai.route-settings.save", "", "", "", r.Context())
	a.aiCatalog(w, r)
}

// aiUsage 返回用量统计：总量、趋势、按模型/令牌/账号分布与最近明细。
func (a *Handler) aiUsage(w http.ResponseWriter, r *http.Request) {
	if !a.requireAdmin(w, r) {
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取 AI 配置失败")
		return
	}
	now := time.Now()
	_, since := AIUsageSince(r.URL.Query().Get("range"), now)
	send(w, 200, BuildAIUsageSummary(data.AIUsage, r.URL.Query().Get("range"), since, now))
}
