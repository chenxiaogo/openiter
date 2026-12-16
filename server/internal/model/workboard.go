package model

import "time"

// 工作看板（对齐 Multica 的 Issue 看板）：把「任务」当成一等公民，
// 指派给 Agent 后由执行器自动领取、执行、评论，最后进入评审门禁。
// 与既有会话/流水线打通：Issue 复用 ChatSession 承载对话与执行记录。
var WorkIssueStates = []string{"backlog", "todo", "running", "review", "done", "cancelled"}

const (
	IssueBacklog   = "backlog"   // 待规划
	IssueTodo      = "todo"      // 已指派，等待 Agent 领取
	IssueRunning   = "running"   // Agent 正在执行
	IssueReview    = "review"    // 已产出成果，等待人工评审
	IssueDone      = "done"      // 评审通过
	IssueCancelled = "cancelled" // 评审驳回：需求不做了，关闭任务
)

type WorkIssue struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Body       string `json:"body,omitempty"`
	Acceptance string `json:"acceptance,omitempty"`
	State      string `json:"state"`
	Priority   string `json:"priority,omitempty"`
	// AgentIDs 是任务能力来源；多选时仅合并这些 Agent 绑定的 Skills 与 MCP。
	AgentIDs []string `json:"agentIds,omitempty"`
	// Assignee 是兼容字段：Agent 任务保存首个 Agent ID，自定义任务保存执行器 ID。
	Assignee      string `json:"assignee,omitempty"`
	ExecutionMode string `json:"executionMode,omitempty"` // agent / custom；workflow 兼容旧任务
	ProfileID     string `json:"profileId,omitempty"`     // CLI 能力模板：执行时将选中的 MCP 与 Skills 下发到项目目录
	WorkflowID    string `json:"workflowId,omitempty"`
	Environment   string `json:"environment,omitempty"`
	WorkspaceID   string `json:"workspaceId,omitempty"`
	// ExecutorID 是任务执行时统一使用的本机 CLI，与工作流分开选择。
	ExecutorID string `json:"executorId,omitempty"`
	// PrimaryAgentID 承接工作流中未绑定 Agent 的节点。
	PrimaryAgentID string `json:"primaryAgentId,omitempty"`
	// AgentBindings 按工作流节点的 Agent 变量分配实际 Agent：变量名 -> Agent ID。
	AgentBindings map[string]string `json:"agentBindings,omitempty"`
	ProjectID     string            `json:"projectId,omitempty"`
	// SessionID 关联的会话：运行记录、评论、产物都落在这个会话里。
	SessionID string `json:"sessionId,omitempty"`
	// ExecutionID 最近一次执行，用于回看工具调用与结果。
	ExecutionID string `json:"executionId,omitempty"`
	// Review 评审结论：approved / rejected，空表示未评审。
	Review   string `json:"review,omitempty"`
	ReviewBy string `json:"reviewBy,omitempty"`
	// Labels 便于按业务线/类型过滤。
	Labels []string `json:"labels,omitempty"`
	// Group 是任务归属的业务线 ID（与 Agent.Config.Group 同口径）。
	// 它把「智能体页的业务线」「看板任务」「效能洞察的业务线统计」串成同一个组织维度；
	// 空串按 delivery（研发交付）兜底，兼容历史任务。
	Group string `json:"group,omitempty"`
	// Attempts 自动重试次数，失败后按上限停止并说明原因。
	Attempts int `json:"attempts,omitempty"`
	// MaxAttempts 自动重试上限（默认 2），超过后停在待领取并说明原因。
	MaxAttempts int `json:"maxAttempts,omitempty"`
	// SquadID 归属小队，便于按小队统计与路由。
	SquadID string `json:"squadId,omitempty"`
	// ParentID / Stage 支持子任务：同 stage 的子任务是一组有序屏障，全部完成才唤醒父任务。
	ParentID string `json:"parentId,omitempty"`
	Stage    int    `json:"stage,omitempty"`
	// BlockedBy 是阻塞关系：被阻塞的任务不会自动派发。
	BlockedBy []string `json:"blockedBy,omitempty"`
	// Triage 表示任务还没被接受（未分诊），此时拒绝自动执行，避免脏输入直接烧执行器。
	Triage bool `json:"triage,omitempty"`
	// SelectedWorktree 是评审选中的方案：只有它允许合并，其余自动丢弃。
	SelectedWorktree string `json:"selectedWorktree,omitempty"`
	// Threads 是同一 Agent 在同一任务上的并发执行道（对齐 Multica per-thread 并发）。
	Threads []string  `json:"threads,omitempty"`
	Error   string    `json:"error,omitempty"`
	Owner   string    `json:"owner"`
	Space   string    `json:"space"`
	OrgID   string    `json:"orgId,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// AssigneeLabel 返回可读的指派对象名：空表示平台助手，未知执行器原样返回。
// 可读名直接查 CLI 执行器目录，新增执行器时不必再同步第二份映射。
func (i WorkIssue) AssigneeLabel() string {
	if i.Assignee == "" {
		return "平台助手"
	}
	if spec, ok := LookupCLIExecutor(i.Assignee); ok {
		return spec.Name
	}
	return i.Assignee
}

// WorkComment 是 Issue 下的评论：人类与 Agent 共用一条时间线。
type WorkComment struct {
	ID            string `json:"id"`
	IssueID       string `json:"issueId"`
	WorkflowRunID string `json:"workflowRunId,omitempty"`
	Author        string `json:"author"`
	Role          string `json:"role,omitempty"` // human / agent / system
	Content       string `json:"content"`
	// ThreadID 是评论线程根：同一线程内的 Agent 任务串行，不同线程可并发。
	ThreadID string `json:"threadId,omitempty"`
	// ParentID 支持回复某条评论，形成线程树。
	ParentID string    `json:"parentId,omitempty"`
	At       time.Time `json:"at"`
}

// WorkSkill 是可复用的 Playbook：把已解决的问题沉淀下来，挂给任意 Agent 复用。
type WorkSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Content     string `json:"content"`
	// SourceIssue 记录这条经验来自哪个 Issue，便于追溯。
	SourceIssue string    `json:"sourceIssue,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	Uses        int       `json:"uses,omitempty"`
	Owner       string    `json:"owner"`
	Space       string    `json:"space"`
	OrgID       string    `json:"orgId,omitempty"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
}

// WorkAutopilot 是按 cron 定时执行的重复性任务（站会、审计、周报）。
type WorkAutopilot struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Prompt      string `json:"prompt"`
	Schedule    string `json:"schedule"` // 5 段 cron：分 时 日 月 周
	Assignee    string `json:"assignee,omitempty"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	Enabled     bool   `json:"enabled"`
	// LastRun / NextRun 由调度器维护，界面直接展示。
	LastRun string    `json:"lastRun,omitempty"`
	NextRun string    `json:"nextRun,omitempty"`
	Runs    int       `json:"runs,omitempty"`
	Owner   string    `json:"owner"`
	Space   string    `json:"space"`
	OrgID   string    `json:"orgId,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// WorkReviewEvent 保留每次任务评审的结论，供收件箱审批历史回看。
type WorkReviewEvent struct {
	ID       string    `json:"id"`
	IssueID  string    `json:"issueId"`
	Decision string    `json:"decision"` // approved / rejected
	Reviewer string    `json:"reviewer"`
	Note     string    `json:"note,omitempty"`
	At       time.Time `json:"at"`
}

// WorkInboxItem 是「需要人做决定」的通知，而不是每步都打扰。
type WorkInboxItem struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"` // review / blocked / failed / mention
	IssueID string    `json:"issueId,omitempty"`
	Title   string    `json:"title"`
	Detail  string    `json:"detail,omitempty"`
	Read    bool      `json:"read,omitempty"`
	Owner   string    `json:"owner"`
	Space   string    `json:"space"`
	OrgID   string    `json:"orgId,omitempty"`
	At      time.Time `json:"at"`
}

