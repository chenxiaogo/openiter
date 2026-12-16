package model

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

var ValidID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

var EnvName = regexp.MustCompile(`^OPENITER_[A-Z0-9_]+$`)

var AgentSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Roles 是通用岗位角色：不再绑定研发职能，任何行业的租户都能直接用。
// 平台级特权由用户类型（platform_admin）决定，superadmin 只给平台租户内的最高权限角色。
var Roles = []string{"superadmin", "owner", "admin", "member", "viewer"}

type User struct {
	Name          string `json:"name"`
	Role          string `json:"role"`
	Space         string `json:"space"`
	Type          string `json:"type,omitempty"`  // 用户类型：platform_admin / enterprise_admin / enterprise_member / consumer
	OrgID         string `json:"orgId,omitempty"` // 所属组织（租户），空表示历史账号或平台管理者
	Password      string `json:"password,omitempty"`
	IsSystemAdmin bool   `json:"isSystemAdmin,omitempty"`
	Active        bool   `json:"active,omitempty"`
	LastLogin     string `json:"lastLogin,omitempty"`
}

const RunWaitingForIssueReview = "waiting_issue_review"

type Start struct {
	Workflow        string `json:"workflow"`
	Environment     string `json:"environment"`
	WorkspaceID     string `json:"workspaceId,omitempty"`
	WorkIssueID     string `json:"workIssueId,omitempty"`
	Intent          Intent `json:"intent"`
	Confirmed       bool   `json:"confirmed"`
	IncludeOptional bool   `json:"includeOptional"`
	// ApprovalMode 是本次运行的审批策略；留空按逐步审批处理。
	ApprovalMode string `json:"approvalMode,omitempty"`
	// ExecutorID 是本次运行统一使用的本机 CLI，覆盖各 Agent 自己的执行器配置。
	ExecutorID string `json:"executorId,omitempty"`
	// PrimaryAgentID 承接蓝图里未绑定 Agent 的节点。
	PrimaryAgentID string `json:"primaryAgentId,omitempty"`
	// AgentBindings 按节点声明的 Agent 变量分配实际 Agent：变量名 -> Agent ID。
	AgentBindings map[string]string `json:"agentBindings,omitempty"`
}

type LocalWorkspaceRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Test     string `json:"test"`
	Revision string `json:"revision,omitempty"`
}

// LocalProject 是登记在平台上的本机研发项目：指向研发机上的 Git 工作树根目录。
// 支持界面登记（服务与项目同机）与 host-agent 上报（远程研发机），
// 不再只依赖服务启动时的 OPENITER_PROJECT_DIR / OPENITER_LOCAL_WORKSPACES。
type LocalProject struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	ProjectDir       string    `json:"projectDir"`
	TestCommand      []string  `json:"testCommand,omitempty"`
	PlaywrightConfig string    `json:"playwrightConfig,omitempty"`
	Aliases          []string  `json:"aliases,omitempty"`
	DeviceID         string    `json:"deviceId,omitempty"`
	OrgID            string    `json:"orgId,omitempty"`
	Space            string    `json:"space,omitempty"`
	Owner            string    `json:"owner,omitempty"`
	Created          time.Time `json:"created"`
	Updated          time.Time `json:"updated"`
}

var AgentCategories = []string{"general", "service", "document", "report", "ops"}
var AgentVisibilities = []string{"private", "org", "public"}
var AgentRuntimes = []string{"eino_v2", "legacy"}
var SkillTypes = []string{"prompt", "tools"}

type AgentSkill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Trigger     string `json:"trigger,omitempty"`
	Type        string `json:"type,omitempty"`
	Content     string `json:"content,omitempty"`
	Enabled     bool   `json:"enabled,omitempty"`
}

type AgentPreset struct {
	Question string `json:"question"`
	Enabled  bool   `json:"enabled,omitempty"`
}

type AgentMemory struct {
	Enabled       bool `json:"enabled,omitempty"`
	SummaryAfter  int  `json:"summaryAfter,omitempty"`
	KeepRecent    int  `json:"keepRecent,omitempty"`
	InjectHistory int  `json:"injectHistory,omitempty"`
	LongTerm      bool `json:"longTerm,omitempty"`
}

// AgentCapability 是业务线下可被 Agent 实现、可被工作流引用的稳定子能力。
type AgentCapability struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type Config struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Kind         string            `json:"kind"`
	Role         string            `json:"role,omitempty"`
	Model        string            `json:"model,omitempty"`
	Executor     string            `json:"executor,omitempty"`
	Prompt       string            `json:"prompt,omitempty"`
	WorkflowIDs  []string          `json:"workflowIds,omitempty"` // Agent 可选关联的执行工作流
	Context      map[string]string `json:"context,omitempty"`
	Tools        []string          `json:"tools,omitempty"`
	Bindings     []string          `json:"bindings,omitempty"`
	Hooks        map[string]string `json:"hooks,omitempty"`
	InputSchema  string            `json:"inputSchema,omitempty"`
	OutputSchema string            `json:"outputSchema,omitempty"`
	Timeout      int               `json:"timeout,omitempty"`
	Retry        int               `json:"retry,omitempty"`
	Stages       []Node            `json:"stages,omitempty"`
	Artifacts    []string          `json:"artifacts,omitempty"`
	Image        string            `json:"image,omitempty"`
	Endpoint     string            `json:"endpoint,omitempty"`
	// LegacyEndpoint 只用于兼容老状态文件：历史版本把 JSON tag 写成了大写 "Endpoint"，
	// 前端按小写读取导致所有执行器都显示「未配置端点」。Normalize 里会把值搬到 Endpoint 并清空。
	LegacyEndpoint string `json:"Endpoint,omitempty"`
	AuthRef        string `json:"authRef,omitempty"`
	Integration    string `json:"integration,omitempty"`
	Job            string `json:"job,omitempty"`
	RollbackJob    string `json:"rollbackJob,omitempty"`
	Target         string `json:"target,omitempty"`
	Baseline       string `json:"baseline,omitempty"`

	Description  string            `json:"description,omitempty"`
	Avatar       string            `json:"avatar,omitempty"`
	Group        string            `json:"group,omitempty"` // 业务线 ID（历史字段名，保持兼容）
	OrgID        string            `json:"orgId,omitempty"` // 归属组织（租户）
	Category     string            `json:"category,omitempty"`
	CLIProfile   bool              `json:"cliProfile,omitempty"`   // 框架目录中的 CLI 能力模板，与阶段工作流框架区分
	Instruction  string            `json:"instruction,omitempty"`  // CLI 能力模板随任务下发的执行指令
	MCPServerIDs []string          `json:"mcpServerIds,omitempty"` // CLI 能力模板下发到项目的 MCP 连接
	Capabilities []AgentCapability `json:"capabilities,omitempty"` // 业务线下的子能力目录
	Tags         []string          `json:"tags,omitempty"`
	Slug         string            `json:"slug,omitempty"`
	Visibility   string            `json:"visibility,omitempty"`
	Runtime      string            `json:"runtime,omitempty"`
	MaxSteps     int               `json:"maxSteps,omitempty"`
	SkillIDs     []string          `json:"skillIds,omitempty"`
	Skills       []AgentSkill      `json:"skills,omitempty"`
	Presets      []AgentPreset     `json:"presets,omitempty"`
	ResourceIDs  []string          `json:"resourceIds,omitempty"`
	Memory       AgentMemory       `json:"memory,omitempty"`
	Version      int               `json:"version,omitempty"`
	PublishedAt  string            `json:"publishedAt,omitempty"`
}

type NodePosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type Node struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Agent    string `json:"agent,omitempty"`
	Group    string `json:"group,omitempty"`
	Category string `json:"category,omitempty"`
	// AgentVariable 声明「这一步由谁负责」的占位名（例如 开发 / 测试）。
	// 工作流只保存步骤与顺序，启动时再把它绑定到具体 Agent；留空时沿用固定 Agent 或子能力匹配。
	AgentVariable string `json:"agentVariable,omitempty"`
	// Executor 只在本次运行的步骤快照上出现：启动时选定的本机 CLI，
	// 覆盖 Agent 自己的执行器配置。工作流定义不保存它。
	Executor    string         `json:"executor,omitempty"`
	Command     string         `json:"command,omitempty"`
	Context     string         `json:"context,omitempty"`
	Integration string         `json:"integration,omitempty"`
	Tool        string         `json:"tool,omitempty"`
	Arguments   map[string]any `json:"arguments,omitempty"`
	Needs       []string       `json:"needs,omitempty"`
	Optional    bool           `json:"optional,omitempty"`
	Position    *NodePosition  `json:"position,omitempty"`
}

type Workflow struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Framework  string `json:"framework"`
	Type       string `json:"type"`
	Nodes      []Node `json:"nodes"`
	SharedTail []Node `json:"sharedTail,omitempty"`
	Enabled    bool   `json:"enabled"`
}

type Intent struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Priority    string `json:"priority"`
	Source      string `json:"source"`
	Evidence    string `json:"evidence"`
	Acceptance  string `json:"acceptance"`
}

type Step struct {
	Node
	Status   string    `json:"status"`
	Attempts int       `json:"attempts"`
	Files    []string  `json:"files,omitempty"`
	Output   string    `json:"output,omitempty"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started,omitempty"`
	Finished time.Time `json:"finished,omitempty"`
}

type Event struct {
	At      time.Time `json:"at"`
	Node    string    `json:"node,omitempty"`
	Message string    `json:"message"`
}

type Decision struct {
	Node     string    `json:"node"`
	Actor    string    `json:"actor"`
	Approved bool      `json:"approved"`
	Reason   string    `json:"reason"`
	At       time.Time `json:"at"`
}

type Run struct {
	ID             string             `json:"id"`
	Workflow       string             `json:"workflow"`
	Owner          string             `json:"owner"`
	Space          string             `json:"space"`
	OrgID          string             `json:"orgId,omitempty"`
	Environment    string             `json:"environment"`
	LocalWorkspace *LocalWorkspaceRef `json:"localWorkspace,omitempty"`
	WorkIssueID    string             `json:"workIssueId,omitempty"`
	// Group 是本次运行归属的业务线：工作流运行取节点 Agent 的业务线，
	// 任务执行运行取任务的业务线。效能洞察据此按业务线筛选/聚合。
	Group  string `json:"group,omitempty"`
	Intent Intent `json:"intent"`
	Status string `json:"status"`
	Mode   string `json:"mode"`
	// ApprovalMode 记录本次运行的审批策略：manual 逐步审批 / full_access 全权执行。
	ApprovalMode string     `json:"approvalMode,omitempty"`
	Steps        []Step     `json:"steps"`
	Events       []Event    `json:"events"`
	Decisions    []Decision `json:"decisions"`
	Created      time.Time  `json:"created"`
	Updated      time.Time  `json:"updated"`
}

type Data struct {
	// BlueprintVersion 记录执行蓝图目录的收敛版本：老状态首次加载时收敛一次
	// （清理「框架×需求/缺陷」批量生成的旧蓝图），之后框架页重建的蓝图不再被动。
	BlueprintVersion int `json:"blueprintVersion,omitempty"`
	// WorkboardSeedVersion 记录工作台示例种子（Playbook/定时任务/小队）注入过几次。
	// 用版本号而不是「集合是否为空」判断，是因为用户可能主动删光示例：
	// 只看长度的话，删空后重启会被重新注入，删除按钮形同虚设。
	WorkboardSeedVersion int `json:"workboardSeedVersion,omitempty"`
	// CapabilitySeedVersion 记录能力中心种子（内置 Skills + MCP 服务目录）注入版本。
	// 与 WorkboardSeedVersion 同理：版本号保证用户删掉内置资产后重启不复活。
	CapabilitySeedVersion int `json:"capabilitySeedVersion,omitempty"`
	// ExecutorCatalogSeedVersion 记录「能力中心 → 执行器」配置卡片补种版本。
	// 老库只有 codebuddy / opencode 两张卡片，新执行器需要一次性补齐，且删掉后不复活。
	ExecutorCatalogSeedVersion int                       `json:"executorCatalogSeedVersion,omitempty"`
	CLIProfileSeedVersion      int                       `json:"cliProfileSeedVersion,omitempty"`
	Configs                    map[string]Config         `json:"configs"`
	Workflows                  map[string]Workflow       `json:"workflows"`
	Runs                       map[string]Run            `json:"runs"`
	Templates                  map[string]Template       `json:"templates,omitempty"`
	Channels                   map[string]Channel        `json:"channels,omitempty"`
	EventRules                 map[string]EventRule      `json:"eventRules,omitempty"`
	Events                     map[string]EventRecord    `json:"events,omitempty"`
	Callbacks                  map[string]CallbackRecord `json:"callbacks,omitempty"`
	Sessions                   map[string]ChatSession    `json:"sessions,omitempty"`
	Messages                   map[string][]ChatMessage  `json:"messages,omitempty"`
	ChatExecutions             map[string]ChatExecution  `json:"chatExecutions,omitempty"`
	Approvals                  map[string]ChatApproval   `json:"approvals,omitempty"`
	Artifacts                  map[string]Artifact       `json:"artifacts,omitempty"`
	DraftPRs                   map[string]DraftPR        `json:"draftPrs,omitempty"`
	Deployments                map[string]Deployment     `json:"deployments,omitempty"`
	Audits                     map[string]Audit          `json:"audits,omitempty"`
	GatePolicies               map[string]GatePolicy     `json:"GatePolicies,omitempty"`
	Quotas                     map[string]Quota          `json:"quotas,omitempty"`
	Workspaces                 map[string]Workspace      `json:"workspaces,omitempty"`
	LocalProjects              map[string]LocalProject   `json:"localProjects,omitempty"`
	Logs                       map[string]ExecutionLog   `json:"logs,omitempty"`
	ToolCalls                  map[string]ToolCallRecord `json:"toolCalls,omitempty"`
	Evidences                  map[string]Evidence       `json:"evidences,omitempty"`
	MergeRequests              map[string]MergeRequest   `json:"mergeRequests,omitempty"`
	MCPServers                 map[string]MCPServer      `json:"mcpServers,omitempty"`
	Permissions                map[string]Permission     `json:"permissions,omitempty"`
	RolePerms                  map[string]RolePermission `json:"rolePerms,omitempty"`
	Roles                      map[string]RoleDef        `json:"roles,omitempty"`
	Usage                      map[string]UsageRecord    `json:"usage,omitempty"`
	Reruns                     map[string]Rerun          `json:"reruns,omitempty"`
	Spaces                     map[string]Space          `json:"spaces,omitempty"`
	Deliveries                 map[string]NotifyDelivery `json:"deliveries,omitempty"`
	LLMProviders               []LLMProvider             `json:"llmProviders,omitempty"`
	LLMModels                  []LLMModel                `json:"llmModels,omitempty"`
	Assistant                  AssistantConfig           `json:"assistant,omitempty"`
	// 账号体系：对外调用令牌 + 用量明细（magpie 口径：令牌管权限与额度，用量管成本与排障）。
	AITokens      []AIToken                   `json:"aiTokens,omitempty"`
	AIUsage       []AIUsageLog                `json:"aiUsage,omitempty"`
	AIRouteGroups []AIRouteGroup              `json:"airRouteGroups,omitempty"`
	RouteSettings AIRouteSettings             `json:"routeSettings,omitempty"`
	Policies      map[string]PermissionPolicy `json:"policies,omitempty"`
	UserProfiles  map[string]User             `json:"userProfiles,omitempty"`
	LocalUsers    map[string]LocalUser        `json:"localUsers,omitempty"`
	Invites       map[string]Invite           `json:"invites,omitempty"`
	KnownDevices  map[string]AgentDevice      `json:"knownDevices,omitempty"`
	ExportQueue   map[string]ConfigDispatch   `json:"exportQueue,omitempty"`
	Organizations map[string]Organization     `json:"organizations,omitempty"`
	OrgMembers    map[string]OrgMember        `json:"orgMembers,omitempty"`
	// 画布试运行的测试集：只服务编排调试，不参与正式运行与审批。
	TrialSets map[string]TrialTestSet `json:"trialSets,omitempty"`
	// 工作看板：Issue 指派给 Agent、评论时间线、Playbook、定时任务与收件箱。
	WorkIssues       map[string]WorkIssue       `json:"workIssues,omitempty"`
	WorkComments     map[string]WorkComment     `json:"workComments,omitempty"`
	WorkSkills       map[string]WorkSkill       `json:"workSkills,omitempty"`
	WorkAutopilots   map[string]WorkAutopilot   `json:"workAutopilots,omitempty"`
	WorkInbox        map[string]WorkInboxItem   `json:"workInbox,omitempty"`
	WorkReviewEvents map[string]WorkReviewEvent `json:"workReviewEvents,omitempty"`
	// 并行工作树：每个 worker 一份独立代码副本，结果以 diff 回传评审。
	WorkWorktrees map[string]WorkWorktree `json:"workWorktrees,omitempty"`
	// 小队与可回放执行日志。
	WorkSquads map[string]WorkSquad  `json:"workSquads,omitempty"`
	WorkRunLog map[string]WorkRunLog `json:"workRunLog,omitempty"`
	// AgentCalls 记录真实调用关系：谁在哪个任务/步骤里调用了哪个 Agent。
	AgentCalls map[string]AgentCall `json:"agentCalls,omitempty"`
	// 渠道建单：外部系统（IM/CI/监控）通过带密钥 webhook 建看板 Issue；
	// WorkIssueDedupe 按「触发器|外部引用」幂等去重。
	WorkChannelTriggers map[string]WorkChannelTrigger `json:"workChannelTriggers,omitempty"`
	WorkIssueDedupe     map[string]string             `json:"workIssueDedupe,omitempty"`
	// Orca 能力：自动化、产物、Design Mode 元素、分屏布局、diff 行内批注。
	WorkAutomations    map[string]WorkAutomation    `json:"workAutomations,omitempty"`
	WorkAutomationRuns map[string]WorkAutomationRun `json:"workAutomationRuns,omitempty"`
	WorkArtifacts      map[string]WorkArtifact      `json:"workArtifacts,omitempty"`
	WorkElements       map[string]WorkElement       `json:"workElements,omitempty"`
	WorkLayouts        map[string]WorkLayout        `json:"workLayouts,omitempty"`
	WorkReviewComments map[string]WorkReviewComment `json:"workReviewComments,omitempty"`
}

