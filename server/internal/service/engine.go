package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"openiter/internal/model"
)

var ErrIdle = errors.New("运行无需调度")

const maxParallelNodes = 4

func (a *Service) Advance(id string) {
	for {
		var run Run
		var configs map[string]Config
		var batch []int
		var approval *Step
		err := a.Update(func(data *Data) error {
			run = data.Runs[id]
			if run.Status != "running" || slices.ContainsFunc(run.Steps, func(s Step) bool { return s.Status == "running" }) {
				return ErrIdle
			}
			configs = data.Configs
			batch = readyBatch(run, configs)
			if len(batch) == 0 {
				run.Status = "completed"
				if slices.ContainsFunc(run.Steps, func(s Step) bool { return s.Status != "completed" && s.Status != "skipped" }) {
					run.Status = "failed"
				}
				run.Record("", "工作流状态更新为 "+run.Status)
			} else {
				for _, index := range batch {
					step := &run.Steps[index]
					step.Started = time.Now().UTC()
					if step.Kind == "approval" {
						batch = nil
						manual := isProdApproval(run, *step) || requiresArchitectureReview(run, *step)
						if !manual && run.ApprovalMode == "full_access" {
							step.Status = "skipped"
							run.Record(step.ID, "全权执行模式，审批已自动放行")
						} else if !manual && !GateAllowedWith(run, *step, data.GatePolicies) {
							step.Status = "skipped"
							run.Record(step.ID, "闸门策略允许自动放行")
						} else {
							step.Status, run.Status = "waiting", "waiting"
							approval = step
							run.Record(step.ID, "等待人工审批")
						}
						break
					}
					step.Attempts++
					step.Status = "running"
					run.Record(step.ID, fmt.Sprintf("开始执行，第 %d 次尝试", step.Attempts))
				}
			}
			data.Runs[id] = run
			if run.Status == "completed" || run.Status == "failed" {
				a.finalizeRunData(data, run)
			}
			return nil
		})
		if err != nil {
			if !errors.Is(err, ErrIdle) {
				log.Printf("调度 %s: %v", id, err)
			}
			return
		}
		if approval != nil {
			go a.PushApproval(run, *approval)
			return
		}
		if run.Status != "running" {
			a.finishExternalDelivery(run)
			return
		}
		var work sync.WaitGroup
		for _, index := range batch {
			work.Add(1)
			go func() {
				defer work.Done()
				a.executeStep(run, index, configs)
			}()
		}
		work.Wait()
	}
}

// isProdApproval 判断是否生产发布二次审批：即使全权执行也必须人工确认。
func isProdApproval(run Run, step Step) bool {
	return run.Environment == "prod" && strings.HasPrefix(step.ID, "prod-")
}

func requiresArchitectureReview(run Run, step Step) bool {
	return step.ID == "g1" && run.WorkIssueID != "" && run.Workflow == model.FeatureDeliveryWorkflow &&
		slices.ContainsFunc(run.Steps, func(node Step) bool { return node.ID == "architecture" && node.Status == "completed" })
}

func readyBatch(run Run, configs map[string]Config) []int {
	steps := make(map[string]Step, len(run.Steps))
	for _, step := range run.Steps {
		steps[step.ID] = step
	}
	resolved := make(map[string]bool, len(steps))
	var satisfied func(string) bool
	satisfied = func(id string) bool {
		if done, seen := resolved[id]; seen {
			return done
		}
		step := steps[id]
		resolved[id] = false
		resolved[id] = step.Status == "completed" || (step.Status == "skipped" && !slices.ContainsFunc(step.Needs, func(parent string) bool { return !satisfied(parent) }))
		return resolved[id]
	}
	var batch []int
	for i, step := range run.Steps {
		if step.Status != "pending" || slices.ContainsFunc(step.Needs, func(parent string) bool { return !satisfied(parent) }) {
			continue
		}
		agent := configs[step.Agent]
		parallel := step.Kind == "agent" && (run.Mode == "demo" || (agent.Executor == "model" && builtinStage(run, step, agent) == "" && frameworkArtifact(step.Command) == ""))
		if !parallel {
			if len(batch) == 0 {
				return []int{i}
			}
			break
		}
		batch = append(batch, i)
		if len(batch) == maxParallelNodes {
			break
		}
	}
	return batch
}

