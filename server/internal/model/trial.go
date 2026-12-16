package model

import "time"

// TrialStep 是试运行里单个节点的执行结果。
// 试运行只跑 Agent 节点，审批、门禁、发布、发布后验证与归档一律跳过，
// 因此不会产生草稿 PR、部署记录、归档报告等外部副作用。
type TrialStep struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Agent      string `json:"agent,omitempty"`
	Status     string `json:"status"`
	Output     string `json:"output,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// TrialResult 是一次工作流试运行的完整结果：只在编排画布展示，不写入运行中心。
type TrialResult struct {
	ID           string            `json:"id"`
	Workflow     string            `json:"workflow"`
	WorkflowName string            `json:"workflowName,omitempty"`
	Model        string            `json:"model,omitempty"`
	Input        string            `json:"input"`
	Variables    map[string]string `json:"variables,omitempty"`
	Status       string            `json:"status"`
	Steps        []TrialStep       `json:"steps"`
	Output       string            `json:"output,omitempty"`
	Error        string            `json:"error,omitempty"`
	DurationMs   int64             `json:"durationMs,omitempty"`
	Created      time.Time         `json:"created"`
}

// TrialTestSet 是画布「试运行」里可复用的测试输入。
type TrialTestSet struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Workflow  string            `json:"workflow"`
	Input     string            `json:"input"`
	Variables map[string]string `json:"variables,omitempty"`
	Space     string            `json:"space,omitempty"`
	OrgID     string            `json:"orgId,omitempty"`
	Owner     string            `json:"owner,omitempty"`
	Created   time.Time         `json:"created"`
}

// TrialRequest 是试运行入参：允许直接传草稿节点，未保存的编排也能先试。
type TrialRequest struct {
	Workflow  string            `json:"workflow"`
	Nodes     []Node            `json:"nodes,omitempty"`
	Model     string            `json:"model,omitempty"`
	Input     string            `json:"input"`
	Variables map[string]string `json:"variables,omitempty"`
}