// WorkChannelTrigger 描述「外部渠道 → 看板 Issue」的接入规则（对齐 Multica channel triggers）。
type WorkChannelTrigger struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Source 渠道来源标识：dingtalk / feishu / jenkins / webhook / monitoring …
	Source string `json:"source,omitempty"`
	// Key 是 URL 里的建单密钥；创建时随机生成，可重置。
	Key string `json:"key,omitempty"`
	// DefaultAssignee 非空时建单后自动指派（仍停在 triage 等确认）。
	DefaultAssignee string `json:"defaultAssignee,omitempty"`
	// DefaultLabels 是每单预置的标签，便于按渠道过滤。
	DefaultLabels []string `json:"defaultLabels,omitempty"`
	// AutoDispatch 为 true 且配置了 DefaultAssignee 时，建单即自动派发执行。
	AutoDispatch bool `json:"autoDispatch,omitempty"`
	// NotifyChannelID 显式绑定的回推通知渠道ID；为空时回退到按 source/type 匹配。
	NotifyChannelID string    `json:"notifyChannelId,omitempty"`
	Enabled         bool      `json:"enabled"`
	LastEvent       string    `json:"lastEvent,omitempty"`
	Events          int       `json:"events,omitempty"`
	Owner           string    `json:"owner"`
	Space           string    `json:"space"`
	OrgID           string    `json:"orgId,omitempty"`
	Created         time.Time `json:"created"`
	Updated         time.Time `json:"updated"`
}