func (a *Service) executeStep(run Run, next int, configs map[string]Config) {
	step := run.Steps[next]
	output, executionErr := a.Execute(run, step, configs)
	var files []string
	if builtinStage(run, step, configs[step.Agent]) != "" || (step.Command == "/speckit.converge" && executionErr == nil) {
		for _, name := range []string{"report.json", "source.patch"} {
			if _, err := PluginArtifact(run.ID, step, name); err == nil {
				files = append(files, name)
			}
		}
	}
	var rollbackResult string
	var rollbackErr error
	env := configs[run.Environment]
	shouldRollback := executionErr != nil && step.Kind == "post-test" && run.Mode == "live" && env.RollbackJob != "" && slices.ContainsFunc(run.Steps, func(s Step) bool {
		return s.Kind == "deploy" && s.Status == "completed"
	})
	if shouldRollback {
		if os.Getenv("OPENITER_JENKINS_ENABLED") != "" {
			rollbackResult, rollbackErr = a.RollbackExecute(run)
		} else {
			ctx, cancel := context.WithTimeout(a.Shutdown, 120*time.Second)
			rollback := Step{Node: Node{ID: step.ID + "-rollback", Name: "回滚", Kind: "rollback"}}
			rollbackResult, rollbackErr = a.CallRunner(ctx, configs[env.Integration], run, rollback, UpstreamArtifacts(run, step), env)
			cancel()
		}
	}
	err := a.Update(func(data *Data) error {
		latest := data.Runs[run.ID]
		current := &latest.Steps[next]
		current.Finished = time.Now().UTC()
		current.Output = output
		current.Files = files
		current.Error = ""
		if executionErr == nil {
			current.Status = "completed"
			latest.Record(step.ID, "执行完成，产物已保存")
			if step.ID == "apply" || step.ID == "implement" {
				EnsureDraftPR(data, latest)
			}
		} else {
			current.Error = executionErr.Error()
			current.Status = "failed"
			latest.Record(step.ID, ClassifyFailure(current.Error)+"："+current.Error)
			if shouldRollback {
				key := latest.ID + "|rollback"
				item := Deployment{ID: key, RunID: latest.ID, Job: env.RollbackJob, Env: latest.Environment, Status: "rolled_back", Space: latest.Space, Started: step.Started, Finished: current.Finished}
				if rollbackErr != nil {
					item.Status = "rollback_failed"
					latest.Record(step.ID, "自动回滚失败："+rollbackErr.Error())
				} else {
					latest.Record(step.ID, "自动回滚完成："+rollbackResult)
					if os.Getenv("OPENITER_JENKINS_ENABLED") != "" {
						item.RollbackTo = rollbackResult
					}
				}
				data.Deployments[key] = item
			}
			agent := configs[step.Agent]
			if step.Kind == "agent" && agent.Executor == "model" && builtinStage(run, step, agent) == "" && frameworkArtifact(step.Command) == "" && current.Attempts <= agent.Retry {
				current.Status = "pending"
				latest.Record(step.ID, "等待自动重试")
			}
		}
		if step.Kind == "deploy" || (step.Kind == "post-test" && executionErr != nil) {
			RecordDeployment(data, latest, *current, current.Status)
		}
		// 真实调用记录：Agent 节点执行结果落一条调用边，并挂到任务的 Issue 上。
		// 上游 Agent 从 needs 对应的步骤取，重试时用同一 ID 覆盖，避免重复堆边。
		if step.Kind == "agent" && step.Agent != "" {
			caller := ""
			for _, needID := range step.Needs {
				for _, upstream := range latest.Steps {
					if upstream.ID == needID && upstream.Agent != "" {
						caller = upstream.Agent
						break
					}
				}
				if caller != "" {
					break
				}
			}
			callID := latest.ID + "|" + step.ID
			call := model.AgentCall{
				ID: callID, IssueID: latest.WorkIssueID, RunID: latest.ID, StepID: step.ID,
				Caller: caller, Callee: step.Agent, CallType: "workflow_step",
				Status: current.Status, Started: current.Started, Finished: current.Finished,
				Input: strings.Join(step.Needs, ","), Output: truncate(current.Output, 1200),
				Error: current.Error, Depth: 1,
			}
			if previous, ok := data.AgentCalls[callID]; ok {
				call.Started, call.ParentID, call.Depth = previous.Started, previous.ParentID, previous.Depth
			}
			data.AgentCalls[callID] = call
		}
		failed := !slices.ContainsFunc(latest.Steps, func(s Step) bool { return s.Status == "running" }) && slices.ContainsFunc(latest.Steps, func(s Step) bool { return s.Status == "failed" })
		if failed {
			latest.Status = "failed"
			latest.Record("", "工作流状态更新为 failed")
		}
		data.Runs[run.ID] = latest
		if failed {
			a.finalizeRunData(data, latest)
		}
		return nil
	})
	if err != nil {
		log.Printf("保存 %s 节点结果: %v", run.ID, err)
	}
}

