package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// trialNodeTimeout 是单个试运行节点的兜底超时，避免画布调试把连接挂死。
const trialNodeTimeout = 180 * time.Second

// Trial 按工作流节点顺序「干跑」一次编排：只执行 Agent 节点并收集模型输出，
// 审批、门禁、发布、发布后验证与归档节点一律跳过。
//
// 与正式运行的区别（刻意为之）：
//   - 不落 Run 记录、不产生草稿 PR / 部署 / 归档产物，不触发 Jenkins / Git / TB 等外部副作用；
//   - 不校验审批人与闸门策略，方便编排阶段反复调试；
//   - 节点之间按拓扑顺序串行执行，上游输出拼进下游输入，便于观察链路传递。
func (a *Service) Trial(ctx context.Context, data Data, req TrialRequest, owner string) (TrialResult, error) {
	return a.TrialWithProgress(ctx, data, req, nil)
}

// TrialWithProgress reports node state changes as execution proceeds.
func (a *Service) TrialWithProgress(ctx context.Context, data Data, req TrialRequest, progress func(TrialStep)) (TrialResult, error) {
	notify := func(step TrialStep) {
		if progress != nil {
			progress(step)
		}
	}
	input := strings.TrimSpace(req.Input)
	if input == "" {
		return TrialResult{}, errors.New("请填写试运行输入")
	}
	workflow := data.Workflows[req.Workflow]
	nodes := req.Nodes
	if len(nodes) == 0 {
		if workflow.ID == "" {
			return TrialResult{}, errors.New("工作流不存在，请先保存或选择工作流")
		}
		nodes = workflow.Nodes
	}
	if len(nodes) == 0 {
		return TrialResult{}, errors.New("请先在工作流里添加节点")
	}
	if err := ValidateNodes(nodes, data.Configs); err != nil {
		return TrialResult{}, err
	}
	resolved, err := ResolveNodes(nodes, data.Configs)
	if err != nil {
		return TrialResult{}, err
	}
	// 按依赖做拓扑排序：同一层保持画布顺序，保证结果可复现。
	ordered, err := trialOrder(resolved)
	if err != nil {
		return TrialResult{}, err
	}
	started := time.Now()
	result := TrialResult{
		ID:           "trial-" + id(),
		Workflow:     workflow.ID,
		WorkflowName: workflow.Name,
		Model:        strings.TrimSpace(req.Model),
		Input:        input,
		Variables:    req.Variables,
		Status:       "completed",
		Steps:        make([]TrialStep, 0, len(ordered)),
		Created:      started.UTC(),
	}
	outputs := map[string]string{}
	for _, node := range ordered {
		if err := ctx.Err(); err != nil {
			return TrialResult{}, err
		}
		step := TrialStep{ID: node.ID, Name: node.Name, Kind: node.Kind, Agent: node.Agent}
		if node.Kind != "agent" {
			// 非 Agent 节点在试运行里只做占位说明，不触发任何外部动作。
			step.Status = "skipped"
			step.Output = trialSkipReason(node)
			result.Steps = append(result.Steps, step)
			notify(step)
			continue
		}
		step.Status = "running"
		notify(step)
		begin := time.Now()
		output, err := a.trialNode(ctx, data, node, input, req.Variables, outputs, req.Model)
		step.DurationMs = time.Since(begin).Milliseconds()
		if err != nil {
			step.Status = "failed"
			step.Error = err.Error()
			result.Steps = append(result.Steps, step)
			notify(step)
			result.Status = "failed"
			result.Error = fmt.Sprintf("节点「%s」执行失败：%v", node.Name, err)
			result.DurationMs = time.Since(started).Milliseconds()
			return result, nil
		}
		step.Status = "completed"
		step.Output = output
		outputs[node.ID] = output
		result.Steps = append(result.Steps, step)
		notify(step)
	}
	// 汇总输出：把各节点产物按顺序拼成一份可直接阅读的结果。
	result.Output = trialSummary(result.Steps)
	result.DurationMs = time.Since(started).Milliseconds()
	return result, nil
}