func (d *Data) Normalize() {
	if d.Configs == nil {
		d.Configs = map[string]Config{}
	}
	if d.Workflows == nil {
		d.Workflows = map[string]Workflow{}
	}
	if d.Runs == nil {
		d.Runs = map[string]Run{}
	}
	if d.Templates == nil {
		d.Templates = map[string]Template{}
	}
	if d.Channels == nil {
		d.Channels = map[string]Channel{}
	}
	if d.EventRules == nil {
		d.EventRules = map[string]EventRule{}
	}
	if d.Events == nil {
		d.Events = map[string]EventRecord{}
	}
	if d.Callbacks == nil {
		d.Callbacks = map[string]CallbackRecord{}
	}
	if d.Sessions == nil {
		d.Sessions = map[string]ChatSession{}
	}
	if d.Messages == nil {
		d.Messages = map[string][]ChatMessage{}
	}
	if d.ChatExecutions == nil {
		d.ChatExecutions = map[string]ChatExecution{}
	}
	if d.Approvals == nil {
		d.Approvals = map[string]ChatApproval{}
	}
	if d.Artifacts == nil {
		d.Artifacts = map[string]Artifact{}
	}
	if d.DraftPRs == nil {
		d.DraftPRs = map[string]DraftPR{}
	}
	if d.Deployments == nil {
		d.Deployments = map[string]Deployment{}
	}
	if d.Audits == nil {
		d.Audits = map[string]Audit{}
	}
	if d.GatePolicies == nil {
		d.GatePolicies = map[string]GatePolicy{}
	}
	if d.Quotas == nil {
		d.Quotas = map[string]Quota{}
	}
	if d.Workspaces == nil {
		d.Workspaces = map[string]Workspace{}
	}
	if d.LocalProjects == nil {
		d.LocalProjects = map[string]LocalProject{}
	}
	if d.Logs == nil {
		d.Logs = map[string]ExecutionLog{}
	}
	if d.ToolCalls == nil {
		d.ToolCalls = map[string]ToolCallRecord{}
	}
	if d.Evidences == nil {
		d.Evidences = map[string]Evidence{}
	}
	if d.MergeRequests == nil {
		d.MergeRequests = map[string]MergeRequest{}
	}
	if d.MCPServers == nil {
		d.MCPServers = map[string]MCPServer{}
	}
	if d.Permissions == nil {
		d.Permissions = map[string]Permission{}
	}
	if d.RolePerms == nil {
		d.RolePerms = map[string]RolePermission{}
	}
	if d.Usage == nil {
		d.Usage = map[string]UsageRecord{}
	}
	if d.Reruns == nil {
		d.Reruns = map[string]Rerun{}
	}
	if d.Spaces == nil {
		d.Spaces = map[string]Space{}
	}
	if d.Deliveries == nil {
		d.Deliveries = map[string]NotifyDelivery{}
	}
	if d.Policies == nil {
		d.Policies = map[string]PermissionPolicy{}
	}
	if d.UserProfiles == nil {
		d.UserProfiles = map[string]User{}
	}
	if d.KnownDevices == nil {
		d.KnownDevices = map[string]AgentDevice{}
	}
	if d.ExportQueue == nil {
		d.ExportQueue = map[string]ConfigDispatch{}
	}
	if d.TrialSets == nil {
		d.TrialSets = map[string]TrialTestSet{}
	}
	if d.WorkIssues == nil {
		d.WorkIssues = map[string]WorkIssue{}
	}
	if d.WorkComments == nil {
		d.WorkComments = map[string]WorkComment{}
	}
	if d.WorkSkills == nil {
		d.WorkSkills = map[string]WorkSkill{}
	}
	if d.WorkAutopilots == nil {
		d.WorkAutopilots = map[string]WorkAutopilot{}
	}
	if d.WorkInbox == nil {
		d.WorkInbox = map[string]WorkInboxItem{}
	}
	if d.WorkReviewEvents == nil {
		d.WorkReviewEvents = map[string]WorkReviewEvent{}
	}
	if d.WorkWorktrees == nil {
		d.WorkWorktrees = map[string]WorkWorktree{}
	}
	if d.WorkSquads == nil {
		d.WorkSquads = map[string]WorkSquad{}
	}
	if d.WorkRunLog == nil {
		d.WorkRunLog = map[string]WorkRunLog{}
	}
	if d.AgentCalls == nil {
		d.AgentCalls = map[string]AgentCall{}
	}
	if d.WorkAutomations == nil {
		d.WorkAutomations = map[string]WorkAutomation{}
	}
	if d.WorkAutomationRuns == nil {
		d.WorkAutomationRuns = map[string]WorkAutomationRun{}
	}
	if d.WorkArtifacts == nil {
		d.WorkArtifacts = map[string]WorkArtifact{}
	}
	if d.WorkElements == nil {
		d.WorkElements = map[string]WorkElement{}
	}
	if d.WorkLayouts == nil {
		d.WorkLayouts = map[string]WorkLayout{}
	}
	if d.WorkReviewComments == nil {
		d.WorkReviewComments = map[string]WorkReviewComment{}
	}
	// 渠道建单：老库加载时补齐 map，避免首次写入前的 nil map panic。
	if d.WorkChannelTriggers == nil {
		d.WorkChannelTriggers = map[string]WorkChannelTrigger{}
	}
	if d.WorkIssueDedupe == nil {
		d.WorkIssueDedupe = map[string]string{}
	}
	// 路由组设置是新增能力：老库补齐默认值，不影响既有模型绑定。
	d.RouteSettings.Normalize()
	// 组织（租户）基线：空库补演示组织与成员，老库只补齐结构不覆盖已有内容。
	if len(d.Organizations) == 0 {
		d.Organizations, d.OrgMembers = SeedOrganizations()
	}
	if d.OrgMembers == nil {
		d.OrgMembers = map[string]OrgMember{}
	}
	if d.LocalUsers == nil {
		d.LocalUsers = map[string]LocalUser{}
	}
	if d.Invites == nil {
		d.Invites = map[string]Invite{}
	}
	NormalizeOrganizations(d)
	if len(d.GatePolicies) == 0 {
		for _, policy := range GatePolicies() {
			d.GatePolicies[policy.ID] = policy
		}
	}
	if len(d.Quotas) == 0 {
		d.Quotas["研发体验空间"] = Quota{Space: "研发体验空间", RunnerMinutes: 600, ModelTokens: 2000000, Concurrency: 3}
		d.Quotas["事件空间"] = Quota{Space: "事件空间", RunnerMinutes: 600, ModelTokens: 2000000, Concurrency: 3}
	}
	if len(d.Workspaces) == 0 {
		d.Workspaces["org"] = Workspace{ID: "org", Name: "研发组织", Level: "组织", Shared: true}
		d.Workspaces["dept"] = Workspace{ID: "dept", Name: "运营平台部", Parent: "org", Level: "部门"}
		d.Workspaces["project"] = Workspace{ID: "project", Name: "默认项目", Parent: "dept", Level: "项目"}
	}
	// 权限目录幂等回填：老数据只有 code/name=code，补齐中文名与模块分组。
	for _, permission := range AllPermissions() {
		saved, exists := d.Permissions[permission.Code]
		if !exists {
			d.Permissions[permission.Code] = permission
			continue
		}
		if saved.Name == "" || saved.Name == saved.Code {
			saved.Name = permission.Name
		}
		if saved.Group == "" {
			saved.Group = permission.Group
		}
		d.Permissions[permission.Code] = saved
	}
	if len(d.RolePerms) == 0 {
		for _, rolePerm := range DefaultRolePermissions() {
			d.RolePerms[rolePerm.Role] = rolePerm
		}
	}
	NormalizeRoles(d)
	if len(d.Spaces) == 0 {
		d.Spaces["org"] = Space{ID: "org", Name: "研发组织", Level: "组织", Shared: true}
		d.Spaces["dept"] = Space{ID: "dept", Name: "运营平台部", Parent: "org", Level: "部门"}
		d.Spaces["project"] = Space{ID: "project", Name: "默认项目", Parent: "dept", Level: "项目"}
	}
	if len(d.Templates) == 0 && len(d.Workflows) > 0 {
		created := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
		catalog := []struct{ id, name, category, desc, workflow string }{
			{"requirement-kit", "需求转三件套", "需求", "从需求到方案、任务与人工评审", "openspec-requirement"},
			{"bug-fix", "缺陷定位修复", "缺陷", "取证、根因、修复、验证与归档", "openspec-bug"},
			{"api-regression", "接口回归", "测试", "自动化测试链路，含分析与报告归档", "automation-test"},
			{"release-e2e", "发布 + E2E", "发布", "含门禁、发布、发布后测试与回滚", "openspec-requirement"},
		}
		for _, item := range catalog {
			flow, exists := d.Workflows[item.workflow]
			if !exists {
				continue
			}
			d.Templates[item.id] = Template{ID: item.id, Name: item.name, Category: item.category, Description: item.desc, WorkflowID: flow.ID, Nodes: flow.Nodes, Created: created}
		}
	}
	if d.BlueprintVersion < 2 {
		convergeBlueprints(d)
	}
	if d.BlueprintVersion < blueprintVersionCurrent {
		migrateArchitectureHandoff(d)
		d.BlueprintVersion = blueprintVersionCurrent
	}
	removeDemoChatSessions(d)
	publishDemoAgents(d)
	migrateExecutorRoles(d)
}

// migrateExecutorRoles 修两处历史遗留（幂等，每次 Normalize 都跑）：
//  1. 老状态文件把端点序列化成大写 "Endpoint"，反序列化后落进 LegacyEndpoint，
//     前端按小写 endpoint 读取会一律显示「未配置端点」，这里搬回 Endpoint。
//  2. Playwright 是平台内置执行器（本机插件进程直接跑），老库里的 Role=container
//     + 空端点会一直提示「缺端点」，统一改成 builtin 并清掉端点引用。
func migrateExecutorRoles(d *Data) {
	for id, config := range d.Configs {
		if config.LegacyEndpoint != "" {
			if config.Endpoint == "" {
				config.Endpoint = config.LegacyEndpoint
			}
			config.LegacyEndpoint = ""
		}
		if config.Kind == "executor" && id == "playwright" {
			config.Role = ExecutorRoleBuiltin
			config.Endpoint, config.AuthRef = "", ""
		}
		// 本机 CLI 执行器：ID 命中目录且没有配置远程端点时，Role 统一收敛成 cli，
		// 让能力中心卡片与聊天输入框下拉一致（不再误报「缺端点」）。
		// 已经显式配置了 OPENITER_ENDPOINT_* 的历史远程部署保持 container，不破坏既有链路。
		if config.Kind == "executor" && config.Endpoint == "" {
			if _, ok := LookupCLIExecutor(id); ok {
				config.Role = ExecutorRoleCLI
				config.AuthRef = ""
			}
		}
		if config.Kind == "executor" && config.Role == "" {
			config.Role = "container"
		}
		d.Configs[id] = config
	}
}

// demoAgentIDs 是历史版本内置的纯演示群聊成员。
// 它们不属于任何业务线的真实子能力，加载时统一清理，避免混进 Agent 列表。
var demoAgentIDs = []string{"doubao", "qianwen", "codex"}

