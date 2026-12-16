package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"openiter/internal/model"
)

var (
	safeCommand   = regexp.MustCompile(`^[a-zA-Z0-9_./: -]+$`)
	checkedTask   = regexp.MustCompile(`(?m)^\s*[-*+]\s+\[[xX]\]`)
	uncheckedTask = regexp.MustCompile(`(?m)^\s*[-*+]\s+\[ \]`)
)

type RunnerRequest struct {
	RunID     string            `json:"runId"`
	NodeID    string            `json:"nodeId"`
	Attempt   int               `json:"attempt"`
	Kind      string            `json:"kind"`
	Command   string            `json:"command"`
	Workspace string            `json:"workspace"`
	Topology  string            `json:"topology"`
	Intent    Intent            `json:"intent"`
	Artifacts map[string]string `json:"artifacts"`
	Settings  any               `json:"settings"`
	Config    map[string]any    `json:"config,omitempty"`
}

type RunnerResponse struct {
	OK        bool              `json:"ok"`
	Output    string            `json:"output"`
	Logs      string            `json:"logs,omitempty"`
	Error     string            `json:"error,omitempty"`
	Duration  int64             `json:"durationMs,omitempty"`
	Artifacts map[string]string `json:"artifacts,omitempty"`
}

type LocalExecutor struct {
	WorkDir     string
	Allowlist   []string
	MaxDuration time.Duration
}

func (e *LocalExecutor) Execute(ctx context.Context, req RunnerRequest) RunnerResponse {
	start := time.Now()
	if !safeCommand.MatchString(req.Command) || strings.TrimSpace(req.Command) == "" {
		return RunnerResponse{Error: "阶段命令包含非法字符"}
	}
	if len(e.Allowlist) > 0 {
		allowed := false
		for _, prefix := range e.Allowlist {
			if strings.HasPrefix(req.Command, prefix) {
				allowed = true
				break
			}
		}
		if !allowed {
			return RunnerResponse{Error: "阶段命令不在白名单内"}
		}
	}
	workspace := req.Workspace
	if workspace == "" {
		workspace = e.WorkDir
	}
	if workspace == "" {
		return RunnerResponse{Error: "未配置执行工作目录"}
	}
	if err := os.MkdirAll(workspace, 0700); err != nil {
		return RunnerResponse{Error: "无法创建工作目录"}
	}
	parts := strings.Fields(req.Command)
	if len(parts) == 0 {
		return RunnerResponse{Error: "空命令"}
	}
	execCtx, cancel := context.WithTimeout(ctx, e.MaxDuration)
	defer cancel()
	cmd := exec.CommandContext(execCtx, parts[0], parts[1:]...)
	cmd.Dir = workspace
	cmd.Env = append(os.Environ(), "OPENITER_RUN_ID="+req.RunID, "OPENITER_NODE_ID="+req.NodeID)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	output := stdout.String()
	logs := stderr.String()
	if err != nil {
		return RunnerResponse{OK: false, Output: output, Logs: logs, Error: err.Error(), Duration: time.Since(start).Milliseconds()}
	}
	if strings.TrimSpace(output) == "" {
		output = fmt.Sprintf("命令 %s 执行完成，无标准输出", req.Command)
	}
	return RunnerResponse{OK: true, Output: output, Logs: logs, Duration: time.Since(start).Milliseconds()}
}

