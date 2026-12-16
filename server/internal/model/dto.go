package model

import (
	"errors"
	"os"
	"sort"
	"strings"
)

type AIAccountDTO struct {
	Index   int    `json:"index"`
	Ref     string `json:"ref"`
	Label   string `json:"label"`
	KeyHint string `json:"keyHint"`
	Enabled bool   `json:"enabled"`
	Primary bool   `json:"primary,omitempty"`
}

type AIProviderDTO struct {
	Code        string         `json:"code"`
	Name        string         `json:"name"`
	BaseURL     string         `json:"baseUrl"`
	Protocol    string         `json:"protocol"`
	Description string         `json:"description,omitempty"`
	Priority    int            `json:"priority"`
	Enabled     bool           `json:"enabled"`
	Models      []string       `json:"models"`
	Accounts    []AIAccountDTO `json:"accounts"`
	Routable    bool           `json:"routable"`
}

type AIModelAccountDTO struct {
	Ref      string `json:"ref"`
	Provider string `json:"provider"`
	Label    string `json:"label"`
	KeyHint  string `json:"keyHint"`
	Upstream string `json:"upstream"`
	Weight   int    `json:"weight"`
	Enabled  bool   `json:"enabled"`
	Routable bool   `json:"routable"`
}

type AIModelDTO struct {
	Name        string              `json:"name"`
	Default     bool                `json:"default"`
	Available   bool                `json:"available"`
	PriceInput  float64             `json:"priceInput"`
	PriceOutput float64             `json:"priceOutput"`
	Accounts    []AIModelAccountDTO `json:"accounts"`
}

type AICatalogResponse struct {
	Providers      []AIProviderDTO   `json:"providers"`
	Models         []AIModelDTO      `json:"models"`
	Assistant      AssistantConfig   `json:"assistant"`
	ModelPool      bool              `json:"modelPool"`
	EnvFallback    bool              `json:"envFallback"`
	RouteGroups    []AIRouteGroup    `json:"routeGroups"`
	RouteSettings  AIRouteSettings   `json:"routeSettings"`
	RouteTemplates []AIRouteTemplate `json:"routeTemplates"`
	// AssistantTools 是助手可用的内置工具清单，供「工具停用」界面渲染开关。
	AssistantTools []AssistantToolInfo `json:"assistantTools"`
}

// AssistantToolInfo 描述一个可被停用的助手工具。
type AssistantToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Group       string `json:"group"`
	Risk        string `json:"risk"` // high=写操作；空=只读
	// Permission 是该工具在运行时校验的权限码；空表示登录即可用。
	// 前端据此在「工具停用」界面标注所需权限，避免管理员误以为停用清单就是全部权限边界。
	Permission string `json:"permission,omitempty"`
}