// trialNode 调模型跑单个 Agent 节点：提示词 = Agent 提示词 + 常驻上下文 + 输出格式，
// 用户输入 = 试运行输入 + 变量 + 上游节点输出。
func (a *Service) trialNode(ctx context.Context, data Data, node Node, input string, variables map[string]string, outputs map[string]string, model string) (string, error) {
	agent, exists := data.Configs[node.Agent]
	if !exists || agent.Kind != "agent" {
		return "", errors.New("节点未绑定可用的 Agent")
	}
	if agent.Executor != "model" {
		return "", fmt.Errorf("试运行只支持「OpenAI 兼容模型」执行器，当前执行器为 %s", agent.Executor)
	}
	prompt := agent.Prompt
	if bound := data.Assistant.BoundSkills(agent.SkillIDs); len(bound) > 0 {
		var skills strings.Builder
		for _, skill := range bound {
			fmt.Fprintf(&skills, "\n\n## 技能：%s\n%s", skill.Name, skill.Content)
		}
		prompt += skills.String()
	}
	prompt = strings.Join([]string{prompt, agent.Context["always"], trialOutputHint(agent.OutputSchema)}, "\n")

	var user strings.Builder
	fmt.Fprintf(&user, "## 试运行输入\n%s\n", input)
	if len(variables) > 0 {
		user.WriteString("\n## 变量\n")
		keys := make([]string, 0, len(variables))
		for key := range variables {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			fmt.Fprintf(&user, "- %s：%s\n", key, variables[key])
		}
	}
	if len(node.Needs) > 0 {
		user.WriteString("\n## 上游节点输出\n")
		for _, need := range node.Needs {
			if text := strings.TrimSpace(outputs[need]); text != "" {
				fmt.Fprintf(&user, "\n### %s\n%s\n", need, text)
			}
		}
	}
	callCtx, cancel := context.WithTimeout(ctx, trialNodeTimeout)
	defer cancel()
	name := strings.TrimSpace(model)
	if name == "" {
		name = agent.Model
	}
	return a.Model(callCtx, name, prompt, user.String())
}

// trialOrder 按 needs 拓扑排序；节点依赖缺失或成环时直接报错，避免静默跳节点。
func trialOrder(nodes []Node) ([]Node, error) {
	index := make(map[string]int, len(nodes))
	for i, node := range nodes {
		index[node.ID] = i
	}
	done := make(map[string]bool, len(nodes))
	ordered := make([]Node, 0, len(nodes))
	for len(ordered) < len(nodes) {
		progressed := false
		for _, node := range nodes {
			if done[node.ID] {
				continue
			}
			ready := true
			for _, need := range node.Needs {
				if _, exists := index[need]; !exists {
					return nil, fmt.Errorf("节点「%s」依赖的 %s 不存在", node.Name, need)
				}
				if !done[need] {
					ready = false
					break
				}
			}
			if !ready {
				continue
			}
			done[node.ID] = true
			ordered = append(ordered, node)
			progressed = true
		}
		if !progressed {
			return nil, errors.New("节点依赖形成循环，无法试运行")
		}
	}
	return ordered, nil
}

func trialSkipReason(node Node) string {
	switch node.Kind {
	case "approval":
		return "试运行跳过人工审批节点（不产生审批记录）"
	case "gate":
		return "试运行跳过预检门禁（不校验闸门策略）"
	case "deploy":
		return "试运行跳过发布节点（不会触发外部发布任务）"
	case "post-test":
		return "试运行跳过发布后验证（不会访问目标环境）"
	case "archive":
		return "试运行跳过归档节点（不生成报告与草稿 PR）"
	}
	return "试运行跳过该节点"
}

func trialOutputHint(schema string) string {
	if strings.TrimSpace(schema) == "" {
		return "输出格式：用简洁的 Markdown 说明结论、依据与风险。"
	}
	return "输出格式：" + schema + "。用 Markdown 组织，先给结论再给依据。"
}

func trialSummary(steps []TrialStep) string {
	var text strings.Builder
	for _, step := range steps {
		status := map[string]string{"completed": "完成", "failed": "失败", "skipped": "跳过"}[step.Status]
		if status == "" {
			status = step.Status
		}
		fmt.Fprintf(&text, "## %s（%s）\n\n", step.Name, status)
		switch {
		case step.Error != "":
			fmt.Fprintf(&text, "%s\n\n", step.Error)
		case strings.TrimSpace(step.Output) != "":
			fmt.Fprintf(&text, "%s\n\n", strings.TrimSpace(step.Output))
		default:
			text.WriteString("（无输出）\n\n")
		}
	}
	return strings.TrimSpace(text.String())
}
