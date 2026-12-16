package model

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"openiter/pkg/util"
)

var id = util.ID

func AIMaskKey(key string) string {
	value := strings.TrimSpace(key)
	if value == "" {
		return "—"
	}
	if len(value) <= 8 {
		return value[:2] + "••••"
	}
	return value[:4] + "••••" + value[len(value)-4:]
}

func (p LLMProvider) AccountAt(index int) (LLMAccount, bool) {
	if index == 0 {
		key := strings.TrimSpace(p.APIKey)
		if key == "" {
			return LLMAccount{}, false
		}
		return LLMAccount{Label: "主 Key", APIKey: key}, true
	}
	position := index - 1
	if position < 0 || position >= len(p.Accounts) {
		return LLMAccount{}, false
	}
	account := p.Accounts[position]
	if strings.TrimSpace(account.APIKey) == "" {
		return LLMAccount{}, false
	}
	return account, true
}

func (p LLMProvider) SupportsChat() bool {
	return p.Protocol == "" || p.Protocol == "openai-chat"
}

func (p LLMProvider) Routable() bool {
	return p.Enabled && p.SupportsChat() && strings.TrimSpace(p.BaseURL) != "" && (strings.TrimSpace(p.APIKey) != "" || len(p.Accounts) > 0)
}

func AIDedup(list []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return list
	}
	for _, item := range list {
		if strings.EqualFold(item, value) {
			return list
		}
	}
	return append(list, value)
}

// NormalizeAICatalog 规整数据：去空模型、去重绑定、保证唯一默认模型排首位。
func NormalizeAICatalog(data *Data) {
	for i := range data.LLMProviders {
		provider := &data.LLMProviders[i]
		provider.Code = strings.TrimSpace(provider.Code)
		provider.Name = strings.TrimSpace(provider.Name)
		provider.BaseURL = strings.TrimSpace(provider.BaseURL)
		if provider.Name == "" {
			provider.Name = provider.Code
		}
		if provider.Protocol == "" {
			provider.Protocol = "openai-chat"
		}
		accounts := make([]LLMAccount, 0, len(provider.Accounts))
		for _, account := range provider.Accounts {
			if strings.TrimSpace(account.APIKey) == "" {
				continue
			}
			if strings.TrimSpace(account.Label) == "" {
				account.Label = "账号 " + ItoaLocal(len(accounts)+1)
			}
			accounts = append(accounts, account)
		}
		provider.Accounts = accounts
	}
	sort.SliceStable(data.LLMProviders, func(i, j int) bool {
		if data.LLMProviders[i].Priority != data.LLMProviders[j].Priority {
			return data.LLMProviders[i].Priority < data.LLMProviders[j].Priority
		}
		return data.LLMProviders[i].Code < data.LLMProviders[j].Code
	})
	defaultIndex := -1
	models := make([]LLMModel, 0, len(data.LLMModels))
	for _, model := range data.LLMModels {
		model.Name = strings.TrimSpace(model.Name)
		if model.Name == "" {
			continue
		}
		bindings := make([]LLMBinding, 0, len(model.Bindings))
		seen := map[string]bool{}
		for _, binding := range model.Bindings {
			ref := strings.TrimSpace(binding.Account)
			if ref == "" || seen[ref] {
				continue
			}
			seen[ref] = true
			binding.Account = ref
			bindings = append(bindings, binding)
		}
		model.Bindings = bindings
		if model.Default && defaultIndex < 0 {
			defaultIndex = len(models)
		}
		models = append(models, model)
	}
	if defaultIndex < 0 && len(models) > 0 {
		defaultIndex = 0
		models[0].Default = true
	}
	if defaultIndex > 0 {
		models[0], models[defaultIndex] = models[defaultIndex], models[0]
		for i := range models {
			models[i].Default = i == 0
		}
	}
	data.LLMModels = models
	data.Assistant.Normalize()
}

func ProviderByCode(data Data, code string) (LLMProvider, bool) {
	for _, provider := range data.LLMProviders {
		if provider.Code == code {
			return provider, true
		}
	}
	return LLMProvider{}, false
}

// AIModelNames 返回模型下拉选项（默认模型排首位）。
func AIModelNames(data Data) []string {
	names := make([]string, 0, len(data.LLMModels))
	for _, model := range data.LLMModels {
		if model.Default {
			names = append([]string{model.Name}, names...)
		} else {
			names = append(names, model.Name)
		}
	}
	return names
}

// LLMAccount 是账号接入池里的一个凭据。Enabled 用指针区分「未配置」与「显式停用」，
// 历史数据没有该字段时按启用处理。
type LLMAccount struct {
	Label   string `json:"label"`
	APIKey  string `json:"apiKey"`
	Enabled *bool  `json:"enabled,omitempty"`
}