// WorkSquad 是小队（对齐 Multica）：把人和 Agent 编进同一个团队，由 leader 路由分派工作。
type WorkSquad struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Purpose string `json:"purpose,omitempty"`
	// Leader 是负责分派与汇总的成员，可以是人或 Agent。
	Leader string `json:"leader,omitempty"`
	// Members 是成员名（人）或执行器 ID（Agent），两者共用一张表。
	Members []string  `json:"members,omitempty"`
	Owner   string    `json:"owner"`
	Space   string    `json:"space"`
	OrgID   string    `json:"orgId,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// WorkRunLog 是可回放的执行日志条目：每次工具调用、命令、错误都带时间戳。
type WorkRunLog struct {
	ID            string    `json:"id"`
	IssueID       string    `json:"issueId,omitempty"`
	ExecutionID   string    `json:"executionId,omitempty"`
	WorkflowRunID string    `json:"workflowRunId,omitempty"`
	Executor      string    `json:"executor,omitempty"`
	Kind          string    `json:"kind"` // tool / text / error / status
	Name          string    `json:"name,omitempty"`
	Detail        string    `json:"detail,omitempty"`
	Status        string    `json:"status,omitempty"`
	At            time.Time `json:"at"`
}

// AgentCall 是一次真实的 Agent→Agent 调用记录：caller 为空表示由任务/平台直接发起。
// 与 Issue / Run / Step / 会话绑定，供任务详情还原调用链，而不是从步骤依赖推测。
type AgentCall struct {
	ID        string    `json:"id"`
	IssueID   string    `json:"issueId,omitempty"`
	RunID     string    `json:"runId,omitempty"`
	SessionID string    `json:"sessionId,omitempty"`
	StepID    string    `json:"stepId,omitempty"`
	Caller    string    `json:"caller,omitempty"`
	Callee    string    `json:"callee"`
	CallType  string    `json:"callType"` // workflow_step / squad_route / expert_stage / cli_tool
	Status    string    `json:"status"`   // running / completed / failed / skipped
	Started   time.Time `json:"started"`
	Finished  time.Time `json:"finished,omitempty"`
	Input     string    `json:"input,omitempty"`
	Output    string    `json:"output,omitempty"`
	Error     string    `json:"error,omitempty"`
	ParentID  string    `json:"parentId,omitempty"`
	Depth     int       `json:"depth,omitempty"`
}

// WorkWorktree 是并行工作树（对齐 Orca）：同一 Issue 的多个 worker 各自一份代码副本，
// 独立分支、独立终端，互不覆盖；结果以 diff 形式回传评审。
type WorkWorktree struct {
	ID      string `json:"id"`
	IssueID string `json:"issueId"`
	// Executor 是这条工作树上的 worker（执行器 ID）。
	Executor string `json:"executor"`
	Branch   string `json:"branch"`
	// Path 是工作树目录：服务端内部使用，前端只展示分支名，不暴露主机绝对路径。
	Path string `json:"path,omitempty"`
	// Base 是创建时的基准提交，用于生成 diff。
	Base string `json:"base,omitempty"`
	// Variant 是方案名：同一任务派生多个 worker 时用来区分「保守修复 / 重构版」。
	Variant string `json:"variant,omitempty"`
	// Status 生命周期：pending → running → ready（有改动待评审）→ merged / discarded。
	Status      string    `json:"status"`
	ExecutionID string    `json:"executionId,omitempty"`
	Summary     string    `json:"summary,omitempty"`
	Error       string    `json:"error,omitempty"`
	Owner       string    `json:"owner"`
	Space       string    `json:"space"`
	OrgID       string    `json:"orgId,omitempty"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
}

// WorkWorktreeStates 是工作树可见状态。
var WorkWorktreeStates = []string{"pending", "running", "ready", "merged", "discarded"}

// WorkUsage 按 Agent 汇总运行次数与耗时，用于「谁干了多少活」的用量视图。
type WorkUsage struct {
	Assignee  string  `json:"assignee"`
	Runs      int     `json:"runs"`
	Completed int     `json:"completed"`
	Failed    int     `json:"failed"`
	Seconds   float64 `json:"seconds"`
	// Issues 是当前指派给该 Agent 的任务数，便于看负载。
	Issues int `json:"issues"`
	// Cost 是按执行耗时折算的成本（元），用于「每次运行花了多少」。
	Cost float64 `json:"cost"`
}

// WorkSquadUsage 按小队汇总任务数、运行次数与成本（对齐规格「按 Squad 统计成本」）。
type WorkSquadUsage struct {
	SquadID   string  `json:"squadId"`
	SquadName string  `json:"squadName"`
	Issues    int     `json:"issues"`
	Runs      int     `json:"runs"`
	Completed int     `json:"completed"`
	Failed    int     `json:"failed"`
	Seconds   float64 `json:"seconds"`
	Cost      float64 `json:"cost"`
}
