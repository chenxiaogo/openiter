package service

import (
	"errors"
	"fmt"
	"strings"

	"openiter/internal/model"
)

// BindWorkflowExecution 把本次运行选定的 CLI 与 Agent 分工落到步骤快照上。
// 工作流只描述步骤与顺序：CLI 在启动时选一次，覆盖所有需要本机 CLI 的节点；
// Agent 变量（node.AgentVariable）按启动时的分工绑定，未绑定的用主 Agent 承接。
func BindWorkflowExecution(data *Data, run *Run, start model.Start) error {
	executorID := strings.TrimSpace(start.ExecutorID)
	if executorID != "" && !ValidCLISelection(data, executorID) {
		return errors.New("所选 CLI 不可用，请选择已登记的本机执行器")
	}
	primaryID := strings.TrimSpace(start.PrimaryAgentID)
	if primaryID != "" {
		if err := checkAgentUsable(data, primaryID, run.OrgID); err != nil {
			return err
		}
	}
	for i := range run.Steps {
		step := &run.Steps[i]
		if step.Kind != "agent" || step.Status == "skipped" {
			continue
		}
		if variable := strings.TrimSpace(step.AgentVariable); variable != "" {
			agentID := strings.TrimSpace(start.AgentBindings[variable])
			if agentID == "" {
				agentID = primaryID
			}
			if agentID == "" {
				return fmt.Errorf("请为步骤「%s」的「%s」指定 Agent", step.Name, variable)
			}
			if err := checkAgentUsable(data, agentID, run.OrgID); err != nil {
				return err
			}
			agent := data.Configs[agentID]
			step.Agent, step.Group, step.Category = agentID, model.AgentGroup(agent), model.AgentCategory(agent)
		} else if step.Agent == "" && primaryID != "" {
			agent := data.Configs[primaryID]
			step.Agent, step.Group, step.Category = primaryID, model.AgentGroup(agent), model.AgentCategory(agent)
		}
		// 平台模型节点保持自己的模型执行，不受本次 CLI 选择影响。
		if executorID != "" && data.Configs[step.Agent].Executor != "model" {
			step.Executor = executorID
		}
	}
	return nil
}

// ValidCLISelection 同时接受配置中心登记的执行器和平台内置的 CLI 目录。
// 前端执行器列表来自 PATH 探测，可能没有对应配置项，不能因此拒绝运行。
func ValidCLISelection(data *Data, id string) bool {
	id = normalizeChatExecutorID(id)
	if id == "" || id == ChatExecutorBuiltin {
		return false
	}
	if config, ok := data.Configs[id]; ok && model.IsCLIExecutor(config) {
		return true
	}
	_, ok := lookupChatExecutorSpec(id)
	return ok
}

func checkAgentUsable(data *Data, agentID, orgID string) error {
	agent, ok := data.Configs[agentID]
	if !ok || agent.Kind != "agent" {
		return fmt.Errorf("Agent「%s」不存在", agentID)
	}
	if agent.OrgID != "" && agent.OrgID != orgID {
		return errors.New("无权使用其他组织的 Agent")
	}
	return nil
}

// stepExecutor 返回本步骤实际使用的执行器配置：启动时选的 CLI 优先，其次是 Agent 自己的配置。
func stepExecutor(configs map[string]Config, step Step, agent Config) Config {
	if step.Executor == "" || agent.Executor == "model" {
		return configs[agent.Executor]
	}
	executor, ok := configs[step.Executor]
	if !ok {
		// 内置 CLI 目录里的执行器可能没有对应配置卡片。
		if spec, found := lookupChatExecutorSpec(step.Executor); found {
			return Config{ID: spec.ID, Name: spec.Name, Kind: "executor", Role: model.ExecutorRoleCLI}
		}
		return configs[agent.Executor]
	}
	if !model.IsCLIExecutor(executor) {
		return configs[agent.Executor]
	}
	return executor
}