func ClassifyFailure(message string) string {
	text := strings.ToLower(message)
	switch {
	case strings.Contains(text, "环境") || strings.Contains(text, "Endpoint") || strings.Contains(text, "连接"):
		return "环境故障"
	case strings.Contains(text, "用例") || strings.Contains(text, "test") || strings.Contains(text, "断言"):
		return "测试用例"
	default:
		return "代码缺陷"
	}
}

func (a *Service) FinishRun(run Run) {
	if err := a.Update(func(data *Data) error {
		a.finalizeRunData(data, run)
		return nil
	}); err != nil {
		log.Printf("保存 %s 工作流归档: %v", run.ID, err)
	}
	a.finishExternalDelivery(run)
}

// finalizeRunData 将本地产物和看板状态与调度终态一并提交。
func (a *Service) finalizeRunData(data *Data, run Run) {
	ensureArtifacts(data, run)
	EnsureDraftPR(data, run)
	collectEvidences(data, run)
	detectBaselineChange(data, run)
	a.syncWorkIssueWorkflowRun(data, run)
}

func (a *Service) finishExternalDelivery(run Run) {
	if run.Status == "completed" && run.Mode == "live" && !localDevelopmentRun(run) {
		if os.Getenv("OPENITER_GIT_ENABLED") != "" {
			if _, err := a.CreateMergeRequest(run); err != nil {
				a.AppendLog(run.ID, "archive", "git", "草稿 PR 未创建："+err.Error())
			}
		}
		if os.Getenv("OPENITER_TB_ENABLED") != "" {
			if err := a.TBWriteBack(run, "归档", os.Getenv("OPENITER_TB_WRITEBACK_ENABLED") == ""); err != nil {
				a.AppendLog(run.ID, "archive", "tb", "工单回写失败："+err.Error())
			}
		}
	}
}

func UpstreamArtifacts(run Run, step Step) map[string]string {
	steps := map[string]Step{}
	for _, s := range run.Steps {
		steps[s.ID] = s
	}
	result := map[string]string{}
	visited := map[string]bool{}
	var collect func(string)
	collect = func(id string) {
		if visited[id] {
			return
		}
		visited[id] = true
		parent := steps[id]
		if parent.Status == "completed" && parent.Output != "" {
			result[id] = parent.Output
		}
		for _, dependency := range parent.Needs {
			collect(dependency)
		}
	}
	for _, id := range step.Needs {
		collect(id)
	}
	return result
}

