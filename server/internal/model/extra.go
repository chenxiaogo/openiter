package model

import (
	"time"
)

type Template struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Category    string    `json:"category"`
	Description string    `json:"description,omitempty"`
	WorkflowID  string    `json:"workflowId"`
	Nodes       []Node    `json:"nodes"`
	Space       string    `json:"space"`
	OrgID       string    `json:"orgId,omitempty"`
	Created     time.Time `json:"created"`
}

type Channel struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	URLRef    string   `json:"urlRef"`
	SecretRef string   `json:"secretRef,omitempty"`
	Events    []string `json:"events,omitempty"`
	Enabled   bool     `json:"enabled"`
}

type EventRule struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	SecretRef   string `json:"secretRef,omitempty"`
	WorkflowID  string `json:"workflowId"`
	Environment string `json:"environment"`
	Priority    string `json:"priority"`
	Type        string `json:"type"`
	Enabled     bool   `json:"enabled"`
	LastEvent   string `json:"lastEvent,omitempty"`
	Space       string `json:"space,omitempty"`
	// 看板缺陷自动化配置；空 Executor 或 AutoDispatch=false 时只拉取并分诊。
	WorkspaceID  string `json:"workspaceId,omitempty"`
	Executor     string `json:"executor,omitempty"`
	AutoDispatch bool   `json:"autoDispatch,omitempty"`
	Owner        string `json:"owner,omitempty"`
}

type EventRecord struct {
	ID      string    `json:"id"`
	Source  string    `json:"source"`
	RuleID  string    `json:"ruleId"`
	Subject string    `json:"subject"`
	RunID   string    `json:"runId,omitempty"`
	Status  string    `json:"status"`
	At      time.Time `json:"at"`
}

type CallbackRecord struct {
	Key   string    `json:"key"`
	Actor string    `json:"actor"`
	At    time.Time `json:"at"`
}

type ChatSession struct {
	ID      string   `json:"id"`
	Owner   string   `json:"owner"`
	Space   string   `json:"space"`
	OrgID   string   `json:"orgId,omitempty"`
	Title   string   `json:"title"`
	Kind    string   `json:"kind,omitempty"`
	Group   string   `json:"group,omitempty"` // 群聊绑定的业务线；空串表示历史会话（全部业务线）
	Members []string `json:"members,omitempty"`
	// Mode 区分两种协作方式：chat=群聊自由讨论（默认），pipeline=阶段化交付流水线。
	// 空串按 chat 处理，保证存量会话行为不变。
	Mode string `json:"mode,omitempty"`
	// Pipeline 只在 Mode=pipeline 时存在，记录各阶段状态与产出文档。
	Pipeline       *PipelineState `json:"pipeline,omitempty"`
	ConversationID string         `json:"conversationId,omitempty"`
	WorkIssueID    string         `json:"workIssueId,omitempty"`
	Created        time.Time      `json:"created"`
	Updated        time.Time      `json:"updated"`
}

// 会话协作模式。
const (
	ChatModeChat     = "chat"     // 群聊：多 Agent 依次发言，适合讨论与澄清
	ChatModePipeline = "pipeline" // 流水线：按业务线子能力顺序产出结构化文档
)

// PipelineStage 一个交付阶段，由业务线配置的子能力自动派生。
type PipelineStage struct {
	ID          string `json:"id"`   // 子能力 ID，如 requirement / coding / testing
	Name        string `json:"name"` // 子能力名称
	Description string `json:"description,omitempty"`
	// Artifact 该阶段要产出的文档名，例如 requirements.md。
	Artifact string `json:"artifact,omitempty"`
	// Agents 负责该阶段的 Agent（同能力可能有多个，取第一个作为主笔）。
	Agents []string `json:"agents,omitempty"`
	// Status: pending / running / completed / failed / cancelled / skipped
	// cancelled 表示执行被中止（用户停止任务或连接断开），与 failed 区分开。
	Status  string    `json:"status"`
	Output  string    `json:"output,omitempty"` // 阶段产出的结构化文档（Markdown）
	Error   string    `json:"error,omitempty"`
	Updated time.Time `json:"updated,omitempty"`
}

// PipelineState 一条流水线会话的整体状态。
type PipelineState struct {
	Stages []PipelineStage `json:"stages"`
	// Status: running / waiting（等待用户确认后继续）/ completed / failed
	Status  string        `json:"status"`
	Updated time.Time     `json:"updated,omitempty"`
	Team    *PipelineTeam `json:"team,omitempty"`
}

type PipelineTeam struct {
	Plan   *TeamPlan       `json:"plan,omitempty"`
	Posts  []TeamPost      `json:"posts,omitempty"`
	Claims []TeamFileClaim `json:"claims,omitempty"`
	Events []TeamEvent     `json:"events,omitempty"`
}

type TeamPlan struct {
	ID       string `json:"id"`
	Content  string `json:"content"`
	Status   string `json:"status"`
	Author   string `json:"author"`
	Reviewer string `json:"reviewer,omitempty"`
}