func BuildAICatalog(data Data) AICatalogResponse {
	result := AICatalogResponse{Providers: []AIProviderDTO{}, Models: []AIModelDTO{}, Assistant: data.Assistant, ModelPool: false, EnvFallback: os.Getenv("OPENITER_MODEL_URL") != ""}
	suppliers := map[string][]string{}
	for _, model := range data.LLMModels {
		for _, binding := range model.Bindings {
			code, _, ok := SplitAccountRef(binding.Account)
			if !ok {
				continue
			}
			provider, exists := ProviderByCode(data, code)
			if !exists || !provider.Routable() {
				continue
			}
			suppliers[strings.ToLower(model.Name)] = AIDedup(suppliers[strings.ToLower(model.Name)], code)
		}
	}
	for _, provider := range data.LLMProviders {
		accounts := make([]AIAccountDTO, 0, len(provider.Accounts)+1)
		if strings.TrimSpace(provider.APIKey) != "" {
			accounts = append(accounts, AIAccountDTO{Index: 0, Ref: AccountRef(provider.Code, 0), Label: "主 Key", KeyHint: AIMaskKey(provider.APIKey), Enabled: provider.Enabled, Primary: true})
		}
		for i, account := range provider.Accounts {
			accounts = append(accounts, AIAccountDTO{
				Index: i + 1, Ref: AccountRef(provider.Code, i+1), Label: account.Label,
				KeyHint: AIMaskKey(account.APIKey), Enabled: account.IsEnabled() && provider.Enabled,
			})
		}
		models := make([]string, 0)
		for _, model := range data.LLMModels {
			for _, binding := range model.Bindings {
				code, _, ok := SplitAccountRef(binding.Account)
				if ok && code == provider.Code {
					models = AIDedup(models, model.Name)
				}
			}
		}
		result.Providers = append(result.Providers, AIProviderDTO{
			Code: provider.Code, Name: provider.Name, BaseURL: provider.BaseURL,
			Protocol: provider.Protocol, Description: provider.Description, Priority: provider.Priority,
			Enabled: provider.Enabled, Models: models, Accounts: accounts, Routable: provider.Routable(),
		})
	}
	for _, model := range data.LLMModels {
		row := AIModelDTO{Name: model.Name, Default: model.Default, PriceInput: model.PriceInput, PriceOutput: model.PriceOutput, Accounts: []AIModelAccountDTO{}}
		for _, binding := range model.Bindings {
			code, index, ok := SplitAccountRef(binding.Account)
			if !ok {
				continue
			}
			provider, exists := ProviderByCode(data, code)
			if !exists {
				continue
			}
			account, resolved := provider.AccountAt(index)
			enabled := resolved && account.IsEnabled() && provider.Enabled && binding.IsEnabled()
			label := strings.TrimSpace(account.Label)
			if label == "" {
				label = "账号 " + ItoaLocal(index+1)
			}
			routable := enabled && provider.Routable()
			row.Accounts = append(row.Accounts, AIModelAccountDTO{
				Ref: binding.Account, Provider: provider.Name, Label: label,
				KeyHint: AIMaskKey(account.APIKey), Upstream: binding.UpstreamModel(model.Name),
				Weight: binding.WeightValue(), Enabled: enabled, Routable: routable,
			})
			if routable {
				row.Available = true
				result.ModelPool = true
			}
		}
		result.Models = append(result.Models, row)
	}
	result.RouteGroups = data.AIRouteGroups
	if result.RouteGroups == nil {
		result.RouteGroups = []AIRouteGroup{}
	}
	result.RouteSettings = data.RouteSettings
	result.RouteSettings.Normalize()
	result.RouteTemplates = AIRouteTemplates(data)
	result.AssistantTools = AssistantToolCatalog()
	return result
}