func (a LLMAccount) IsEnabled() bool { return a.Enabled == nil || *a.Enabled }

// LLMProvider 是一个账号接入：上游地址 + 协议 + 一组账号 + 优先级。
type LLMProvider struct {
	Code        string       `json:"code"`
	Name        string       `json:"name"`
	BaseURL     string       `json:"baseUrl"`
	Protocol    string       `json:"protocol,omitempty"`
	Priority    int          `json:"priority,omitempty"`
	Enabled     bool         `json:"enabled"`
	Description string       `json:"description,omitempty"`
	APIKey      string       `json:"apiKey,omitempty"`
	Accounts    []LLMAccount `json:"accounts,omitempty"`
}

// LLMBinding 是模型到账号的绑定。Account 形如 "code#下标"，0 表示主 Key。
// Upstream 为空表示上游模型名与对外名一致；Weight 用于同池轮转。
type LLMBinding struct {
	Account  string `json:"account"`
	Upstream string `json:"upstream,omitempty"`
	Weight   int    `json:"weight,omitempty"`
	Enabled  *bool  `json:"enabled,omitempty"`
}

func (b LLMBinding) IsEnabled() bool { return b.Enabled == nil || *b.Enabled }

func (b LLMBinding) WeightValue() int {
	if b.Weight > 0 {
		return b.Weight
	}
	return 1
}

func (b LLMBinding) UpstreamModel(public string) string {
	if upstream := strings.TrimSpace(b.Upstream); upstream != "" {
		return upstream
	}
	return strings.TrimSpace(public)
}

// LLMModel 是平台对外暴露的模型：一个模型名 + 一组供给账号 + 计费单价。
type LLMModel struct {
	Name     string       `json:"name"`
	Default  bool         `json:"default,omitempty"`
	Bindings []LLMBinding `json:"bindings,omitempty"`
	// 单价按「元 / 百万 token」计，用于把用量折算成费用；为 0 表示不计费。
	PriceInput  float64 `json:"priceInput,omitempty"`
	PriceOutput float64 `json:"priceOutput,omitempty"`
}

// Cost 按模型单价折算一次调用的费用（元），保留 6 位小数。
func (m LLMModel) Cost(promptTokens, outputTokens int) float64 {
	cost := float64(promptTokens)/1e6*m.PriceInput + float64(outputTokens)/1e6*m.PriceOutput
	return math.Round(cost*1e6) / 1e6
}

// AIModelByName 按对外模型名查找模型定义（大小写不敏感）。
func AIModelByName(data Data, name string) (LLMModel, bool) {
	name = strings.TrimSpace(name)
	for _, model := range data.LLMModels {
		if strings.EqualFold(model.Name, name) {
			return model, true
		}
	}
	return LLMModel{}, false
}

// ---------- 账号体系：调用令牌 ----------

// AIToken 是对外调用凭证（OpenAI 兼容 Bearer Key），补齐「账号体系」的最后一环：
// 上游账号（LLMProvider.Accounts）→ 对外模型（LLMModel）→ 调用令牌（AIToken）。
// 令牌决定「谁能调、能调哪些模型、能用多少额度」。
type AIToken struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Key        string   `json:"key"`
	KeyHint    string   `json:"keyHint,omitempty"`
	Models     []string `json:"models,omitempty"`
	Quota      float64  `json:"quota,omitempty"`
	ExpiresAt  string   `json:"expiresAt,omitempty"`
	Enabled    bool     `json:"enabled"`
	CreatedAt  string   `json:"createdAt,omitempty"`
	LastUsedAt string   `json:"lastUsedAt,omitempty"`
}

// AllowsModel 判断令牌是否允许调用该模型：未配置模型范围表示全部放行。
func (t AIToken) AllowsModel(name string) bool {
	if len(t.Models) == 0 {
		return true
	}
	name = strings.TrimSpace(name)
	for _, item := range t.Models {
		item = strings.TrimSpace(item)
		if item == "*" || strings.EqualFold(item, name) {
			return true
		}
	}
	return false
}

// Expired 判断令牌是否已过期：支持 RFC3339 与 YYYY-MM-DD 两种写法。
func (t AIToken) Expired(now time.Time) bool {
	value := strings.TrimSpace(t.ExpiresAt)
	if value == "" {
		return false
	}
	expire, err := time.Parse(time.RFC3339, value)
	if err != nil {
		// 日期口径按本地时区：过期日表示「当天结束」，用 UTC 解析会把当天算成未过期。
		date, dateErr := time.ParseInLocation("2006-01-02", value, time.Local)
		if dateErr != nil {
			return false
		}
		expire = date.Add(24*time.Hour - time.Second)
	}
	return now.After(expire)
}