type TeamPost struct {
	Author  string    `json:"author"`
	Content string    `json:"content"`
	At      time.Time `json:"at"`
}

type TeamFileClaim struct {
	Path  string `json:"path"`
	Owner string `json:"owner"`
}

type TeamEvent struct {
	At      time.Time `json:"at"`
	Actor   string    `json:"actor,omitempty"`
	Target  string    `json:"target"`
	Action  string    `json:"action"`
	Subject string    `json:"subject,omitempty"`
}

func (p *PipelineState) RecordTeamEvent(event TeamEvent) {
	if p.Team == nil {
		p.Team = &PipelineTeam{}
	}
	p.Team.Events = append(p.Team.Events, event)
	if len(p.Team.Events) > 80 {
		p.Team.Events = p.Team.Events[len(p.Team.Events)-80:]
	}
}

type ChatExecution struct {
	ID         string    `json:"id"`
	SessionID  string    `json:"sessionId"`
	Owner      string    `json:"owner"`
	Executor   string    `json:"executor"`
	Status     string    `json:"status"`
	Error      string    `json:"error,omitempty"`
	TestStatus string    `json:"testStatus,omitempty"`
	TestOutput string    `json:"testOutput,omitempty"`
	Started    time.Time `json:"started"`
	// Finished 执行结束时间，用于看板用量统计耗时。
	Finished time.Time `json:"finished,omitempty"`
}

func ChatExecutionReplyID(executionID string) string { return "reply-" + executionID }

type ChatExecutionTool struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Result string `json:"result,omitempty"`
}

// ChatExecutionDiff 是一次 CLI 执行后所选项目工作区的改动快照，挂在回复消息上供会话卡片回看。
type ChatExecutionDiff struct {
	Scope string   `json:"scope,omitempty"`
	Stat  string   `json:"stat,omitempty"`
	Patch string   `json:"patch,omitempty"`
	Files []string `json:"files,omitempty"`
	Error string   `json:"error,omitempty"`
}

// ChatExecutionUsage 是一次执行的用量快照，随回复消息持久化，供聊天卡片回看。
// 后端没有「积分」概念，Points 由 Cost 折算；缓存命中/思考等细分执行器未上报，暂不拆分。
type ChatExecutionUsage struct {
	PromptTokens int     `json:"promptTokens,omitempty"`
	OutputTokens int     `json:"outputTokens,omitempty"`
	TotalTokens  int     `json:"totalTokens,omitempty"`
	Cost         float64 `json:"cost,omitempty"`
	Points       float64 `json:"points,omitempty"`
	DurationMs   int64   `json:"durationMs,omitempty"`
	// ContextTokens / ContextWindow 是最近一轮上下文占用与模型窗口，执行结束后仍保留用于展示。
	ContextTokens int `json:"contextTokens,omitempty"`
	ContextWindow int `json:"contextWindow,omitempty"`
}

type ChatMessage struct {
	ExecutionStatus string              `json:"executionStatus,omitempty"`
	ExecutionTools  []ChatExecutionTool `json:"executionTools,omitempty"`
	ExecutionDiff   *ChatExecutionDiff  `json:"executionDiff,omitempty"`
	ExecutionUsage  *ChatExecutionUsage `json:"executionUsage,omitempty"`
	// Feedback 保存用户对这条消息的反馈：like / dislike 或文字内容。
	Feedback     string `json:"feedback,omitempty"`
	TestStatus   string `json:"testStatus,omitempty"`
	TestOutput   string `json:"testOutput,omitempty"`
	VisualStatus string `json:"visualStatus,omitempty"`
	VisualDetail string `json:"visualDetail,omitempty"`
	VisualImage  string `json:"visualImage,omitempty"`
	ID           string `json:"id"`
	SessionID    string `json:"sessionId"`
	Role         string `json:"role"`
	Agent        string `json:"agent,omitempty"`
	Content      string `json:"content"`
	Tool         string `json:"tool,omitempty"`
	ToolCallID   string `json:"toolCallId,omitempty"`
	WorkIssueID  string `json:"workIssueId,omitempty"`
	// WorkIssueState 是对话式执行（「让助手接手」）结束后回传到对话的任务最新状态，
	// 让用户在对话里直接看到任务到了哪一步（待评审 / 待领取），不用切回看板确认。
	WorkIssueState string           `json:"workIssueState,omitempty"`
	RunID          string           `json:"runId,omitempty"`
	ToolCalls      []map[string]any `json:"toolCalls,omitempty"`
	// Images 是用户随消息发送的图片（dataURL JSON 数组），仅 user 消息有值。
	// 用 JSON 字符串而不是 []string，保持老数据的零值语义（空串 = 没有图片）。
	Images string `json:"images,omitempty"`
	// ImageText 是纯文本模型场景下把图片「读成文字」的结果。
	// 历史重放时带它，纯文本模型才能看到图片内容。
	ImageText string    `json:"imageText,omitempty"`
	At        time.Time `json:"at"`
}