// AssistantToolCatalog 返回可被停用的助手内置工具清单。
// 与 service.MCPTools() 保持同名；这里放在 model 层避免 handler 反向依赖 service。
func AssistantToolCatalog() []AssistantToolInfo {
	return []AssistantToolInfo{
		{Name: "openiter_list_workflows", Description: "列出可用工作流模板", Group: "工作流", Risk: ""},
		{Name: "openiter_list_runs", Description: "列出当前工作空间的运行记录", Group: "工作流", Risk: ""},
		{Name: "openiter_get_run", Description: "查看某条运行的节点状态与产物", Group: "工作流", Risk: ""},
		{Name: "openiter_create_work_item", Description: "创建并启动工作项（写操作）", Group: "工作流", Risk: "high"},
		{Name: "openiter_start_run", Description: "启动工作项运行（写操作）", Group: "工作流", Risk: "high"},
		{Name: "openiter_decide", Description: "通过或打回审批节点（写操作）", Group: "工作流", Risk: "high"},
		{Name: "openiter_list_issues", Description: "列出工作看板任务（只读）", Group: "看板", Risk: ""},
		{Name: "openiter_get_issue", Description: "查看看板任务、执行结果与关联运行", Group: "看板", Risk: ""},
		{Name: "openiter_create_issue", Description: "创建工作看板任务", Group: "看板", Risk: "high"},
		{Name: "openiter_update_issue", Description: "修改看板任务的标题/描述/验收/执行器/标签（写操作）", Group: "看板", Risk: "high"},
		{Name: "openiter_move_issue", Description: "改变看板任务状态（写操作）", Group: "看板", Risk: "high"},
		{Name: "openiter_comment_issue", Description: "在任务下追加评论，已完成任务会唤醒重跑（写操作）", Group: "看板", Risk: "high"},
		{Name: "openiter_split_issue", Description: "把任务拆成有序子任务（写操作）", Group: "看板", Risk: "high"},
		{Name: "openiter_list_inbox", Description: "列出需要人决策的收件箱事项（只读）", Group: "看板", Risk: ""},
		{Name: "openiter_distill_issue", Description: "把任务沉淀为 Playbook 经验（写操作）", Group: "看板", Risk: "high"},
		{Name: "openiter_dispatch_issue", Description: "派发看板任务给执行器（写操作）", Group: "看板", Risk: "high"},
		{Name: "openiter_review_issue", Description: "评审看板任务：通过或驳回（写操作）", Group: "看板", Risk: "high"},
		{Name: "openiter_issue_usage", Description: "查看任务运行次数、token 与成本（只读）", Group: "看板", Risk: ""},
		{Name: "openiter_issue_logs", Description: "回放任务执行日志（只读）", Group: "看板", Risk: ""},
		{Name: "openiter_list_worktrees", Description: "列出任务的并行工作树（只读）", Group: "看板", Risk: ""},
		{Name: "openiter_list_artifacts", Description: "列出任务产物（只读）", Group: "看板", Risk: ""},
		{Name: "openiter_list_squads", Description: "列出小队与成员（只读）", Group: "小队", Risk: ""},
		{Name: "openiter_save_squad", Description: "新建或更新小队（写操作）", Group: "小队", Risk: "high"},
		{Name: "openiter_route_issue", Description: "把任务交给小队自动路由并派发（写操作）", Group: "小队", Risk: "high"},
		{Name: "openiter_list_autopilots", Description: "列出定时任务（只读）", Group: "自动化", Risk: ""},
		{Name: "openiter_save_autopilot", Description: "新建或更新定时任务（写操作）", Group: "自动化", Risk: "high"},
		{Name: "openiter_list_skills", Description: "列出 Playbook 经验（只读）", Group: "沉淀", Risk: ""},
		{Name: "openiter_save_skill", Description: "新建或更新 Playbook 经验（写操作）", Group: "沉淀", Risk: "high"},
		{Name: "openiter_list_targets", Description: "查询工作流环境、项目和可用执行器", Group: "执行与项目", Risk: ""},
		{Name: "openiter_run_orca", Description: "调用 Orca 执行项目操作", Group: "执行与项目", Risk: "high"},
		{Name: "openiter_list_files", Description: "列出所选本机项目内的目录内容（只读）", Group: "执行与项目", Risk: "", Permission: "work:view"},
		{Name: "openiter_read_file", Description: "读取所选本机项目内的文件（只读）", Group: "执行与项目", Risk: "", Permission: "work:view"},
		{Name: "openiter_write_file", Description: "写入所选本机项目内的文件（写操作）", Group: "执行与项目", Risk: "high", Permission: "work:create"},
		{Name: "openiter_run_script", Description: "在所选本机项目目录执行 shell 命令（写操作）", Group: "执行与项目", Risk: "high", Permission: "work:create"},
		{Name: "openiter_playwright", Description: "用 Playwright 打开所选项目的本机预览并截图", Group: "执行与项目", Risk: "high", Permission: "work:create"},
		{Name: "openiter_list_hosts", Description: "列出当前用户可访问的在线运维主机（只读）", Group: "运维主机", Risk: "", Permission: "integration:view"},
		{Name: "openiter_exec_host", Description: "在纳管运维主机执行 shell 命令（写操作）", Group: "运维主机", Risk: "high", Permission: "integration:edit"},
		{Name: "openiter_list_host_files", Description: "列出运维主机上的目录内容（只读）", Group: "运维主机", Risk: "", Permission: "integration:view"},
		{Name: "openiter_read_host_file", Description: "读取运维主机上的文件（只读）", Group: "运维主机", Risk: "", Permission: "integration:view"},
		{Name: "openiter_write_host_file", Description: "写入运维主机上的文件（写操作）", Group: "运维主机", Risk: "high", Permission: "integration:edit"},
	}
}