// NewAITokenKey 生成对外调用密钥：sk-openiter- + 32 位随机十六进制。
func NewAITokenKey() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "sk-openiter-" + strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return "sk-openiter-" + hex.EncodeToString(buf)
}

// ---------- 用量明细 ----------

// AIUsageLog 是一次模型调用的用量明细：令牌 → 模型 → 上游账号，含 token 与费用。
type AIUsageLog struct {
	ID           string  `json:"id"`
	At           string  `json:"at"`
	Source       string  `json:"source,omitempty"`
	TokenID      string  `json:"tokenId,omitempty"`
	TokenName    string  `json:"tokenName,omitempty"`
	Model        string  `json:"model"`
	Account      string  `json:"account,omitempty"`
	AccountLabel string  `json:"accountLabel,omitempty"`
	PromptTokens int     `json:"promptTokens,omitempty"`
	OutputTokens int     `json:"outputTokens,omitempty"`
	TotalTokens  int     `json:"totalTokens,omitempty"`
	Cost         float64 `json:"cost,omitempty"`
	LatencyMs    int64   `json:"latencyMs,omitempty"`
	Status       string  `json:"status"`
	Detail       string  `json:"detail,omitempty"`
}

// AIParseUsage 从 OpenAI 兼容响应里取 token 用量；解析不到时返回 0。
func AIParseUsage(content []byte) (int, int) {
	if len(content) == 0 {
		return 0, 0
	}
	var payload struct {
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(content, &payload); err != nil {
		return 0, 0
	}
	return payload.Usage.PromptTokens, payload.Usage.CompletionTokens
}

// AIUsageBucket 是按维度（模型 / 令牌 / 账号）聚合后的用量。
type AIUsageBucket struct {
	Key      string  `json:"key"`
	Label    string  `json:"label,omitempty"`
	Requests int     `json:"requests"`
	Tokens   int     `json:"tokens"`
	Cost     float64 `json:"cost"`
	Failed   int     `json:"failed,omitempty"`
}

// AIUsagePoint 是趋势图上的一个时间点（按天）。
type AIUsagePoint struct {
	Date     string  `json:"date"`
	Requests int     `json:"requests"`
	Tokens   int     `json:"tokens"`
	Cost     float64 `json:"cost"`
}

// AIUsageHour 是概览页「时段消费」的小时桶（本地时间，含当前小时）。
type AIUsageHour struct {
	Hour     string  `json:"hour"` // yyyy-MM-ddTHH
	Requests int     `json:"requests"`
	Tokens   int     `json:"tokens"`
	Cost     float64 `json:"cost"`
}

// AIUsageCompare 给出当前窗口与上一窗口的总量，用于环比展示。
type AIUsageCompare struct {
	Current  AIUsagePoint `json:"current"`
	Previous AIUsagePoint `json:"previous"`
}

// AIUsageSummary 是用量统计页的完整载荷。
type AIUsageSummary struct {
	Range        string          `json:"range"`
	Since        string          `json:"since"`
	Requests     int             `json:"requests"`
	Tokens       int             `json:"tokens"`
	Cost         float64         `json:"cost"`
	Failed       int             `json:"failed"`
	SuccessRate  float64         `json:"successRate"`
	AvgLatencyMs float64         `json:"avgLatencyMs"`
	Trend        []AIUsagePoint  `json:"trend"`
	ByModel      []AIUsageBucket `json:"byModel"`
	ByToken      []AIUsageBucket `json:"byToken"`
	ByAccount    []AIUsageBucket `json:"byAccount"`
	Logs         []AIUsageLog    `json:"logs"`
}

// AIUsageRanges 支持的时间窗口：今日 / 近 7 天 / 近 30 天。
var AIUsageRanges = map[string]time.Duration{
	"1d":  24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
	"30d": 30 * 24 * time.Hour,
}

// AIUsageSince 把时间窗口换算成起始时间，未知窗口按 7 天处理。
func AIUsageSince(rangeKey string, now time.Time) (string, time.Time) {
	key := strings.TrimSpace(rangeKey)
	window, ok := AIUsageRanges[key]
	if !ok {
		key, window = "7d", AIUsageRanges["7d"]
	}
	return key, now.Add(-window)
}

// BuildAIUsageSummary 汇总指定时间窗口内的用量：总量、趋势、按模型/令牌/账号分布与明细。
func BuildAIUsageSummary(logs []AIUsageLog, rangeKey string, since, now time.Time) AIUsageSummary {
	key := strings.TrimSpace(rangeKey)
	if _, ok := AIUsageRanges[key]; !ok {
		key = "7d"
	}
	summary := AIUsageSummary{
		Range: key, Since: since.UTC().Format(time.RFC3339),
		Trend: []AIUsagePoint{}, ByModel: []AIUsageBucket{}, ByToken: []AIUsageBucket{},
		ByAccount: []AIUsageBucket{}, Logs: []AIUsageLog{},
	}
	type bucket struct {
		label    string
		requests int
		tokens   int
		cost     float64
		failed   int
	}
	models, tokens, accounts := map[string]*bucket{}, map[string]*bucket{}, map[string]*bucket{}
	days := map[string]*AIUsagePoint{}
	var latencyTotal int64
	collect := func(target map[string]*bucket, id, name string, log AIUsageLog) {
		if strings.TrimSpace(id) == "" {
			return
		}
		item := target[id]
		if item == nil {
			item = &bucket{label: name}
			target[id] = item
		}
		item.requests++
		item.tokens += log.TotalTokens
		item.cost += log.Cost
		if log.Status != "success" {
			item.failed++
		}
	}
	for _, log := range logs {
		at, err := time.Parse(time.RFC3339, log.At)
		if err != nil || at.Before(since) {
			continue
		}
		summary.Requests++
		summary.Tokens += log.TotalTokens
		summary.Cost += log.Cost
		latencyTotal += log.LatencyMs
		if log.Status != "success" {
			summary.Failed++
		}
		day := at.Local().Format("2006-01-02")
		point := days[day]
		if point == nil {
			point = &AIUsagePoint{Date: day}
			days[day] = point
		}
		point.Requests++
		point.Tokens += log.TotalTokens
		point.Cost += log.Cost
		collect(models, log.Model, log.Model, log)
		collect(tokens, log.TokenID, log.TokenName, log)
		collect(accounts, log.Account, log.AccountLabel, log)
	}
	if summary.Requests > 0 {
		summary.SuccessRate = math.Round(float64(summary.Requests-summary.Failed)/float64(summary.Requests)*10000) / 100
		summary.AvgLatencyMs = math.Round(float64(latencyTotal)/float64(summary.Requests)*10) / 10
	}
	summary.Cost = math.Round(summary.Cost*1e6) / 1e6
	flatten := func(source map[string]*bucket) []AIUsageBucket {
		out := make([]AIUsageBucket, 0, len(source))
		for id, item := range source {
			out = append(out, AIUsageBucket{Key: id, Label: item.label, Requests: item.requests, Tokens: item.tokens, Cost: math.Round(item.cost*1e6) / 1e6, Failed: item.failed})
		}
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].Cost != out[j].Cost {
				return out[i].Cost > out[j].Cost
			}
			if out[i].Requests != out[j].Requests {
				return out[i].Requests > out[j].Requests
			}
			return out[i].Key < out[j].Key
		})
		return out
	}
	summary.ByModel, summary.ByToken, summary.ByAccount = flatten(models), flatten(tokens), flatten(accounts)
	// 趋势按自然日补齐，缺失的日期补 0，前端直接画柱状图。
	for cursor := time.Date(since.Local().Year(), since.Local().Month(), since.Local().Day(), 0, 0, 0, 0, time.Local); !cursor.After(now); cursor = cursor.AddDate(0, 0, 1) {
		day := cursor.Format("2006-01-02")
		point := days[day]
		if point == nil {
			point = &AIUsagePoint{Date: day}
		}
		point.Cost = math.Round(point.Cost*1e6) / 1e6
		summary.Trend = append(summary.Trend, *point)
	}
	sorted := make([]AIUsageLog, 0, len(logs))
	for _, log := range logs {
		if at, err := time.Parse(time.RFC3339, log.At); err == nil && !at.Before(since) {
			sorted = append(sorted, log)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At > sorted[j].At })
	if len(sorted) > 100 {
		sorted = sorted[:100]
	}
	summary.Logs = sorted
	return summary
}