type ChatApproval struct {
	ID        string    `json:"id"`
	SessionID string    `json:"sessionId"`
	Tool      string    `json:"tool"`
	Args      string    `json:"args"`
	Reason    string    `json:"reason,omitempty"`
	Status    string    `json:"status"`
	At        time.Time `json:"at"`
}

type MCPTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
	Server      string         `json:"server,omitempty"`
}

type MCPRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      any            `json:"id,omitempty"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params,omitempty"`
}

type MCPResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id,omitempty"`
	Result  any    `json:"result,omitempty"`
	Error   any    `json:"error,omitempty"`
}

type ToolCall struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type ModelResponse struct {
	Content   string     `json:"content"`
	ToolCalls []ToolCall `json:"toolCalls"`
}

type ChatEvent struct {
	Event string `json:"event"`
	Data  any    `json:"data"`
}

type ExecutionLog struct {
	ID      string    `json:"id"`
	RunID   string    `json:"runId"`
	Node    string    `json:"node"`
	Level   string    `json:"level"`
	Source  string    `json:"source"`
	Message string    `json:"message"`
	Space   string    `json:"space"`
	At      time.Time `json:"at"`
}

type ToolCallRecord struct {
	ID        string         `json:"id"`
	RunID     string         `json:"runId"`
	Node      string         `json:"node"`
	Tool      string         `json:"tool"`
	Server    string         `json:"server,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
	Result    string         `json:"result,omitempty"`
	Duration  int64          `json:"durationMs,omitempty"`
	Space     string         `json:"space"`
	At        time.Time      `json:"at"`
}

type Evidence struct {
	ID      string    `json:"id"`
	RunID   string    `json:"runId"`
	Node    string    `json:"node"`
	Kind    string    `json:"kind"`
	Title   string    `json:"title"`
	Content string    `json:"content"`
	URL     string    `json:"url,omitempty"`
	Space   string    `json:"space"`
	Created time.Time `json:"created"`
}

type MergeRequest struct {
	ID           string    `json:"id"`
	RunID        string    `json:"runId"`
	PRID         string    `json:"prId"`
	Title        string    `json:"title"`
	SourceBranch string    `json:"sourceBranch"`
	TargetBranch string    `json:"targetBranch"`
	Status       string    `json:"status"`
	URL          string    `json:"url,omitempty"`
	Approver     string    `json:"approver,omitempty"`
	GateResult   string    `json:"gateResult,omitempty"`
	Space        string    `json:"space"`
	Created      time.Time `json:"created"`
	Updated      time.Time `json:"updated"`
}

type MCPServer struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Group      string   `json:"group,omitempty"`
	Transport  string   `json:"transport"`
	URLRef     string   `json:"urlRef"`
	HeadersRef string   `json:"headersRef,omitempty"`
	Tools      []string `json:"tools,omitempty"`
	ReadOnly   bool     `json:"readOnly"`
	Enabled    bool     `json:"enabled"`
	// SkipApproval 表示该服务器的工具执行前跳过人工审批（默认 false = 需要审批）。
	// 刻意用反向命名：bool 零值即安全默认，存量 MCP 服务器升级后仍要求审批。
	// 只读类 MCP（查询文档、读监控）可显式打开，避免每次点确认。
	// 注意：红线命令始终拦截，与本开关无关。
	SkipApproval bool `json:"skipApproval"`
	// Builtin 标记平台内置的连接目录，前端据此展示「内置」标签。
	Builtin bool `json:"builtin,omitempty"`
}

type Permission struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
}

type RolePermission struct {
	Role  string   `json:"role"`
	Codes []string `json:"codes"`
}

type UsageRecord struct {
	ID            string    `json:"id"`
	Space         string    `json:"space"`
	RunnerMinutes int       `json:"runnerMinutes"`
	ModelTokens   int       `json:"modelTokens"`
	RunID         string    `json:"runId,omitempty"`
	At            time.Time `json:"at"`
}

type Rerun struct {
	ID       string    `json:"id"`
	RunID    string    `json:"runId"`
	Reason   string    `json:"reason"`
	FromNode string    `json:"fromNode"`
	Status   string    `json:"status"`
	Space    string    `json:"space"`
	Created  time.Time `json:"created"`
}

type Space struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Parent string `json:"parent,omitempty"`
	Level  string `json:"level"`
	Shared bool   `json:"shared"`
}

type NotifyDelivery struct {
	ID       string    `json:"id"`
	RunID    string    `json:"runId"`
	Node     string    `json:"node"`
	Channel  string    `json:"channel"`
	Decision string    `json:"decision,omitempty"`
	DedupKey string    `json:"dedupKey"`
	Status   string    `json:"status"`
	Space    string    `json:"space"`
	At       time.Time `json:"at"`
}