// AssistantToolPermission 返回工具在运行时校验的权限码；空表示登录即可用。
// 与 AssistantToolCatalog 同源，避免「展示的权限」和「实际校验的权限」漂移。
func AssistantToolPermission(name string) string {
	for _, tool := range AssistantToolCatalog() {
		if tool.Name == name {
			return tool.Permission
		}
	}
	return ""
}

type AIProviderRequest struct {
	Code        string       `json:"code"`
	Name        string       `json:"name"`
	BaseURL     string       `json:"baseUrl"`
	Protocol    string       `json:"protocol"`
	Description string       `json:"description"`
	Priority    int          `json:"priority"`
	Enabled     bool         `json:"enabled"`
	APIKey      string       `json:"apiKey"`
	Accounts    []LLMAccount `json:"accounts"`
}

type AICodeRequest struct {
	Code string `json:"code"`
}

type AIBindingRequest struct {
	Ref      string `json:"ref"`
	Upstream string `json:"upstream,omitempty"`
	Weight   int    `json:"weight,omitempty"`
}

type AIModelRequest struct {
	Name        string             `json:"name"`
	Accounts    []AIBindingRequest `json:"accounts"`
	SetDefault  bool               `json:"setDefault,omitempty"`
	PriceInput  float64            `json:"priceInput,omitempty"`
	PriceOutput float64            `json:"priceOutput,omitempty"`
}

type AINameRequest struct {
	Name string `json:"name"`
}

// AITokenRequest 是调用令牌的创建/更新载荷；Enabled 用指针区分「未提交」与「显式停用」。
type AITokenRequest struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Models    []string `json:"models"`
	Quota     float64  `json:"quota"`
	ExpiresAt string   `json:"expiresAt"`
	Enabled   *bool    `json:"enabled"`
}

// AITokenIDRequest 是令牌的删除/操作载荷。
type AITokenIDRequest struct {
	ID string `json:"id"`
}

// AIRouteGroupRequest 是路由组的创建/更新载荷。
type AIRouteGroupRequest struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Template string   `json:"template"`
	Strategy string   `json:"strategy"`
	Models   []string `json:"models"`
	Enabled  *bool    `json:"enabled"`
}

type AIProviderTestResult struct {
	Ref       string `json:"ref"`
	Label     string `json:"label"`
	Success   bool   `json:"success"`
	LatencyMs int64  `json:"latencyMs"`
	Detail    string `json:"detail"`
}

// ChatScope 是助手对话的作用域：全部工作空间 / 工作流 / 环境 / 单条运行记录。
// ID 形如 "workflow:openspec-requirement"，由前端下拉直接回传。
type ChatScope struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
}