// publishDemoAgents 清理历史演示 Agent 与其残留会话。
// 早期版本会注入豆包/千问/Codex 并标记为已发布，仅为验证可见性；
// 现在业务线 Agent 由真实子能力目录提供，这些演示成员改为幂等移除。
func publishDemoAgents(d *Data) {
	for _, id := range demoAgentIDs {
		config, exists := d.Configs[id]
		if !exists {
			continue
		}
		// 只清理仍是内置形态的演示成员；用户改过的保留。
		if config.Kind == "agent" && config.Role == "general" && config.Group == "" {
			delete(d.Configs, id)
		}
	}
	// 群聊成员里若残留演示 ID，一并剔除，避免出现「幽灵成员」。
	for id, session := range d.Sessions {
		if len(session.Members) == 0 {
			continue
		}
		members := make([]string, 0, len(session.Members))
		for _, member := range session.Members {
			if !slices.Contains(demoAgentIDs, member) {
				members = append(members, member)
			}
		}
		if len(members) != len(session.Members) {
			session.Members = members
			d.Sessions[id] = session
		}
	}
}

func (r *Run) Record(node, message string) {
	r.Updated = time.Now().UTC()
	r.Events = append(r.Events, Event{r.Updated, node, message})
}

// AgentGroup 返回 Agent 实际归属的业务线；历史数据为空时默认研发交付。
func AgentGroup(config Config) string {
	if config.Group != "" {
		return config.Group
	}
	return "delivery"
}

// 内置业务线展示名与前端目录保持一致；业务线尚未落库时，提示与事件仍能显示中文名。
var agentLineNames = map[string]string{
	"delivery": "研发交付",
	"ai-drama": "AI 短剧创作",
	"commerce": "电商运营",
}

// AgentLineName 返回业务线展示名；未知 ID 原样返回。
func AgentLineName(id string) string {
	if name, exists := agentLineNames[id]; exists {
		return name
	}
	return id
}

// AgentCategory 返回 Agent 实际承担的子能力；历史数据只有 role 时按角色兜底。
func AgentCategory(config Config) string {
	if config.Category != "" {
		return config.Category
	}
	if mapped, exists := agentRoleCategories[config.Role]; exists {
		return mapped
	}
	return "general"
}

var agentRoleCategories = map[string]string{
	"analyst":      "requirement",
	"coder":        "coding",
	"developer":    "coding",
	"tester":       "testing",
	"qa":           "testing",
	"investigator": "defect",
	"ops":          "release",
	"release":      "release",
}