// AITokenDTO 是令牌列表项：在令牌本体上叠加用量与剩余额度。
type AITokenDTO struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Key        string   `json:"key"`
	KeyHint    string   `json:"keyHint"`
	Models     []string `json:"models"`
	Quota      float64  `json:"quota"`
	ExpiresAt  string   `json:"expiresAt,omitempty"`
	Enabled    bool     `json:"enabled"`
	CreatedAt  string   `json:"createdAt,omitempty"`
	LastUsedAt string   `json:"lastUsedAt,omitempty"`
	Used       float64  `json:"used"`
	Requests   int      `json:"requests"`
	Tokens     int      `json:"tokens"`
	Remaining  float64  `json:"remaining"`
}

// BuildAITokenDTOs 生成令牌列表，并附带每个令牌的累计用量（额度用尽判断与列表展示共用）。
func BuildAITokenDTOs(data Data) []AITokenDTO {
	used := map[string]float64{}
	requests := map[string]int{}
	tokens := map[string]int{}
	for _, log := range data.AIUsage {
		if log.TokenID == "" {
			continue
		}
		used[log.TokenID] += log.Cost
		requests[log.TokenID]++
		tokens[log.TokenID] += log.TotalTokens
	}
	out := make([]AITokenDTO, 0, len(data.AITokens))
	for _, token := range data.AITokens {
		models := token.Models
		if models == nil {
			models = []string{}
		}
		remaining := -1.0
		if token.Quota > 0 {
			remaining = math.Round((token.Quota-used[token.ID])*1e6) / 1e6
			if remaining < 0 {
				remaining = 0
			}
		}
		out = append(out, AITokenDTO{
			ID: token.ID, Name: token.Name, Key: token.Key, KeyHint: token.KeyHint, Models: models,
			Quota: token.Quota, ExpiresAt: token.ExpiresAt, Enabled: token.Enabled,
			CreatedAt: token.CreatedAt, LastUsedAt: token.LastUsedAt,
			Used: math.Round(used[token.ID]*1e6) / 1e6, Requests: requests[token.ID],
			Tokens: tokens[token.ID], Remaining: remaining,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

// AssistantSkill 是一段可独立启用的提示词片段。
type AssistantSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Group       string `json:"group,omitempty"`
	Description string `json:"description,omitempty"`
	Content     string `json:"content"`
	Enabled     bool   `json:"enabled"`
	// Builtin 标记平台内置技能，前端据此展示「内置」标签。
	Builtin bool `json:"builtin,omitempty"`
}

// AssistantConfig 是 AI 助手的可配置项（参考 k8s 运维助手 Agent 设置，按平台现状精简）。
type AssistantConfig struct {
	SystemPrompt string           `json:"systemPrompt,omitempty"`
	PromptExtra  string           `json:"promptExtra,omitempty"`
	MaxSteps     int              `json:"maxSteps,omitempty"`
	ApprovalMode string           `json:"approvalMode,omitempty"`
	Skills       []AssistantSkill `json:"skills,omitempty"`
	// DisabledTools 停用的工具名：既可以是内置工具（openiter_decide），
	// 也可以是 MCP 工具全名（mcp_<server>_<tool>）。停用后不会注册给模型，
	// 即使模型凭历史记忆硬调也会在调用前被拒绝。
	DisabledTools []string `json:"disabledTools,omitempty"`
}

// ToolDisabled 判断某个工具是否被管理员停用。
func (c *AssistantConfig) ToolDisabled(name string) bool {
	for _, item := range c.DisabledTools {
		if item == name {
			return true
		}
	}
	return false
}

const (
	aiApprovalManual     = "manual"
	aiApprovalFullAccess = "full_access"
)

func (c *AssistantConfig) Normalize() {
	if c.ApprovalMode != aiApprovalFullAccess {
		c.ApprovalMode = aiApprovalManual
	}
	c.SystemPrompt = strings.TrimSpace(c.SystemPrompt)
	c.PromptExtra = strings.TrimSpace(c.PromptExtra)
	if c.MaxSteps <= 0 || c.MaxSteps > 30 {
		c.MaxSteps = 6
	}
	// 停用清单去重去空；未知工具名保留（工具注册表变化后仍能对上）。
	seenTool := map[string]bool{}
	disabled := make([]string, 0, len(c.DisabledTools))
	for _, name := range c.DisabledTools {
		name = strings.TrimSpace(name)
		if name == "" || seenTool[name] {
			continue
		}
		seenTool[name] = true
		disabled = append(disabled, name)
	}
	c.DisabledTools = disabled
	if c.Skills == nil {
		c.Skills = []AssistantSkill{}
	}
	seen := map[string]bool{}
	skills := make([]AssistantSkill, 0, len(c.Skills))
	for _, skill := range c.Skills {
		skill.ID = strings.TrimSpace(skill.ID)
		if skill.ID == "" {
			skill.ID = id()
		}
		if seen[skill.ID] {
			continue
		}
		seen[skill.ID] = true
		skill.Name = strings.TrimSpace(skill.Name)
		skill.Group = strings.TrimSpace(skill.Group)
		skill.Description = strings.TrimSpace(skill.Description)
		skill.Content = strings.TrimSpace(skill.Content)
		skills = append(skills, skill)
	}
	c.Skills = skills
}

// skillsText 把所有启用且非空的技能拼成一段，注入助手系统提示词。
// BoundSkills returns enabled library skills referenced by the Agent.
func (c AssistantConfig) BoundSkills(ids []string) []AssistantSkill {
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	var skills []AssistantSkill
	for _, skill := range c.Skills {
		if selected[skill.ID] && skill.Enabled && strings.TrimSpace(skill.Content) != "" {
			skills = append(skills, skill)
		}
	}
	return skills
}

func (c *AssistantConfig) SkillsText() string {
	var sb strings.Builder
	for _, skill := range c.Skills {
		if !skill.Enabled || strings.TrimSpace(skill.Content) == "" {
			continue
		}
		if name := strings.TrimSpace(skill.Name); name != "" {
			sb.WriteString("# 技能：")
			sb.WriteString(name)
			sb.WriteString("\n")
		}
		sb.WriteString(skill.Content)
		sb.WriteString("\n\n")
	}
	return strings.TrimSpace(sb.String())
}

// SkillsTextByID 只取指定 ID 的技能片段：用户在对话里勾选的技能单独生效，
// 不受「启用/停用」开关影响（勾选本身就是明确的使用意图）。
// ids 为空时返回空串，表示沿用默认的 SkillsText。
func (c *AssistantConfig) SkillsTextByID(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			wanted[id] = true
		}
	}
	var sb strings.Builder
	for _, skill := range c.Skills {
		if !wanted[skill.ID] || strings.TrimSpace(skill.Content) == "" {
			continue
		}
		if name := strings.TrimSpace(skill.Name); name != "" {
			sb.WriteString("# 技能：")
			sb.WriteString(name)
			sb.WriteString("\n")
		}
		sb.WriteString(skill.Content)
		sb.WriteString("\n\n")
	}
	return strings.TrimSpace(sb.String())
}

// SplitAccountRef 解析账号引用，返回厂商 code 与账号下标。
func SplitAccountRef(ref string) (string, int, bool) {
	ref = strings.TrimSpace(ref)
	pos := strings.LastIndex(ref, "#")
	if pos <= 0 || pos == len(ref)-1 {
		return "", 0, false
	}
	code := strings.TrimSpace(ref[:pos])
	index, err := strconv.Atoi(strings.TrimSpace(ref[pos+1:]))
	if err != nil || index < 0 {
		return "", 0, false
	}
	return code, index, true
}

// AccountRef 生成账号引用。
func AccountRef(code string, index int) string { return code + "#" + strconv.Itoa(index) }

// ---------- 路由组：把一个请求分发到「模型 → 账号」候选链 ----------

// 路由策略：决定候选模型的尝试顺序，账号层再按权重/冷却轮询。
const (
	RouteStrategySmart    = "smart"    // 难题给强模型，简单的给便宜模型
	RouteStrategyCheap    = "cheap"    // 便宜优先，失败再升级到强模型
	RouteStrategyFailover = "failover" // 永不卡住：严格按声明顺序互为后备
	RouteStrategyPlan     = "plan"     // 计划优先：付费/高优先级账号排在前面
	RouteStrategyFast     = "fast"     // 最快优先：按实测平均延迟排序
	RouteStrategyEven     = "even"     // 均匀分组：模型内账号轮询
)

// ValidRouteStrategy 判断策略名是否在支持范围内。
func ValidRouteStrategy(value string) bool {
	switch value {
	case RouteStrategySmart, RouteStrategyCheap, RouteStrategyFailover, RouteStrategyPlan, RouteStrategyFast, RouteStrategyEven:
		return true
	}
	return false
}

// AIRouteGroup 是一组「可互相兜底」的对外模型，名称可直接当作 model 使用。
type AIRouteGroup struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Template  string   `json:"template,omitempty"`
	Strategy  string   `json:"strategy"`
	Models    []string `json:"models"`
	Enabled   bool     `json:"enabled"`
	CreatedAt string   `json:"createdAt,omitempty"`
}