// BuildChatScopes 按当前用户空间生成可选作用域：全部 + 工作流 + 环境 + 最近运行。
func BuildChatScopes(data Data, space string) []ChatScope {
	scopes := []ChatScope{{ID: "all", Kind: "all", Name: "全部工作空间", Detail: "工作流、运行记录与环境"}}
	flows := make([]Workflow, 0, len(data.Workflows))
	for _, flow := range data.Workflows {
		flows = append(flows, flow)
	}
	sort.Slice(flows, func(i, j int) bool { return flows[i].Name < flows[j].Name })
	for _, flow := range flows {
		scopes = append(scopes, ChatScope{ID: "workflow:" + flow.ID, Kind: "workflow", Name: flow.Name, Detail: "工作流 · " + flow.ID})
	}
	environments := make([]Config, 0)
	for _, config := range data.Configs {
		if config.Kind == "environment" {
			environments = append(environments, config)
		}
	}
	sort.Slice(environments, func(i, j int) bool { return environments[i].Name < environments[j].Name })
	for _, config := range environments {
		scopes = append(scopes, ChatScope{ID: "environment:" + config.ID, Kind: "environment", Name: config.Name, Detail: "环境 · " + config.ID})
	}
	runs := make([]Run, 0, len(data.Runs))
	for _, run := range data.Runs {
		if run.Space == space {
			runs = append(runs, run)
		}
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].Created.After(runs[j].Created) })
	for i, run := range runs {
		if i >= 20 {
			break
		}
		scopes = append(scopes, ChatScope{ID: "run:" + run.ID, Kind: "run", Name: run.Intent.Title, Detail: "运行 · " + run.ID})
	}
	return scopes
}

// ResolveChatScope 校验前端回传的作用域，防止越权访问其它工作空间的数据。
func ResolveChatScope(data Data, space, raw string) (ChatScope, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "all" {
		return ChatScope{ID: "all", Kind: "all", Name: "全部工作空间"}, nil
	}
	for _, scope := range BuildChatScopes(data, space) {
		if scope.ID == raw {
			return scope, nil
		}
	}
	return ChatScope{}, errors.New("作用域不存在或已失效，请重新选择")
}

// Prompt 返回注入系统提示词的作用域约束，让模型的查询与工具调用限定在所选范围。
func (s ChatScope) Prompt() string {
	switch s.Kind {
	case "workflow":
		return "当前作用域：工作流「" + s.Name + "」。" + s.Detail + "。" +
			"查询运行记录时只返回该工作流的记录；创建工作项必须使用该工作流。"
	case "environment":
		return "当前作用域：环境「" + s.Name + "」。" + s.Detail + "。" +
			"查询运行记录时只返回该环境的记录；创建工作项必须部署到该环境。"
	case "run":
		return "当前作用域：运行记录「" + s.Name + "」。" + s.Detail + "。" +
			"只查看该运行的节点状态与产物，不得查询其它运行；不允许在该作用域下创建新工作项。"
	default:
		return ""
	}
}

// ChatApprovalMode 决定本次对话是否需要写操作审批。
// 请求可以收紧为 manual；放宽到 full_access 需要全局配置允许或管理员身份。
func ChatApprovalMode(requested, configured, role string) string {
	if requested == "manual" {
		return "manual"
	}
	if configured == "full_access" && requested != "manual" {
		return "full_access"
	}
	if requested == "full_access" && role == "admin" {
		return "full_access"
	}
	return "manual"
}

// 工作流执行模式：与 AI 助手共用一套口径，避免两处规则各说各话。
const (
	RunModeManual     = "manual"      // 逐步审批：每个审批节点都停下来等人
	RunModeFullAccess = "full_access" // 全权执行：审批节点自动放行（生产二次审批除外）
)

// runApprovalRoles 是允许自行选择「全权执行」的管理角色，与前端判断保持一致。
var runApprovalRoles = map[string]bool{"admin": true, "superadmin": true, "owner": true}

// RunApprovalMode 决定本次工作流运行的审批策略。
// 收紧永远允许；放宽到 full_access 需要管理角色，或全局配置已允许。
func RunApprovalMode(requested, configured, role string) string {
	if requested == RunModeManual {
		return RunModeManual
	}
	if requested == RunModeFullAccess {
		if runApprovalRoles[role] || configured == RunModeFullAccess {
			return RunModeFullAccess
		}
		return RunModeManual
	}
	// 未指定时跟随全局配置，默认逐步审批。
	if configured == RunModeFullAccess {
		return RunModeFullAccess
	}
	return RunModeManual
}