func WriteWorktree(run Run, step Step, workspace string, artifacts map[string]string) (string, error) {
	dir := filepath.Join(workspace, "work", run.ID, step.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	var text strings.Builder
	fmt.Fprintf(&text, "# %s\n\n- 运行：%s\n- 工作项：%s\n- 验收：%s\n", step.Name, run.ID, run.Intent.Title, run.Intent.Acceptance)
	for key, value := range artifacts {
		fmt.Fprintf(&text, "\n## %s\n\n%s\n", key, value)
	}
	path := filepath.Join(dir, "context.md")
	if err := os.WriteFile(path, []byte(text.String()), 0600); err != nil {
		return "", err
	}
	return dir, nil
}

func (a *Service) MCPSidecarConfig(run Run, step Step, configs map[string]Config) map[string]any {
	agent := configs[step.Agent]
	servers := map[string]any{}
	for _, binding := range agent.Bindings {
		config := configs[binding]
		servers[binding] = map[string]any{"type": "remote", "url": os.Getenv(config.Endpoint), "headers": map[string]string{"Authorization": "Bearer " + os.Getenv(config.AuthRef)}}
	}
	return map[string]any{"mcp": servers, "agent": "build", "prompt": agent.Prompt, "permission": map[string]string{"bash": "allow", "push": "deny", "merge": "deny"}}
}

func frameworkArtifact(command string) string {
	switch command {
	case "/speckit.constitution":
		return "constitution.md"
	case "/speckit.specify", "/speckit.clarify":
		return "spec.md"
	case "/speckit.plan":
		return "plan.md"
	case "/speckit.analyze":
		return "analysis.md"
	case "/speckit.tasks", "/speckit.implement":
		return "tasks.md"
	case "/speckit.converge":
		return "report.json"
	case "grill-me":
		return "retrospective.md"
	default:
		return ""
	}
}

func (a *Service) CallRunner(ctx context.Context, config Config, run Run, step Step, artifacts map[string]string, settings any) (string, error) {
	return a.callRunner(ctx, config, run, step, artifacts, settings, "")
}

func (a *Service) callRunner(ctx context.Context, config Config, run Run, step Step, artifacts map[string]string, settings any, requiredArtifact string) (string, error) {
	// 本机 CLI 执行器没有 HTTP 端点：直接在所选项目目录里跑编码 Agent，
	// 与聊天输入框的执行器走同一条链路（RunChatExecutor），不再要求配置端点。
	if model.IsCLIExecutor(config) {
		return a.runCLIExecutorStep(ctx, config, run, step, artifacts, settings)
	}
	address := os.Getenv(config.Endpoint)
	if address == "" {
		return "", fmt.Errorf("节点 %s 执行端点未配置", step.Name)
	}
	token := os.Getenv(config.AuthRef)
	topology := config.Role
	if config.Role == "local-direct" {
		topology = "local-direct"
	}
	workspace := ""
	if topology == "local-direct" {
		workspace = config.Target
	}
	dir, err := WriteWorktree(run, step, workspace, artifacts)
	if err != nil {
		return "", err
	}
	req := RunnerRequest{RunID: run.ID, NodeID: step.ID, Attempt: step.Attempts, Kind: step.Kind, Command: step.Command, Workspace: dir, Topology: topology, Intent: run.Intent, Artifacts: artifacts, Settings: settings, Config: a.MCPSidecarConfig(run, step, nil)}
	var response RunnerResponse
	start := time.Now()
	err = a.Call(ctx, address, http.MethodPost, token, req, &response)
	if err != nil {
		return "", err
	}
	if response.Logs != "" {
		a.AppendLog(run.ID, step.ID, "runner", response.Logs)
	}
	a.RecordToolCall(run.ID, step.ID, "runner", map[string]any{"topology": topology, "command": step.Command}, response.Output, response.Duration)
	if !response.OK {
		return response.Output, errors.New(response.Error)
	}
	if requiredArtifact != "" {
		content := strings.TrimSpace(response.Artifacts[requiredArtifact])
		if content == "" {
			return response.Output, fmt.Errorf("执行端未返回必需产物 %s", requiredArtifact)
		}
		if len(content) > 48<<10 {
			return response.Output, fmt.Errorf("产物 %s 超过 48 KiB", requiredArtifact)
		}
		if step.Command == "/speckit.implement" && (!checkedTask.MatchString(content) || uncheckedTask.MatchString(content)) {
			return response.Output, errors.New("Spec Kit 任务清单仍有未完成项")
		}
		if step.Command == "/speckit.converge" {
			if err := saveSpecKitEvidence(run, step, response.Artifacts); err != nil {
				return response.Output, err
			}
		}
		response.Output = strings.TrimSpace(response.Output + "\n\n## " + requiredArtifact + "\n\n" + content)
	}
	if strings.TrimSpace(response.Output) == "" {
		return "", errors.New("执行端未返回产物")
	}
	a.RecordUsage(run.Space, run.ID, int(time.Since(start).Minutes()), 0)
	return response.Output, nil
}

// runCLIExecutorStep 把工作流的 Agent 节点交给本机 CLI 执行器：
// 在所选项目目录里跑编码 Agent，把结果写回产物与日志。
// 执行器缺少可执行文件时给出安装提示，而不是「端点未配置」这种误导性错误。
func (a *Service) runCLIExecutorStep(ctx context.Context, config model.Config, run Run, step Step, artifacts map[string]string, settings any) (string, error) {
	projectDir, err := a.localWorkspaceForRun(run)
	if err != nil {
		return "", err
	}
	spec, ok := model.LookupCLIExecutor(config.ID)
	if !ok {
		return "", fmt.Errorf("未知的本机执行器：%s", config.ID)
	}
	if _, err := exec.LookPath(pluginBinary(spec.Env, spec.Binary)); err != nil {
		return "", fmt.Errorf("未找到 %s，请先在「能力中心 → 执行器」安装，或配置 %s", spec.Name, spec.Env)
	}
	prompt := buildCLIExecutorStepPrompt(run, step, artifacts, settings)
	permission := "sandbox"
	if run.ApprovalMode == "full_access" {
		permission = "full"
	}
	output, err := runChatExecutor(ctx, config.ID, projectDir.ProjectDir, prompt, permission, nil)
	if err != nil {
		a.AppendLog(run.ID, step.ID, "executor:"+config.ID, err.Error())
		return output, err
	}
	a.AppendLog(run.ID, step.ID, "executor:"+config.ID, output)
	a.RecordToolCall(run.ID, step.ID, "executor", map[string]any{"executor": config.ID, "command": step.Command}, output, 0)
	if strings.TrimSpace(output) == "" {
		return "", errors.New("执行器未返回文字结果")
	}
	return output, nil
}

// buildCLIExecutorStepPrompt 把任务意图、验收标准、阶段与上游产物拼成执行器提示词，
// 让 CLI 拿到与流水线阶段等价的上下文。
func buildCLIExecutorStepPrompt(run Run, step Step, artifacts map[string]string, settings any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 任务：%s\n\n", run.Intent.Title)
	if run.Intent.Description != "" {
		fmt.Fprintf(&b, "## 需求\n%s\n\n", run.Intent.Description)
	}
	if run.Intent.Acceptance != "" {
		fmt.Fprintf(&b, "## 验收标准\n%s\n\n", run.Intent.Acceptance)
	}
	fmt.Fprintf(&b, "## 当前阶段\n%s", step.Name)
	if step.Command != "" {
		fmt.Fprintf(&b, "（命令：%s）", step.Command)
	}
	b.WriteString("\n\n")
	if settings != nil {
		if m, ok := settings.(map[string]any); ok {
			if agent, ok := m["agent"].(Config); ok && agent.Prompt != "" {
				fmt.Fprintf(&b, "## 角色要求\n%s\n\n", agent.Prompt)
			}
		}
	}
	if len(artifacts) > 0 {
		b.WriteString("## 上游产物\n")
		keys := make([]string, 0, len(artifacts))
		for key := range artifacts {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			fmt.Fprintf(&b, "\n### %s\n%s\n", key, strings.TrimSpace(artifacts[key]))
		}
		b.WriteString("\n")
	}
	b.WriteString("完成后请说明：改了哪些文件、如何验证、还有哪些未解决风险。")
	return b.String()
}

func (a *Service) AppendLog(runID, node, source, message string) {
	_ = a.Update(func(d *Data) error {
		appendLog(d, runID, node, source, message)
		return nil
	})
}

func appendLog(d *Data, runID, node, source, message string) {
	item := ExecutionLog{ID: id(), RunID: runID, Node: node, Level: "info", Source: source, Message: message, Space: d.Runs[runID].Space, At: time.Now().UTC()}
	d.Logs[item.ID] = item
}

func (a *Service) RecordToolCall(runID, node, tool string, args map[string]any, result string, duration int64) {
	data, err := a.Data()
	if err != nil {
		return
	}
	run := data.Runs[runID]
	_ = a.Update(func(d *Data) error {
		item := ToolCallRecord{ID: id(), RunID: runID, Node: node, Tool: tool, Arguments: args, Result: result, Duration: duration, Space: run.Space, At: time.Now().UTC()}
		d.ToolCalls[item.ID] = item
		return nil
	})
}

func DecodeRunnerResponse(body io.Reader) RunnerResponse {
	var response RunnerResponse
	_ = json.NewDecoder(body).Decode(&response)
	return response
}