// AIRouteSettings 是全局路由偏好，对应路由组页底部的「设置」。
type AIRouteSettings struct {
	AutoCreate       bool     `json:"autoCreate"`
	ExcludeProviders []string `json:"excludeProviders,omitempty"`
	NameInAgent      string   `json:"nameInAgent"` // off / custom / on
	CustomName       string   `json:"customName,omitempty"`
	OnRateLimit      string   `json:"onRateLimit"` // keep / last
	OnSilent         string   `json:"onSilent"`    // wait / 30 / 60 / 120
	AllBusy          string   `json:"allBusy"`     // off / 1 / 2 / 4
}

// Normalize 补齐历史数据里缺失的设置项，保证运行时判断简单。
func (s *AIRouteSettings) Normalize() {
	if s.NameInAgent != "off" && s.NameInAgent != "custom" {
		s.NameInAgent = "on"
	}
	if s.OnRateLimit != "keep" {
		s.OnRateLimit = "last"
	}
	// 「迟迟不出字」默认 2 分钟：老数据里的 wait（一直等）会让整条流水线挂死，
	// 这里统一迁移成有上限的默认值；需要更长等待可在设置里选 5 分钟。
	switch strings.TrimSpace(s.OnSilent) {
	case "", "wait":
		s.OnSilent = "120"
	}
	if s.AllBusy == "" {
		s.AllBusy = "off"
	}
}

