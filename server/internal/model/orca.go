package model

import "time"

// Orca 能力融合：把 Orca 的「并行开发环境」能力落到团队看板上。
// 与 Multica 的团队语义互补：Multica 管「谁做、做到哪」，Orca 管「怎么并行试、哪个更好」。

// WorkAutomation 是可被定时、事件、webhook 触发的自动化（对齐 Orca Automations）。
// 与 WorkAutopilot 的区别：Autopilot 只有 cron；Automation 支持事件触发与一次性等待。
type WorkAutomation struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Prompt  string `json:"prompt"`
	Enabled bool   `json:"enabled"`
	// Trigger 触发方式：schedule（cron）/ event（事件）/ webhook（外部调用）/ once（一次性等待）。
	Trigger string `json:"trigger"`
	// RRule 是 schedule 触发时的 cron 表达式。
	RRule string `json:"rrule,omitempty"`
	// Events 是 event 触发时的订阅：source:event，例如 github:pr_opened、linear:issue_moved。
	Events []string `json:"events,omitempty"`
	// WebhookKey 是 webhook 触发的密钥，调用方带它才能触发。
	WebhookKey string `json:"webhookKey,omitempty"`
	// OnceBy 是 once 触发的截止时间（RFC3339），到点未触发则过期。
	OnceBy string `json:"onceBy,omitempty"`
	// Precheck 是运行前检查命令，失败则跳过本次运行（对齐 Orca precheck）。
	Precheck string `json:"precheck,omitempty"`
	// Executor / WorkspaceID 指定执行器与项目目录。
	Executor    string `json:"executor,omitempty"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	// ReuseSession 为 true 时复用同一会话，保留上下文；否则每次新建。
	ReuseSession bool `json:"reuseSession,omitempty"`
	// SessionID 是复用会话时绑定的会话。
	SessionID string `json:"sessionId,omitempty"`
	// 运行状态：nextRunAt / lastRunAt 由调度器维护。
	NextRunAt string    `json:"nextRunAt,omitempty"`
	LastRunAt string    `json:"lastRunAt,omitempty"`
	Runs      int       `json:"runs,omitempty"`
	Owner     string    `json:"owner"`
	Space     string    `json:"space"`
	OrgID     string    `json:"orgId,omitempty"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
}

// WorkAutomationRun 是一次自动化运行记录（对齐 Orca AutomationRun）。
type WorkAutomationRun struct {
	ID         string `json:"id"`
	Automation string `json:"automationId"`
	// Trigger 本次运行的触发来源：scheduled / manual / event / webhook / once。
	Trigger string `json:"trigger"`
	// Status：pending / dispatched / completed / skipped_precheck / skipped_missed / dispatch_failed / cancelled。
	Status string `json:"status"`
	// IssueID 本次运行生成的任务。
	IssueID string `json:"issueId,omitempty"`
	// Event 触发时的原始事件摘要（来源、动作、链接）。
	Event string `json:"event,omitempty"`
	Error string `json:"error,omitempty"`
	// ScheduledFor 计划触发时间；StartedAt / FinishedAt 实际执行时间。
	ScheduledFor string    `json:"scheduledFor,omitempty"`
	StartedAt    string    `json:"startedAt,omitempty"`
	FinishedAt   string    `json:"finishedAt,omitempty"`
	At           time.Time `json:"at"`
}

// WorkArtifact 是可分享的产物（对齐 Orca Artifacts）：HTML / Markdown 预览与分享链接。
type WorkArtifact struct {
	ID            string `json:"id"`
	IssueID       string `json:"issueId,omitempty"`
	WorkflowRunID string `json:"workflowRunId,omitempty"`
	// ExecutionID 产出该产物的 CLI 执行。
	ExecutionID string `json:"executionId,omitempty"`
	Name        string `json:"name"`
	// ContentType 只允许 text/html 与 text/markdown，避免上传可执行内容。
	ContentType string `json:"contentType"`
	Content     string `json:"content,omitempty"`
	// ShareToken 非空表示已生成分享链接，可匿名访问。
	ShareToken string `json:"shareToken,omitempty"`
	// ShareExpires 分享链接过期时间。
	ShareExpires string    `json:"shareExpires,omitempty"`
	Size         int       `json:"size,omitempty"`
	Owner        string    `json:"owner"`
	Space        string    `json:"space"`
	OrgID        string    `json:"orgId,omitempty"`
	Created      time.Time `json:"created"`
	Updated      time.Time `json:"updated"`
}