func (a *Service) Execute(run Run, step Step, configs map[string]Config) (string, error) {
	agent := configs[step.Agent]
	var agentMCPServers []model.MCPServer
	if step.Kind == "agent" {
		for _, skill := range agent.Skills {
			if skill.Enabled && strings.TrimSpace(skill.Content) != "" {
				agent.Prompt += "\n\n## 技能：" + skill.Name + "\n" + strings.TrimSpace(skill.Content)
			}
		}
		if len(agent.SkillIDs) > 0 || len(agent.MCPServerIDs) > 0 {
			data, err := a.Data()
			if err != nil {
				return "", fmt.Errorf("读取 Agent 能力：%w", err)
			}
			for _, skill := range data.Assistant.BoundSkills(agent.SkillIDs) {
				if strings.TrimSpace(skill.Content) != "" {
					agent.Prompt += "\n\n## 技能：" + skill.Name + "\n" + strings.TrimSpace(skill.Content)
				}
			}
			for _, serverID := range agent.MCPServerIDs {
				server, ok := data.MCPServers[serverID]
				if !ok || !server.Enabled {
					return "", fmt.Errorf("Agent 绑定的 MCP「%s」不存在或未启用", serverID)
				}
				agentMCPServers = append(agentMCPServers, server)
			}
		}
	}
	timeout := agent.Timeout
	if timeout == 0 {
		timeout = 120
	}
	action := builtinStage(run, step, agent)
	requiredArtifact := frameworkArtifact(step.Command)
	if (action != "" || (run.Mode == "live" && requiredArtifact != "")) && timeout < 600 {
		timeout = 600
	}
	ctx, cancel := context.WithTimeout(a.Shutdown, time.Duration(timeout)*time.Second)
	defer cancel()
	artifacts := UpstreamArtifacts(run, step)
	if !a.Demo && run.Mode == "live" && requiredArtifact != "" {
		framework, suffix := "spec-kit", "SPECKIT"
		if step.Command == "grill-me" {
			framework, suffix = "grill-me", "GRILL_ME"
		}
		executor := Config{Role: "container", Endpoint: "OPENITER_ENDPOINT_" + suffix, AuthRef: "OPENITER_SECRET_" + suffix}
		if os.Getenv(executor.Endpoint) == "" {
			return "", fmt.Errorf("请配置 %s 以执行 %s", executor.Endpoint, step.Command)
		}
		settings := map[string]any{"framework": framework, "requiredArtifact": requiredArtifact, "agent": agent, "mcpServers": agentMCPServers, "environment": configs[run.Environment]}
		return a.callRunner(ctx, executor, run, step, artifacts, settings, requiredArtifact)
	}
	if action != "" {
		if a.Demo {
			return "", errors.New("真实运行只能在正式模式下执行")
		}
		output, err := a.executePlugin(ctx, run, step, agent, action, artifacts, stepExecutor(configs, step, agent))
		if err == nil && action == "/opsx:archive" {
			output = ReportText(run, artifacts) + "\n## OpenSpec 归档\n\n" + output
		}
		return output, err
	}
	if step.Kind == "archive" {
		return ReportText(run, artifacts), nil
	}
	if a.Demo && run.Mode == "live" {
		return "", errors.New("真实运行只能在正式模式下执行")
	}
	if run.Mode == "demo" && !(step.Kind == "agent" && agent.Executor == "model" && os.Getenv("OPENITER_MODEL_URL") != "") {
		timer := time.NewTimer(450 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-timer.C:
		}
		return DemoOutput(run, step, artifacts), nil
	}
	environment := configs[run.Environment]
	switch step.Kind {
	case "mcp":
		data, err := a.Data()
		if err != nil {
			return "", fmt.Errorf("读取 MCP 配置失败：%w", err)
		}
		server, exists := data.MCPServers[step.Integration]
		if !exists || !server.Enabled {
			return "", errors.New("MCP 连接不存在或未启用")
		}
		if len(server.Tools) > 0 && !slices.Contains(server.Tools, step.Tool) {
			return "", errors.New("MCP 工具不在连接白名单中")
		}
		approved := false
		for _, parentID := range step.Needs {
			for _, decision := range run.Decisions {
				if decision.Node == parentID && decision.Approved {
					approved = true
					break
				}
			}
		}
		if !approved {
			return "", errors.New("MCP 写入或外部操作必须经过人工审批")
		}
		toolName := mcpToolName(server.Name, step.Tool)
		if risk, reason := AssessToolCallWithServers(toolName, step.Arguments, data.MCPServers); risk == "critical" {
			return "", errors.New("MCP 调用命中安全红线：" + reason)
		}
		return a.CallAssistantMCPTool(ctx, data, toolName, step.Arguments)
	case "agent":
		if agent.Kind != "agent" {
			return "", errors.New("Agent 配置不可用")
		}
		if agent.Executor == "model" {
			payload, _ := json.Marshal(map[string]any{"intent": run.Intent, "upstream": artifacts, "stage": step.Name, "command": step.Command, "context": step.Context})
			prompt := strings.Join([]string{agent.Prompt, agent.Context["always"], "输出格式：" + agent.OutputSchema}, "\n")
			return a.Model(ctx, agent.Model, prompt, string(payload))
		}
		integrations := make([]Config, 0, len(agent.Bindings))
		for _, binding := range agent.Bindings {
			integrations = append(integrations, configs[binding])
		}
		return a.CallRunner(ctx, stepExecutor(configs, step, agent), run, step, artifacts, map[string]any{"agent": agent, "integrations": integrations, "mcpServers": agentMCPServers, "environment": environment, "context": step.Context})
	case "gate":
		if strings.TrimSpace(run.Intent.Acceptance) == "" || len(artifacts) == 0 {
			return "", errors.New("预检失败，缺少验收标准或上游产物")
		}
		if step.ID == "precheck" {
			revision, _, err := verifiedPluginSource(run)
			if err != nil {
				return "", err
			}
			if revision != "" {
				return "预检通过：实施与自动化验证已完成，已保存验证后的变更补丁。", nil
			}
			for _, blocker := range []string{"未完成", "失败", "未勾选"} {
				for _, value := range artifacts {
					if strings.Contains(value, blocker) {
						return "", fmt.Errorf("预检拦截：上游产物包含「%s」", blocker)
					}
				}
			}
			return "预检通过：验收标准完整，上游产物无阻塞项，允许发起 MR", nil
		}
		return a.CallRunner(ctx, configs[environment.Integration], run, step, artifacts, environment)
	case "deploy":
		if environment.Job == "" {
			return "", errors.New("目标环境尚未绑定发布任务")
		}
		for _, candidate := range run.Steps {
			if candidate.Status == "pending" && builtinStage(run, candidate, configs[candidate.Agent]) == "playwright-post" {
				if _, _, err := playwrightPostSettings(run.Environment); err != nil {
					return "", err
				}
				break
			}
		}
		if os.Getenv("OPENITER_JENKINS_ENABLED") != "" {
			return a.JenkinsTrigger(ctx, run, step, environment.Job)
		}
		revision, patch, err := verifiedPluginSource(run)
		if err != nil {
			return "", err
		}
		if revision != "" {
			artifacts["source-revision.txt"], artifacts["source.patch"] = revision, patch
		}
		return a.CallRunner(ctx, configs[environment.Integration], run, step, artifacts, environment)
	case "post-test":
		return a.CallRunner(ctx, configs[environment.Integration], run, step, artifacts, environment)
	default:
		return "", errors.New("未知执行节点")
	}
}