// SilentTimeout 返回「迟迟不出字」的等待上限，0 表示一直等。
func (s AIRouteSettings) SilentTimeout() time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(s.OnSilent))
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// BusyWindow 返回「成员全都忙」的重试窗口，0 表示立即失败。
func (s AIRouteSettings) BusyWindow() time.Duration {
	minutes, err := strconv.Atoi(strings.TrimSpace(s.AllBusy))
	if err != nil || minutes <= 0 {
		return 0
	}
	return time.Duration(minutes) * time.Minute
}

// AIRouteTemplate 是「从模板开始」卡片：模板只描述策略与建议成员，创建后仍可编辑。
type AIRouteTemplate struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Tagline     string   `json:"tagline"`
	Description string   `json:"description"`
	Strategy    string   `json:"strategy"`
	Icon        string   `json:"icon"`
	Badges      []string `json:"badges"`
	Suggested   []string `json:"suggested"`
}

// AIRouteTemplates 按当前已配置的模型生成模板与建议成员。
func AIRouteTemplates(data Data) []AIRouteTemplate {
	strong := []string{}
	cheap := []string{}
	all := []string{}
	for _, model := range data.LLMModels {
		name := strings.TrimSpace(model.Name)
		if name == "" {
			continue
		}
		all = append(all, name)
		switch RouteTier(name) {
		case 0:
			strong = append(strong, name)
		case 1:
			cheap = append(cheap, name)
		}
	}
	pick := func(list []string, fallback []string) []string {
		if len(list) > 0 {
			return list
		}
		return fallback
	}
	templates := []AIRouteTemplate{
		{ID: "smart", Name: "难题给强模型，简单的给便宜模型", Tagline: "自动按难度分档", Strategy: RouteStrategySmart, Icon: "brain",
			Description: "难的、长的任务交给最强的模型，简单的任务和压缩交给便宜模型。",
			Badges:      []string{"难度分档", "省钱"},
			Suggested:   append(append([]string{}, pick(strong, all)...), pick(cheap, nil)...)},
		{ID: "cheap", Name: "便宜优先", Tagline: "先用便宜的，失败再升级", Strategy: RouteStrategyCheap, Icon: "coin",
			Description: "先用便宜模型；需要高推理或便宜模型都失败时，交给最强的模型。",
			Badges:      []string{"省钱", "自动升级"},
			Suggested:   append(append([]string{}, pick(cheap, all)...), pick(strong, nil)...)},
		{ID: "failover", Name: "永不卡住", Tagline: "多供应商互为后备", Strategy: RouteStrategyFailover, Icon: "shield",
			Description: "每家供应商最强的模型依次互为后备；一家挂了，其它照样能用。",
			Badges:      []string{"高可用", "故障转移"},
			Suggested:   append([]string{}, all...)},
		{ID: "plan", Name: "计划优先", Tagline: "按付费账号排序", Strategy: RouteStrategyPlan, Icon: "ticket",
			Description: "订阅和 Token 套餐优先，按付费的密钥排在前面。",
			Badges:      []string{"成本可控"},
			Suggested:   append([]string{}, all...)},
		{ID: "fast", Name: "最快优先", Tagline: "响应最快的排前面", Strategy: RouteStrategyFast, Icon: "bolt",
			Description: "最近响应最快的供应商排在前面，偶尔慢的自动降级。",
			Badges:      []string{"低延迟"},
			Suggested:   append([]string{}, all...)},
		{ID: "even", Name: "均匀分组", Tagline: "账号间轮询", Strategy: RouteStrategyEven, Icon: "users",
			Description: "最强模型在所有提供它的供应商和账号间轮流使用，摊平额度。",
			Badges:      []string{"负载均衡"},
			Suggested:   append([]string{}, pick(strong, all)...)},
	}
	return templates
}

