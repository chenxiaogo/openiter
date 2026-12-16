package service

import (
	"testing"

	"openiter/internal/model"
)

// 工作流只描述步骤与顺序：CLI 与 Agent 分工在启动时决定。
func TestBindWorkflowExecutionAppliesCLIAndAgentVariables(t *testing.T) {
	data := &Data{Configs: map[string]Config{
		"codebuddy":  {ID: "codebuddy", Kind: "executor", Role: model.ExecutorRoleCLI},
		"codex":      {ID: "codex", Kind: "executor", Role: model.ExecutorRoleCLI},
		"dev-agent":  {ID: "dev-agent", Kind: "agent", Executor: "opencode"},
		"test-agent": {ID: "test-agent", Kind: "agent", Executor: "opencode", Group: "delivery", Category: "test"},
		"architect":  {ID: "architect", Kind: "agent", Executor: "model", Group: "delivery"},
	}}
	run := Run{OrgID: "org-a", Mode: "live", Steps: []Step{
		{Node: model.Node{ID: "design", Kind: "agent", Agent: "architect"}, Status: "pending"},
		{Node: model.Node{ID: "build", Kind: "agent", AgentVariable: "开发"}, Status: "pending"},
		{Node: model.Node{ID: "check", Kind: "agent", AgentVariable: "测试"}, Status: "pending"},
		{Node: model.Node{ID: "review", Kind: "approval"}, Status: "pending"},
	}}
	start := model.Start{ExecutorID: "codex", PrimaryAgentID: "dev-agent", AgentBindings: map[string]string{"测试": "test-agent"}}
	if err := BindWorkflowExecution(data, &run, start); err != nil {
		t.Fatal(err)
	}
	if run.Steps[0].Executor != "" {
		t.Errorf("平台模型节点不应被 CLI 覆盖：%q", run.Steps[0].Executor)
	}
	if run.Steps[1].Agent != "dev-agent" || run.Steps[1].Executor != "codex" {
		t.Errorf("未绑定的变量应跟随主 Agent 并使用所选 CLI：%+v", run.Steps[1].Node)
	}
	if run.Steps[2].Agent != "test-agent" || run.Steps[2].Executor != "codex" || run.Steps[2].Category != "test" {
		t.Errorf("变量应按分工绑定：%+v", run.Steps[2].Node)
	}
	if run.Steps[3].Executor != "" {
		t.Errorf("审批节点不应带执行器：%q", run.Steps[3].Executor)
	}
}

func TestBindWorkflowExecutionRejectsUnknownCLI(t *testing.T) {
	data := &Data{Configs: map[string]Config{
		"architect": {ID: "architect", Kind: "agent", Executor: "model"},
	}}
	run := Run{Mode: "live", Steps: []Step{{Node: model.Node{ID: "design", Kind: "agent", Agent: "architect"}, Status: "pending"}}}
	if err := BindWorkflowExecution(data, &run, model.Start{ExecutorID: "missing"}); err == nil {
		t.Fatal("未知 CLI 应被拒绝")
	}
}

// 跳过的节点不参与分工校验，避免可选步骤挡住启动。
func TestBindWorkflowExecutionSkipsSkippedNodes(t *testing.T) {
	data := &Data{Configs: map[string]Config{"dev-agent": {ID: "dev-agent", Kind: "agent", Executor: "opencode"}}}
	run := Run{Mode: "live", Steps: []Step{{Node: model.Node{ID: "build", Kind: "agent", AgentVariable: "开发"}, Status: "skipped"}}}
	if err := BindWorkflowExecution(data, &run, model.Start{}); err != nil {
		t.Fatal(err)
	}
}