func DemoOutput(run Run, step Step, artifacts map[string]string) string {
	title := "[演示] " + step.Name + "\n\n"
	switch step.Kind {
	case "gate":
		return title + fmt.Sprintf("验收标准已填写，上游产物 %d 项。真实 lint、单测和构建由执行端提供。", len(artifacts))
	case "deploy":
		return title + "目标环境：" + run.Environment + "\n演示版本：" + run.ID + "\n外部发布未触发。"
	case "post-test":
		return title + "演示验证已结束。真实环境、浏览器和接口未访问。"
	default:
		return title + "主题：" + run.Intent.Title + "\n需求：" + run.Intent.Description + "\n验收标准：" + run.Intent.Acceptance + "\n阶段命令：" + step.Command + "\n执行模式：本地演示"
	}
}

func ReportText(run Run, artifacts map[string]string) string {
	var text strings.Builder
	fmt.Fprintf(&text, "# %s\n\n- 运行：%s\n- 环境：%s\n- 执行模式：%s\n- 验收：%s\n", run.Intent.Title, run.ID, run.Environment, run.Mode, run.Intent.Acceptance)
	if target := run.LocalWorkspace; target != nil {
		fmt.Fprintf(&text, "- 本地工作区：%s\n- 测试：%s\n", target.Name, target.Test)
	}
	if run.Status == "failed" || run.Status == "rejected" {
		fmt.Fprintf(&text, "- 终态：%s\n", run.Status)
		for _, step := range run.Steps {
			if step.Error != "" {
				fmt.Fprintf(&text, "- %s：%s\n", step.Name, step.Error)
			}
		}
	}
	for _, decision := range run.Decisions {
		fmt.Fprintf(&text, "- 审批 %s：%s，通过=%t %s\n", decision.Node, decision.Actor, decision.Approved, decision.Reason)
	}
	for _, step := range run.Steps {
		if output := artifacts[step.ID]; output != "" {
			fmt.Fprintf(&text, "\n## %s\n\n%s\n", step.Name, output)
		}
	}
	return text.String()
}