// RouteTier 用模型名粗略分档：0 强、1 便宜、2 未知（只用于模板建议与 smart 策略）。
func RouteTier(name string) int {
	lower := strings.ToLower(name)
	for _, token := range []string{"mini", "flash", "turbo", "air", "lite", "nano", "small", "8b"} {
		if strings.Contains(lower, token) {
			return 1
		}
	}
	for _, token := range []string{"pro", "max", "opus", "ultra", "70b", "72b", "235b", "671b", "sonnet", "4o"} {
		if strings.Contains(lower, token) {
			return 0
		}
	}
	return 2
}

// RouteGroupByName 按名称查找启用中的路由组（名称大小写不敏感）。
func RouteGroupByName(data Data, name string) (AIRouteGroup, bool) {
	name = strings.TrimSpace(name)
	for _, group := range data.AIRouteGroups {
		if group.Enabled && strings.EqualFold(strings.TrimSpace(group.Name), name) {
			return group, true
		}
	}
	return AIRouteGroup{}, false
}

// ModelLatency 汇总用量明细里的平均延迟（毫秒），供「最快优先」排序。
func ModelLatency(logs []AIUsageLog) map[string]float64 {
	type stat struct {
		total int64
		count int
	}
	stats := map[string]*stat{}
	for _, log := range logs {
		if log.Status != "success" || log.LatencyMs <= 0 || strings.TrimSpace(log.Model) == "" {
			continue
		}
		item := stats[log.Model]
		if item == nil {
			item = &stat{}
			stats[log.Model] = item
		}
		item.total += log.LatencyMs
		item.count++
	}
	out := map[string]float64{}
	for name, item := range stats {
		out[name] = float64(item.total) / float64(item.count)
	}
	return out
}