// WorkElement 是 Design Mode 抓取的页面元素（对齐 Orca element-grab）。
// 只保留可安全展示的字段：URL 去参数、样式白名单、文本截断。
type WorkElement struct {
	ID      string `json:"id"`
	IssueID string `json:"issueId,omitempty"`
	// PageURL 已去掉 query 与 fragment，避免带出 token。
	PageURL   string `json:"pageUrl"`
	PageTitle string `json:"pageTitle,omitempty"`
	TagName   string `json:"tagName"`
	Selector  string `json:"selector"`
	// ElementPath / FullPath 是 DOM 路径，便于定位。
	ElementPath string `json:"elementPath,omitempty"`
	FullPath    string `json:"fullPath,omitempty"`
	CSSClasses  string `json:"cssClasses,omitempty"`
	// TextSnippet / HTMLSnippet 已截断。
	TextSnippet string `json:"textSnippet,omitempty"`
	HTMLSnippet string `json:"htmlSnippet,omitempty"`
	// Styles 是计算样式白名单子集。
	Styles map[string]string `json:"styles,omitempty"`
	// Accessibility 是角色与可访问名称。
	Accessibility map[string]string `json:"accessibility,omitempty"`
	// Rect 是元素在页面中的位置与尺寸。
	Rect map[string]float64 `json:"rect,omitempty"`
	// Note 是用户对该元素的批注，会随元素一起注入对话。
	Note  string    `json:"note,omitempty"`
	Owner string    `json:"owner"`
	Space string    `json:"space"`
	OrgID string    `json:"orgId,omitempty"`
	At    time.Time `json:"at"`
}

// WorkLayout 是分屏布局（对齐 Orca Split Anything）：把面板按行列排布并持久化。
type WorkLayout struct {
	ID      string `json:"id"`
	IssueID string `json:"issueId,omitempty"`
	Name    string `json:"name"`
	// Panels 是面板列表：kind=agent/terminal/diff/browser/artifact，size 为相对权重。
	Panels []WorkLayoutPanel `json:"panels"`
	Owner  string            `json:"owner"`
	Space  string            `json:"space"`
	OrgID  string            `json:"orgId,omitempty"`
	// Updated 用于恢复最近一次布局。
	Updated time.Time `json:"updated"`
}

type WorkLayoutPanel struct {
	ID    string  `json:"id"`
	Kind  string  `json:"kind"`
	Title string  `json:"title,omitempty"`
	Size  float64 `json:"size,omitempty"`
	// RefID 指向具体资源：执行 ID / 工作树 ID / 产物 ID。
	RefID string `json:"refId,omitempty"`
}

// WorkReviewComment 是 diff 行内批注（对齐 Orca 行内审阅）。
// 批注会作为反馈回传给执行器，形成「审阅 → 修复」闭环。
type WorkReviewComment struct {
	ID         string `json:"id"`
	IssueID    string `json:"issueId"`
	WorktreeID string `json:"worktreeId,omitempty"`
	// File / Line 定位到具体变更行。
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Side    string `json:"side,omitempty"` // new / old
	Content string `json:"content"`
	// Resolved 表示已处理；SentToAgent 表示已回传给执行器。
	Resolved    bool      `json:"resolved,omitempty"`
	SentToAgent bool      `json:"sentToAgent,omitempty"`
	Author      string    `json:"author"`
	Space       string    `json:"space"`
	OrgID       string    `json:"orgId,omitempty"`
	At          time.Time `json:"at"`
}