func Endpoint(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", errors.New("执行端点缺失或格式无效")
	}
	return parsed.String(), nil
}

func (a *Service) Call(ctx context.Context, address, method, token string, payload any, output any) error {
	address, err := Endpoint(address)
	if err != nil {
		return err
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return errors.New("无法构造上游请求")
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := a.Client.Do(req)
	if err != nil {
		return errors.New("无法连接执行端点或请求超时")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("执行端点返回 HTTP %d", resp.StatusCode)
	}
	if output == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(output); err != nil {
		return errors.New("执行端响应格式无效或体积超限")
	}
	return nil
}

func (a *Service) Model(ctx context.Context, name, prompt, input string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	payload := map[string]any{"model": name, "temperature": 0.2, "max_tokens": 4096, "messages": []map[string]string{{"role": "system", "content": prompt}, {"role": "user", "content": input}}}
	content, err := a.CallChatCompletions(ctx, name, payload)
	if err != nil {
		return "", err
	}
	var response struct {
		Choices []struct{ Message struct{ Content string } }
	}
	if err := json.Unmarshal(content, &response); err != nil {
		return "", errors.New("模型响应格式无效")
	}
	if len(response.Choices) == 0 || strings.TrimSpace(response.Choices[0].Message.Content) == "" {
		return "", errors.New("模型未返回有效内容")
	}
	return response.Choices[0].Message.Content, nil
}

func EnforceDeployment(run *Run, configs map[string]Config) error {
	required := map[string]string{"g1": "approval", "g2": "approval", "cr": "approval", "precheck": "gate"}
	found := map[string]bool{}
	for _, step := range run.Steps {
		if required[step.ID] == step.Kind && step.Status != "skipped" {
			found[step.ID] = true
		}
	}
	for index := range run.Steps {
		step := &run.Steps[index]
		if step.Kind == "deploy" && step.Status != "skipped" {
			for _, key := range []string{"g1", "precheck", "g2", "cr"} {
				if !found[key] {
					return errors.New("发布流程需要 G1、预检、G2 和 CR 闸门")
				}
				if !slices.Contains(step.Needs, key) {
					step.Needs = append(step.Needs, key)
				}
			}
			if run.Environment == "prod" {
				key := "prod-" + step.ID
				needs := step.Needs
				step.Needs = []string{key}
				run.Steps = append(run.Steps, Step{Node: Node{ID: key, Name: "生产发布二次审批", Kind: "approval", Needs: needs}, Status: "pending"})
			}
		}
	}
	nodes := make([]Node, 0, len(run.Steps))
	for _, step := range run.Steps {
		nodes = append(nodes, step.Node)
	}
	return ValidateNodes(nodes, configs)
}

func (c *externalMCPClient) Call(ctx context.Context, address, token string, req MCPRequest) (MCPResponse, error) {
	payload, _ := json.Marshal(req)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(payload))
	if err != nil {
		return MCPResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.client.Do(httpReq)
	if err != nil {
		return MCPResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return MCPResponse{}, fmt.Errorf("MCP HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return MCPResponse{}, err
	}
	text := string(body)
	if strings.Contains(text, "data:") {
		scanner := bufio.NewScanner(strings.NewReader(text))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.HasPrefix(line, "data:") {
				text = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				break
			}
		}
	}
	var result MCPResponse
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return MCPResponse{}, errors.New("MCP 响应解析失败")
	}
	return result, nil
}