// RouteModelOrder 按策略给出候选模型的尝试顺序，promptChars 是本次请求的规模。
func RouteModelOrder(group AIRouteGroup, data Data, promptChars int, latency map[string]float64) []string {
	ordered := make([]string, 0, len(group.Models))
	seen := map[string]bool{}
	for _, item := range group.Models {
		item = strings.TrimSpace(item)
		if item == "" || seen[strings.ToLower(item)] {
			continue
		}
		if _, ok := AIModelByName(data, item); !ok {
			continue
		}
		seen[strings.ToLower(item)] = true
		ordered = append(ordered, item)
	}
	price := func(name string) float64 {
		model, _ := AIModelByName(data, name)
		return model.PriceInput + model.PriceOutput
	}
	priority := func(name string) int {
		model, _ := AIModelByName(data, name)
		best := 0
		for _, binding := range model.Bindings {
			code, _, ok := SplitAccountRef(binding.Account)
			if !ok {
				continue
			}
			if provider, exists := ProviderByCode(data, code); exists && provider.Priority > best {
				best = provider.Priority
			}
		}
		return best
	}
	switch group.Strategy {
	case RouteStrategyCheap:
		sort.SliceStable(ordered, func(i, j int) bool { return price(ordered[i]) < price(ordered[j]) })
	case RouteStrategyFast:
		sort.SliceStable(ordered, func(i, j int) bool {
			left, leftOK := latency[ordered[i]]
			right, rightOK := latency[ordered[j]]
			if leftOK != rightOK {
				return leftOK
			}
			if !leftOK {
				return false
			}
			return left < right
		})
	case RouteStrategyPlan:
		sort.SliceStable(ordered, func(i, j int) bool { return priority(ordered[i]) > priority(ordered[j]) })
	case RouteStrategySmart:
		// 长上下文视为「难题」走强模型；短请求先走便宜的，失败再升级。
		strongFirst := promptChars >= 1200
		if !strongFirst {
			sort.SliceStable(ordered, func(i, j int) bool {
				left, right := RouteTier(ordered[i]), RouteTier(ordered[j])
				if left != right {
					return left > right
				}
				return price(ordered[i]) < price(ordered[j])
			})
		} else {
			sort.SliceStable(ordered, func(i, j int) bool {
				left, right := RouteTier(ordered[i]), RouteTier(ordered[j])
				if left != right {
					return left < right
				}
				return price(ordered[i]) > price(ordered[j])
			})
		}
	}
	return ordered
}

// PromptChars 粗略估算请求规模：消息内容字符数之和，用于「难度分档」。
func PromptChars(payload map[string]any) int {
	messages, ok := payload["messages"].([]any)
	if !ok {
		if text, exists := payload["prompt"].(string); exists {
			return len([]rune(text))
		}
		return 0
	}
	total := 0
	for _, item := range messages {
		message, ok := item.(map[string]any)
		if !ok {
			continue
		}
		content, _ := message["content"].(string)
		total += len([]rune(content))
	}
	return total
}

func init() { _ = log.Default() }

func ItoaLocal(value int) string { return strconv.Itoa(value) }
