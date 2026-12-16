package service

import (
	"path/filepath"
	"testing"

	"openiter/internal/model"
	"openiter/internal/store"
)

// Agent 只作为能力来源；任务使用首个 Agent 的 CLI 执行器，不采用其 Prompt / Model。
func TestResolveIssueAssignment(t *testing.T) {
	data := Data{}
	data.Configs = map[string]model.Config{
		"coder":   {ID: "coder", Kind: "agent", Prompt: "不得注入的角色提示", Model: "不得采用", Executor: "codebuddy"},
		"tester":  {ID: "tester", Kind: "agent", Prompt: "另一个不注入的角色提示", Model: "另一个不采用", Executor: "codex"},
		"analyst": {ID: "analyst", Kind: "agent", Prompt: "不得注入", Model: "不得采用", Executor: "model"},
		// 非 agent 配置不应被当成智能体解析。
		"dev": {ID: "dev", Kind: "environment", Prompt: "不应生效"},
	}

	// 多选时取首个 Agent 的执行器，能力列表不会改变执行指令或模型。
	executor, modelName, instruction := resolveIssueAssignment(&data, "coder", []string{"coder", "tester"})
	if executor != "codebuddy" || modelName != "" || instruction != defaultIssueRoleInstruction {
		t.Fatalf("Agent 执行参数不符合能力来源语义：executor=%q model=%q instruction=%q", executor, modelName, instruction)
	}

	// 多选顺序决定执行器来源；后续 Agent 只贡献能力。
	executor, modelName, instruction = resolveIssueAssignment(&data, "coder", []string{"tester", "coder"})
	if executor != "codex" || modelName != "" || instruction != defaultIssueRoleInstruction {
		t.Fatalf("首个 Agent 执行器未生效：executor=%q model=%q instruction=%q", executor, modelName, instruction)
	}

	// 不支持 CLI 的 Agent 不回退到其它执行器，也不注入其 Prompt/Model。
	executor, modelName, instruction = resolveIssueAssignment(&data, "analyst", []string{"analyst"})
	if executor != "model" || modelName != "" || instruction != defaultIssueRoleInstruction {
		t.Fatalf("Agent 的 Prompt/Model 被采用或执行器来源变化：executor=%q model=%q instruction=%q", executor, modelName, instruction)
	}

	// 非 agent 配置：全部保持旧行为。
	executor, modelName, instruction = resolveIssueAssignment(&data, "dev")
	if executor != "dev" || modelName != "" || instruction != defaultIssueRoleInstruction {
		t.Fatalf("非 agent 配置被误解析：executor=%q model=%q instruction=%q", executor, modelName, instruction)
	}

	// 裸执行器 ID：保持旧行为（向后兼容）。
	executor, modelName, instruction = resolveIssueAssignment(&data, "opencode")
	if executor != "opencode" || modelName != "" || instruction != defaultIssueRoleInstruction {
		t.Fatalf("裸执行器被误解析：executor=%q model=%q instruction=%q", executor, modelName, instruction)
	}
}

// 前端表单要能选出智能体：确认种子里内置的是 kind=agent 的 Config，
// 这样「指派」下拉才能把 coder/architect 等作为可选目标。
func TestSeedShipsAssignableAgents(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := st.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"analyst", "architect", "investigator", "coder", "tester"} {
		config, ok := data.Configs[id]
		if !ok || config.Kind != "agent" {
			t.Fatalf("内置智能体 %s 缺失或类型不对", id)
		}
	}
}