// ResolveNodeAgent 将能力绑定解析为具体 Agent：显式 Agent 优先，其次按业务线/子能力选择。
// 返回值会补齐 Group/Category，便于运行记录回溯到稳定的能力口径。
func ResolveNodeAgent(node Node, configs map[string]Config) (Node, error) {
	if node.Kind != "agent" {
		return node, nil
	}
	if agent, exists := configs[node.Agent]; exists && agent.Kind == "agent" {
		node.Group = AgentGroup(agent)
		node.Category = AgentCategory(agent)
		return node, nil
	}
	if node.Group == "" && node.Category == "" {
		return node, fmt.Errorf("缺少有效 Agent 或子能力")
	}
	ids := make([]string, 0)
	for id, config := range configs {
		if config.Kind != "agent" {
			continue
		}
		if node.Group != "" && AgentGroup(config) != node.Group {
			continue
		}
		if node.Category != "" && AgentCategory(config) != node.Category {
			continue
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return node, fmt.Errorf("业务线/子能力下没有可用 Agent")
	}
	sort.Strings(ids)
	for _, id := range ids {
		if configs[id].Version > 0 {
			node.Agent = id
			return node, nil
		}
	}
	node.Agent = ids[0]
	return node, nil
}

// ResolveNodes 批量解析运行步骤，确保进入执行引擎的每个 Agent 节点都有具体 Agent ID。
func ResolveNodes(nodes []Node, configs map[string]Config) ([]Node, error) {
	resolved := make([]Node, 0, len(nodes))
	for _, node := range nodes {
		item, err := ResolveNodeAgent(node, configs)
		if err != nil {
			return nil, fmt.Errorf("节点 %s：%w", node.Name, err)
		}
		resolved = append(resolved, item)
	}
	return resolved, nil
}

func ValidateNodes(nodes []Node, configs map[string]Config) error {
	if len(nodes) == 0 || len(nodes) > 40 {
		return fmt.Errorf("工作流须包含 1 至 40 个节点")
	}
	byID := make(map[string]Node)
	for _, node := range nodes {
		if !ValidID.MatchString(node.ID) || strings.TrimSpace(node.Name) == "" || byID[node.ID].ID != "" {
			return fmt.Errorf("存在无效或重复节点 %q", node.ID)
		}
		switch node.Kind {
		case "agent":
			if _, err := ResolveNodeAgent(node, configs); err != nil {
				return fmt.Errorf("节点 %s：%v", node.Name, err)
			}
		case "approval", "gate", "deploy", "post-test", "archive":
		case "mcp":
			if strings.TrimSpace(node.Integration) == "" || strings.TrimSpace(node.Tool) == "" || len(node.Tool) > 160 {
				return fmt.Errorf("MCP 节点 %s 缺少连接或工具名", node.Name)
			}
		default:
			return fmt.Errorf("节点类型无效 %q", node.Kind)
		}
		if p := node.Position; p != nil && (p.X < 0 || p.X > 6000 || p.Y < 0 || p.Y > 6000) {
			return fmt.Errorf("节点 %s 的画布坐标超出范围", node.Name)
		}
		byID[node.ID] = node
	}
	for _, node := range nodes {
		if node.Kind != "mcp" {
			continue
		}
		hasApproval := slices.ContainsFunc(node.Needs, func(parent string) bool { return byID[parent].Kind == "approval" })
		if !hasApproval {
			return fmt.Errorf("MCP 节点 %s 前必须设置人工审批", node.Name)
		}
	}
	visited := make(map[string]bool)
	active := make(map[string]bool)
	var visit func(string) error
	visit = func(id string) error {
		if active[id] {
			return fmt.Errorf("节点 %s 形成循环依赖", id)
		}
		if visited[id] {
			return nil
		}
		node, exists := byID[id]
		if !exists {
			return fmt.Errorf("依赖节点 %s 不存在", id)
		}
		active[id] = true
		for _, parent := range node.Needs {
			if err := visit(parent); err != nil {
				return err
			}
		}
		delete(active, id)
		visited[id] = true
		return nil
	}
	for id := range byID {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

const (
	FeatureDeliveryWorkflow = "openspec-requirement"
	LocalDevelopment        = "local-development"
	LocalCodeCommand        = "local:code"
	LocalTestCommand        = "local:test"
)

// ExecutorRoleBuiltin 标记「平台内置执行器」：由平台插件进程在本机直接运行，
// 不依赖 HTTP 端点与凭证（目前只有 Playwright 测试执行器属于这一类）。
const ExecutorRoleBuiltin = "builtin"

// IsBuiltinExecutor 判断执行器是否为平台内置：Role 为空但 ID 命中内置目录时也视为内置，
// 兼容老状态文件里 Role=container 且带空端点的历史记录。
func IsBuiltinExecutor(config Config) bool {
	if config.Kind != "executor" {
		return false
	}
	return config.Role == ExecutorRoleBuiltin
}

func MakeWorkflow(framework Config, kind string) Workflow {
	if framework.ID == LocalDevelopment {
		return Workflow{ID: LocalDevelopment + "-" + kind, Name: "本地研发验证", Framework: framework.ID, Type: kind, Enabled: true, Nodes: []Node{
			{ID: "code", Name: "OpenCode 实现", Kind: "agent", Agent: "coder", Command: LocalCodeCommand},
			{ID: "test", Name: "自动化测试", Kind: "agent", Agent: "tester", Command: LocalTestCommand, Needs: []string{"code"}},
			{ID: "archive", Name: "归档交付结果", Kind: "archive", Needs: []string{"test"}},
		}}
	}
	name := "功能交付"
	agent := "analyst"
	if kind == "bug" {
		name, agent = "缺陷修复", "investigator"
	}
	if framework.ID == "grill-me" {
		nodes := append([]Node(nil), framework.Stages...)
		var dependencies []string
		for _, node := range nodes {
			dependencies = append(dependencies, node.ID)
		}
		nodes = append(nodes, Node{ID: "archive", Name: "归档复盘", Kind: "archive", Needs: dependencies})
		return Workflow{ID: framework.ID + "-" + kind, Name: "复盘与报告", Framework: framework.ID, Type: kind, Nodes: nodes}
	}
	nodes := []Node{{ID: "understand", Name: "理解与取证", Kind: "agent", Agent: agent}}
	for _, stage := range framework.Stages {
		if stage.Kind == "archive" {
			continue
		}
		if stage.ID == "apply" || stage.ID == "implement" {
			nodes = append(nodes, Node{ID: "g1", Name: "G1 · 方案评审", Kind: "approval"})
		}
		nodes = append(nodes, stage)
	}
	if !slices.ContainsFunc(nodes, func(n Node) bool { return n.ID == "g1" }) {
		nodes = append(nodes, Node{ID: "g1", Name: "G1 · 方案评审", Kind: "approval"})
	}
	tail := []Node{
		{ID: "precheck", Name: "预检门禁", Kind: "gate"},
		{ID: "g2", Name: "G2 · 功能验收", Kind: "approval"},
		{ID: "cr", Name: "CR · 代码评审", Kind: "approval"},
		{ID: "deploy", Name: "发布", Kind: "deploy"},
		{ID: "post-test", Name: "发布后验证", Kind: "post-test"},
		{ID: "archive", Name: "报告归档", Kind: "archive"},
	}
	all := append(append([]Node(nil), nodes...), tail...)
	for i := 1; i < len(all); i++ {
		all[i].Needs = []string{all[i-1].ID}
	}
	id := framework.ID + "-" + kind
	if id == FeatureDeliveryWorkflow {
		all, _ = addArchitectureHandoff(all)
	}
	return Workflow{ID: id, Name: name, Framework: framework.ID, Type: kind, Nodes: all, SharedTail: tail, Enabled: true}
}

func migrateArchitectureHandoff(d *Data) {
	addArchitectureCapability(d)
	flow, exists := d.Workflows[FeatureDeliveryWorkflow]
	if !exists || flow.Framework != "openspec" || flow.Type != "requirement" {
		return
	}
	if nodes, changed := addArchitectureHandoff(flow.Nodes); changed {
		flow.Nodes = nodes
		d.Workflows[FeatureDeliveryWorkflow] = flow
	}
	for _, id := range []string{"requirement-kit", "release-e2e"} {
		if template, exists := d.Templates[id]; exists && template.WorkflowID == FeatureDeliveryWorkflow {
			template.Nodes, _ = addArchitectureHandoff(template.Nodes)
			d.Templates[id] = template
		}
	}
	if _, exists := d.Configs["architect"]; !exists && slices.ContainsFunc(flow.Nodes, func(node Node) bool { return node.Agent == "architect" }) {
		d.Configs["architect"] = architectureAgent()
	}
}

func addArchitectureHandoff(nodes []Node) ([]Node, bool) {
	if slices.ContainsFunc(nodes, func(node Node) bool {
		return node.ID == "architecture" || node.Agent == "architect" || node.Category == "architecture"
	}) {
		return nodes, false
	}
	index := slices.IndexFunc(nodes, func(node Node) bool {
		return node.ID == "propose" && node.Kind == "agent" && node.Agent == "analyst" && node.Command == "/opsx:propose"
	})
	if index < 0 {
		return nodes, false
	}
	nodes = slices.Clone(nodes)
	architecture := Node{ID: "architecture", Name: "技术方案设计", Kind: "agent", Agent: "architect", Needs: nodes[index].Needs}
	nodes[index].Needs = []string{architecture.ID}
	return slices.Insert(nodes, index, architecture), true
}

// MakeAutomationTestWorkflow 内置「自动化测试」蓝图：测试分析 → 自动化执行 → 报告归档。
// 独立于需求/缺陷交付链路，专跑 tester（Playwright）验证并归档测试报告。
func MakeAutomationTestWorkflow() Workflow {
	return Workflow{ID: "automation-test", Name: "自动化测试", Type: "test", Enabled: true, Nodes: []Node{
		{ID: "scope", Name: "测试分析", Kind: "agent", Agent: "analyst"},
		{ID: "run", Name: "自动化测试", Kind: "agent", Agent: "tester", Needs: []string{"scope"}},
		{ID: "archive", Name: "报告归档", Kind: "archive", Needs: []string{"run"}},
	}}
}

// BlueprintWorkflows 内置执行蓝图收敛为三条主线：功能交付、缺陷修复、自动化测试。
// 历史版本按「框架 × 需求/缺陷」批量生成 8 条蓝图，看板噪音过大，只保留这三条。
func BlueprintWorkflows(configs map[string]Config) []Workflow {
	var flows []Workflow
	if openspec, ok := configs["openspec"]; ok && openspec.Kind == "framework" {
		for _, kind := range []string{"requirement", "bug"} {
			flows = append(flows, MakeWorkflow(openspec, kind))
		}
	}
	return append(flows, MakeAutomationTestWorkflow())
}

// blueprintVersionCurrent 是执行蓝图目录的当前收敛版本：版本号低于它时在 Normalize 里收敛一次。
// v2 再次清理旧版已迁移过、但之后由旧 Seed 逻辑重新生成的多框架蓝图。
// v3 将技术方案设计接入存量的功能交付蓝图。
const blueprintVersionCurrent = 3

// convergeBlueprints 把旧状态文件里的执行蓝图收敛成三条内置主线（幂等）。
// 以「还存在旧生成的 <框架>-requirement / <框架>-bug 蓝图」为触发条件，只收敛一次：
// 补齐缺失的内置蓝图 → 清理旧生成蓝图 → 引用被清理蓝图的事件规则按类型回接、
// 内置模板回接到保留蓝图。收敛后版本号推进，框架页重建的蓝图不会再被动。
func convergeBlueprints(d *Data) {
	builtins := BlueprintWorkflows(d.Configs)
	keep := map[string]bool{}
	for _, flow := range builtins {
		keep[flow.ID] = true
	}
	frameworks := map[string]bool{}
	for _, config := range d.Configs {
		if config.Kind == "framework" {
			frameworks[config.ID] = true
		}
	}
	legacy := map[string]Workflow{}
	for framework := range frameworks {
		for _, kind := range []string{"requirement", "bug"} {
			id := framework + "-" + kind
			flow, exists := d.Workflows[id]
			if exists && !keep[id] && flow.Framework == framework {
				legacy[id] = flow
			}
		}
	}
	if len(legacy) == 0 {
		return
	}
	for _, flow := range builtins {
		if _, exists := d.Workflows[flow.ID]; !exists {
			d.Workflows[flow.ID] = flow
		}
	}
	retarget := map[string]string{}
	for id, flow := range legacy {
		delete(d.Workflows, id)
		if target, ok := map[string]string{"requirement": "openspec-requirement", "bug": "openspec-bug"}[flow.Type]; ok && keep[target] {
			retarget[id] = target
		}
	}
	for ruleID, rule := range d.EventRules {
		if target, ok := retarget[rule.WorkflowID]; ok {
			rule.WorkflowID = target
			d.EventRules[ruleID] = rule
		}
	}
	for id, target := range map[string]string{
		"requirement-kit": "openspec-requirement",
		"bug-fix":         "openspec-bug",
		"api-regression":  "automation-test",
		"release-e2e":     "openspec-requirement",
	} {
		template, exists := d.Templates[id]
		if !exists || keep[template.WorkflowID] {
			continue
		}
		if _, ok := d.Workflows[target]; ok {
			template.WorkflowID = target
			d.Templates[id] = template
		}
	}
}

func architectureAgent() Config {
	return Config{
		ID: "architect", Name: "技术架构师", Kind: "agent", Role: "architect", Group: "delivery", Category: "architecture", Executor: "model",
		Prompt:       "阅读任务描述及上游需求理解结果。逐项对应业务目标和验收标准，给出系统边界、接口与数据变更、实施顺序、风险和验证计划。列出需要业务确认的假设和范围外事项。保留任务评论中的评审意见，说明方案如何回应。",
		OutputSchema: "Markdown 技术方案", Timeout: 120, Retry: 1,
	}
}

// cliProfileSeedVersionCurrent 是 CLI 能力模板种子的版本号。
// v1 只有 Go / PHP / 自动化测试三个语言类起步模板，实用性低；
// v2 换成按研发场景组织的开箱模板，对齐平台三条主线（功能交付 / 缺陷修复 / 自动化测试）。
const cliProfileSeedVersionCurrent = 2

// obsoleteCLIProfileIDs 是 v1 注入的语言类起步模板，v2 升级时清理。
// 按 ID 精确清理，用户自建的同名模板（不同 ID）不受影响；
// 被任务引用的模板保留，避免历史任务的 ProfileID 断链。
var obsoleteCLIProfileIDs = []string{"profile-golang", "profile-php", "profile-automation-test"}

// builtinCLIProfiles 是一批按研发高频场景组织的 CLI 能力模板。
// 只绑定内置且默认启用的 Skills，不绑定 MCP：内置 MCP 默认停用，
// 模板绑定未启用的 MCP 会在下发时报错（见 service.installSelectedCLICapabilities）。
func builtinCLIProfiles() []Config {
	return []Config{
		{
			ID: "tpl-feature-delivery", Name: "功能开发交付", Kind: "framework", CLIProfile: true,
			Category: "研发交付", Description: "从需求到可交付代码：影响分析 → 方案设计 → 编码 → 自测。",
			Instruction: "先复述需求与验收标准，列出受影响模块与兼容风险；再做最小必要改动，不改无关代码；每处改动补上对应测试，实际运行后报告命令与结果，未执行的测试不得声称通过；最后给出变更摘要与回滚要点。",
			SkillIDs:    []string{"change-impact", "api-design", "test-case-design", "code-review"},
		},
		{
			ID: "tpl-bugfix", Name: "缺陷定位与修复", Kind: "framework", CLIProfile: true,
			Category: "缺陷修复", Description: "先确认现象与根因，再做最小修复并补回归用例。",
			Instruction: "严格按四步走：1) 确认复现步骤、报错与环境；2) 沿数据流定位第一个根因，不猜多个；3) 只改根因相关代码；4) 补一个能复现该缺陷的回归用例并实际运行。没确认根因前不改代码，也不声称测试通过。",
			SkillIDs:    []string{"bug-diagnosis", "test-case-design", "code-review"},
		},
		{
			ID: "tpl-automation-test", Name: "自动化测试", Kind: "framework", CLIProfile: true,
			Category: "测试", Description: "围绕验收标准设计并执行自动化测试，报告真实结果。",
			Instruction: "先读取验收标准与现有测试，按正常路径、边界值、异常与并发补齐用例；复用项目现有测试框架，实际运行并报告命令、通过率与失败证据，不得把未执行的测试描述为通过。",
			SkillIDs:    []string{"test-case-design"},
		},
		{
			ID: "tpl-code-review", Name: "代码评审", Kind: "framework", CLIProfile: true,
			Category: "代码质量", Description: "按正确性、可读性、测试与风险评审变更，输出阻塞项与建议项。",
			Instruction: "先弄清变更目标与影响面，再逐项检查边界条件、错误处理、并发与幂等、权限与敏感信息、测试覆盖与回滚方案。输出必须指出文件与行号，区分阻塞项和建议项，不明确的地方直接提问而不是假设。",
			SkillIDs:    []string{"code-review", "change-impact"},
		},
		{
			ID: "tpl-release", Name: "发布上线", Kind: "framework", CLIProfile: true,
			Category: "发布运维", Description: "发布前把变更、回滚与观测点想清楚，再产出发布通知。",
			Instruction: "发布前先列变更清单与回滚方案（版本、命令、执行人），明确发布后需观察的指标与异常联系人；没有回滚方案不允许执行生产发布。完成后产出面向业务方的发布说明，用业务语言描述影响范围。",
			SkillIDs:    []string{"release-checklist", "release-notice"},
		},
		{
			ID: "tpl-incident-review", Name: "故障复盘", Kind: "framework", CLIProfile: true,
			Category: "运维响应", Description: "告警研判后输出时间线、根因、影响与可落地的改进项。",
			Instruction: "收到告警先确认影响范围、紧急度与可恢复性，给出止损顺序；恢复后按时间线复盘，区分直接原因与系统性原因，改进项必须有负责人和截止时间，不停留在「加强监控」这类空话。",
			SkillIDs:    []string{"alert-triage", "postmortem"},
		},
		{
			ID: "tpl-data-analysis", Name: "数据分析", Kind: "framework", CLIProfile: true,
			Category: "数据分析", Description: "把业务问题翻译成可审查的 SQL，并整理成结论与建议。",
			Instruction: "写 SQL 前先确认指标口径、时间范围与过滤条件，优先只读查询并限制返回行数；给出 SQL、口径说明与结果解读；汇总指标时先给结论再列关键变化，区分相关性与因果性并标注数据缺口。",
			SkillIDs:    []string{"sql-assistant", "insight-summary"},
		},
		{
			ID: "tpl-weekly-report", Name: "周报生成", Kind: "framework", CLIProfile: true,
			Category: "协作沟通", Description: "把运行与交付数据整理成管理层可读的周报与会议纪要。",
			Instruction: "周报控制在一页内，包含本周完成、关键指标、风险与阻塞、下周计划，数字必须来自实际记录，不编造；会议纪要只输出决策、待办（负责人/时间）与风险，不逐字记录。",
			SkillIDs:    []string{"weekly-report", "meeting-notes"},
		},
	}
}

// SeedCLIProfiles 为新库与存量库补齐一批开箱即用的 CLI 能力模板。
// 版本号保证用户主动删除模板后重启不会重新出现。
func SeedCLIProfiles(data *Data) bool {
	if data.CLIProfileSeedVersion >= cliProfileSeedVersionCurrent {
		return false
	}
	if data.Configs == nil {
		data.Configs = map[string]Config{}
	}
	// 从 v1 升级：清理无用的语言类起步模板。被任务引用的保留，避免历史任务 ProfileID 断链。
	if data.CLIProfileSeedVersion < 2 {
		referenced := map[string]bool{}
		for _, issue := range data.WorkIssues {
			if issue.ProfileID != "" {
				referenced[issue.ProfileID] = true
			}
		}
		for _, id := range obsoleteCLIProfileIDs {
			if profile, ok := data.Configs[id]; ok && profile.CLIProfile && !referenced[id] {
				delete(data.Configs, id)
			}
		}
	}
	// 同 ID 已有内容（用户自建或改过）原样保留，只补缺失的。
	for _, profile := range builtinCLIProfiles() {
		if _, exists := data.Configs[profile.ID]; !exists {
			data.Configs[profile.ID] = profile
		}
	}
	data.CLIProfileSeedVersion = cliProfileSeedVersionCurrent
	return true
}

func Seed() Data {
	data := Data{Configs: map[string]Config{}, Workflows: map[string]Workflow{}, Runs: map[string]Run{}}
	add := func(c Config) { data.Configs[c.ID] = c }
	add(Config{ID: "analyst", Name: "需求理解", Kind: "agent", Role: "analyst", Executor: "model", Prompt: "梳理需求、边界及验收标准，使用 Given/When/Then，明确未知信息。", OutputSchema: "Intent", Timeout: 120, Retry: 1})
	add(architectureAgent())
	add(Config{ID: "investigator", Name: "缺陷理解", Kind: "agent", Role: "investigator", Executor: "model", Prompt: "根据已提供证据整理复现条件、影响面和根因假设，逐项区分事实与推测。", OutputSchema: "Intent", Timeout: 120, Retry: 1})
	add(Config{ID: "coder", Name: "功能开发", Kind: "agent", Role: "coder", Executor: "codebuddy", Prompt: "按通过评审的设计实现需求，产出 diff、完成清单和单测结果。", OutputSchema: "Diff", Timeout: 600})
	add(Config{ID: "tester", Name: "自动化测试", Kind: "agent", Role: "tester", Executor: "playwright", Prompt: "依据验收标准运行验证，产出通过率、失败证据及测试结论。", OutputSchema: "TestReport", Timeout: 600})
	// 演示群聊成员（豆包/千问/Codex）已移除：业务线 Agent 由真实子能力目录提供。
	stage := func(id, name, agent, command string, optional bool) Node {
		return Node{ID: id, Name: name, Kind: "agent", Agent: agent, Command: command, Optional: optional}
	}
	add(Config{ID: LocalDevelopment, Name: "本地 OpenCode", Kind: "framework", Artifacts: []string{"report.json", "source.patch"}})
	add(Config{ID: "openspec", Name: "OpenSpec", Kind: "framework", Image: "openspec-runner:v1", Artifacts: []string{"proposal.md", "specs/", "design.md", "tasks.md"}, Stages: []Node{
		stage("explore", "探索", "analyst", "/opsx:explore", true), stage("propose", "提案与设计", "analyst", "/opsx:propose", false), stage("apply", "功能实现", "coder", "/opsx:apply", false), stage("verify", "验证变更", "tester", "/opsx:verify", false), {ID: "archive", Name: "归档", Kind: "archive"},
	}})
	add(Config{ID: "spec-kit", Name: "spec-kit", Kind: "framework", Image: "speckit-runner:v1", Artifacts: []string{"constitution.md", "spec.md", "plan.md", "tasks.md", "checklists/"}, Stages: []Node{
		stage("constitution", "项目准则", "analyst", "/speckit.constitution", false), stage("specify", "需求规格", "analyst", "/speckit.specify", false), stage("clarify", "需求澄清", "analyst", "/speckit.clarify", true), stage("plan", "技术方案", "analyst", "/speckit.plan", false), stage("analyze", "一致性分析", "analyst", "/speckit.analyze", true), stage("tasks", "任务拆解", "analyst", "/speckit.tasks", false), stage("implement", "功能实现", "coder", "/speckit.implement", false), stage("converge", "收敛验证", "tester", "/speckit.converge", false),
	}})
	add(Config{ID: "grill-me", Name: "grill-me · 复盘 Skill", Kind: "framework", Artifacts: []string{"retrospective.md"}, Stages: []Node{stage("grill", "复盘追问", "analyst", "grill-me", false)}})
	// 本机 CLI 执行器目录（Codex / OpenCode / CodeBuddy / Claude / Gemini / Copilot /
	// Qwen / Cursor / Droid / Crush / Goose / Aider）：与聊天输入框下拉同源，
	// 能力中心「执行器」页直接展示这些卡片，未安装时可一键安装。
	// 老库里显式配了远程端点的 codebuddy / opencode 由 Normalize 保留为 container，
	// 不会被这里覆盖（add 只写新库，Normalize 只改 Role 为空或端点为空的历史记录）。
	for _, item := range cliExecutors() {
		add(Config{ID: item.ID, Name: item.Name, Kind: "executor", Role: ExecutorRoleCLI,
			Description: item.Description + " · " + item.Hint})
	}
	// Playwright 不是远程容器：它由平台内置插件在本机项目里直接跑测试（builtinStage → executePlugin），
	// 不需要端点与凭证。Role=builtin 让界面不再提示「缺端点」，也不会走 HTTP 连通性测试。
	add(Config{ID: "playwright", Name: "Playwright", Kind: "executor", Role: ExecutorRoleBuiltin,
		Description: "平台内置执行器：在本机项目里运行 Playwright 测试，需要 Node.js，无需配置端点。"})
	add(Config{ID: "jenkins", Name: "Jenkins", Kind: "integration", Role: "jenkins", Endpoint: "OPENITER_ENDPOINT_JENKINS", AuthRef: "OPENITER_SECRET_JENKINS"})
	add(Config{ID: "git", Name: "Git / MR", Kind: "integration", Role: "git", Endpoint: "OPENITER_ENDPOINT_GIT", AuthRef: "OPENITER_SECRET_GIT"})
	add(Config{ID: "tb", Name: "TB 工单", Kind: "integration", Role: "tb", Endpoint: "OPENITER_ENDPOINT_TB", AuthRef: "OPENITER_SECRET_TB"})
	for _, id := range []string{"dev", "test", "staging", "prod"} {
		add(Config{ID: id, Name: id, Kind: "environment", Integration: "jenkins", Target: "http://127.0.0.1:8086", Job: "mock-deploy-" + id, RollbackJob: "mock-rollback-" + id})
	}
	for _, workflow := range BlueprintWorkflows(data.Configs) {
		data.Workflows[workflow.ID] = workflow
	}
	data.Channels = map[string]Channel{
		"local-dingtalk": {ID: "local-dingtalk", Name: "本地钉钉（mock）", Type: "dingtalk", URLRef: "OPENITER_ENDPOINT_DINGTALK", SecretRef: "OPENITER_SECRET_DINGTALK", Events: []string{"approval"}, Enabled: true},
		"local-feishu":   {ID: "local-feishu", Name: "本地飞书（mock）", Type: "feishu", URLRef: "OPENITER_ENDPOINT_FEISHU", SecretRef: "OPENITER_SECRET_FEISHU", Events: []string{"approval"}, Enabled: true},
	}
	data.EventRules = map[string]EventRule{
		"local-tb-bug": {ID: "local-tb-bug", Name: "本地 TB 缺陷（mock）", Source: "TB", SecretRef: "OPENITER_SECRET_EVENT", WorkflowID: "openspec-bug", Environment: "dev", Priority: "P1", Type: "bug", Enabled: true, Space: "研发体验空间"},
	}
	data.Assistant.Skills = LocalAssistantSkills()
	data.Sessions = map[string]ChatSession{}
	data.Messages = map[string][]ChatMessage{}
	return data
}

// LocalAssistantSkills 预置一组开箱即用的技能片段（研发 / 数据 / 运维 / 协作）。
// 新库直接用这批；老库由 SeedCapabilities 按版本号补齐并清理无用的 IoT 技能。
func LocalAssistantSkills() []AssistantSkill {
	return builtinAssistantSkills()
}

// removeDemoChatSessions 清理旧版预置会话，保留后来用于聊天或执行任务的会话。
func removeDemoChatSessions(data *Data) {
	for _, id := range []string{"chat-demo-group", "chat-demo-analyst", "chat-demo-codex", "chat-demo-doubao", "chat-demo-qianwen"} {
		session, exists := data.Sessions[id]
		if !exists || session.Owner != "demo-lead" || session.Space != "研发体验空间" || session.OrgID != "" || session.Pipeline != nil || session.ConversationID != "" {
			continue
		}
		seedMessages := []string{id + "-m1"}
		if id == "chat-demo-group" {
			seedMessages = []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7"}
		}
		if slices.ContainsFunc(data.Messages[id], func(message ChatMessage) bool {
			return !slices.Contains(seedMessages, message.ID)
		}) {
			continue
		}
		if hasChatTask(data, id) {
			continue
		}
		delete(data.Sessions, id)
		delete(data.Messages, id)
	}
}

func hasChatTask(data *Data, id string) bool {
	for _, session := range data.Sessions {
		if session.ConversationID == id {
			return true
		}
	}
	for _, execution := range data.ChatExecutions {
		if execution.SessionID == id {
			return true
		}
	}
	return false
}
