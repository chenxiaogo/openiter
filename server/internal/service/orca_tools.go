package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"openiter/internal/model"
)

// Orca 工具直调：在看板页面上直接调用本地 OpenCode 的能力，
// 不用先建任务再等执行器跑完，适合「快速看一眼 / 改一处」的小操作。
// 全部走 opencode run --format json，与执行器链路同一套解析。

// OrcaToolSpec 是一个可直调的本地工具。
type OrcaToolSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Icon 是前端图标名。
	Icon string `json:"icon,omitempty"`
	// NeedsProject 为 true 时必须先选项目目录。
	NeedsProject bool `json:"needsProject"`
}

// OrcaToolCall 是执行一次工具调用的入参。
type OrcaToolCall struct {
	Tool    string `json:"tool"`
	IssueID string `json:"issueId,omitempty"`
	// ProjectID 指定项目目录；留空用最近登记的项目。
	ProjectID string `json:"projectId,omitempty"`
	// Prompt 是工具的输入（问题、路径、指令）。
	Prompt string `json:"prompt"`
	// Agent 指定 opencode 的子代理（如 plan / build）；留空用默认。
	Agent string `json:"agent,omitempty"`
	// TimeoutSeconds 超时；留空 120 秒。
	TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
}

// OrcaToolResult 是工具执行结果。
type OrcaToolResult struct {
	Tool       string                    `json:"tool"`
	ProjectID  string                    `json:"projectId,omitempty"`
	ArtifactID string                    `json:"artifactId,omitempty"`
	Output     string                    `json:"output"`
	Tools      []model.ChatExecutionTool `json:"tools,omitempty"`
	Seconds    float64                   `json:"seconds"`
}

// orcaTools 是工具目录：只放「平台已有上下文 + opencode 能直接做」的事。
func orcaTools() []OrcaToolSpec {
	return []OrcaToolSpec{
		{ID: "explain", Name: "解释代码", Description: "对指定文件或目录的实现做逐段讲解", Icon: "book-open", NeedsProject: true},
		{ID: "review", Name: "审查改动", Description: "审查当前未提交的 diff，给出问题清单与建议", Icon: "check-circle", NeedsProject: true},
		{ID: "test", Name: "跑测试", Description: "运行项目测试并总结失败原因", Icon: "activity", NeedsProject: true},
		{ID: "plan", Name: "拆解方案", Description: "先给实现计划，不动代码（用 opencode plan 代理）", Icon: "workflow", NeedsProject: true},
		{ID: "fix", Name: "修复问题", Description: "按描述直接修改代码（需要项目目录）", Icon: "bolt", NeedsProject: true},
		{ID: "ask", Name: "自由提问", Description: "带项目上下文的问答", Icon: "message", NeedsProject: false},
	}
}

// OrcaTools 返回可直调的工具目录。
func (a *Service) OrcaTools() []OrcaToolSpec { return orcaTools() }

// RunOrcaTool 直调本地 opencode：小超时、JSON 事件流解析、产物不入库。
func (a *Service) RunOrcaTool(ctx context.Context, user model.User, in OrcaToolCall) (OrcaToolResult, error) {
	specs := orcaTools()
	var spec *OrcaToolSpec
	for index := range specs {
		if specs[index].ID == strings.TrimSpace(in.Tool) {
			spec = &specs[index]
			break
		}
	}
	if spec == nil {
		return OrcaToolResult{}, errors.New("未知工具：" + in.Tool)
	}
	in.Prompt = strings.TrimSpace(in.Prompt)
	if in.Prompt == "" {
		return OrcaToolResult{}, errors.New("请填写工具输入")
	}
	binary, err := executorBinary("opencode")
	if err != nil {
		return OrcaToolResult{}, err
	}
	// ask 不需要项目目录；其余工具必须先选项目。
	directory := ""
	if spec.NeedsProject {
		project, err := a.SelectedChatProject(user, in.ProjectID)
		if err != nil {
			return OrcaToolResult{}, err
		}
		if project.ProjectDir == "" {
			return OrcaToolResult{}, errors.New("请先选择项目目录")
		}
		directory = project.ProjectDir
		in.ProjectID = project.ID
	}
	// 按工具类型给不同指令前缀，让 opencode 的回答更聚焦。
	prompt := orcaToolPrompt(spec.ID, in.Prompt)
	args := []string{"run", "--pure", "--format", "json"}
	if directory != "" {
		args = append(args, "--dir", directory)
	}
	if agent := strings.TrimSpace(in.Agent); agent != "" && spec.ID == "plan" {
		args = append(args, "--agent", agent)
	}
	args = append(args, prompt)

	timeout := time.Duration(in.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, binary, args...)
	if directory != "" {
		cmd.Dir = directory
	}
	cmd.Env = append(os.Environ(), "OPENCODE_PERMISSION="+opencodePermission("sandbox"))
	progress := &chatProgressBuffer{}
	stdout := chatCLIOutput{executor: "opencode", progress: progress}
	var stderr limitedOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	runErr := cmd.Run()
	output, outputErr := stdout.finish()
	if runErr == nil {
		runErr = outputErr
	} else if strings.TrimSpace(output) == "" {
		output = strings.TrimSpace(stderr.String())
	}
	if runErr != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return OrcaToolResult{}, fmt.Errorf("工具执行超时（%s）", timeout)
		}
		if runCtx.Err() != nil {
			return OrcaToolResult{}, runCtx.Err()
		}
		if strings.TrimSpace(output) != "" {
			return OrcaToolResult{}, fmt.Errorf("opencode 执行失败：%w\n%s", runErr, output)
		}
		return OrcaToolResult{}, fmt.Errorf("opencode 执行失败：%w", runErr)
	}
	snapshot := progress.Snapshot()
	result := OrcaToolResult{
		Tool: spec.ID, ProjectID: in.ProjectID,
		Output: strings.TrimSpace(output), Tools: snapshot.Tools,
		Seconds: time.Since(start).Seconds(),
	}
	in.IssueID = strings.TrimSpace(in.IssueID)
	if in.IssueID != "" && result.Output != "" {
		artifact, err := a.SaveWorkArtifact(user, "", model.WorkArtifact{
			IssueID: in.IssueID, Name: "Orca 执行结果 · " + spec.ID,
			ContentType: "text/markdown", Content: truncate(result.Output, 120000),
		})
		if err != nil {
			return OrcaToolResult{}, fmt.Errorf("Orca 已执行，但任务产物归档失败：%w", err)
		}
		result.ArtifactID = artifact.ID
		_, _ = a.AddWorkComment(user, in.IssueID, "Orca", "agent", "Orca 工具「"+spec.ID+"」的执行结果已归档为任务产物「"+artifact.Name+"」。")
	}
	return result, nil
}

// orcaToolPrompt 按工具类型包装输入。
func orcaToolPrompt(tool, input string) string {
	switch tool {
	case "explain":
		return "请解释以下代码或目录的实现，逐段说明职责、依赖与注意点，不要修改任何文件：\n\n" + input
	case "review":
		return "请审查当前工作区未提交的改动（git diff），按严重程度列出问题与修改建议，不要修改文件：\n\n补充关注点：" + input
	case "test":
		return "请运行本项目的测试命令，汇总通过/失败结果；如失败，定位原因并给出修复建议，不要大改代码：\n\n" + input
	case "plan":
		return "请只输出实现计划（步骤、涉及文件、风险与验收标准），不要修改任何文件：\n\n" + input
	case "fix":
		return "请按以下描述直接修改代码，保持最小改动并说明改了哪些文件：\n\n" + input
	}
	return input
}

// executorBinary 解析 opencode 可执行文件路径。
func executorBinary(id string) (string, error) {
	if _, ok := lookupChatExecutorSpec(id); !ok {
		return "", errors.New("未知执行器：" + id)
	}
	binary := pluginBinary("OPENITER_OPENCODE_BIN", "opencode")
	if resolved, err := exec.LookPath(binary); err == nil {
		return resolved, nil
	}
	return "", errors.New("未找到 opencode 命令，请先安装：curl -fsSL https://opencode.ai/install | bash")
}

// OrcaProjectSummary 是「项目速览」：供工具调用前快速了解项目状态。
type OrcaProjectSummary struct {
	ProjectID string `json:"projectId,omitempty"`
	Name      string `json:"name,omitempty"`
	Branch    string `json:"branch,omitempty"`
	// Dirty 是未提交文件数。
	Dirty int    `json:"dirty,omitempty"`
	Error string `json:"error,omitempty"`
}

// OrcaProjectStatus 读取项目当前分支与未提交改动数（本地 git，无外部依赖）。
func (a *Service) OrcaProjectStatus(user model.User, projectID string) (OrcaProjectSummary, error) {
	project, err := a.SelectedChatProject(user, projectID)
	if err != nil {
		return OrcaProjectSummary{}, err
	}
	summary := OrcaProjectSummary{ProjectID: project.ID, Name: project.Name}
	if project.ProjectDir == "" {
		summary.Error = "项目没有登记目录"
		return summary, nil
	}
	if branch, err := gitOutput(project.ProjectDir, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		summary.Branch = branch
	}
	if status, err := gitOutput(project.ProjectDir, "status", "--porcelain"); err == nil {
		summary.Dirty = len(strings.Split(strings.TrimSpace(status), "\n"))
		if strings.TrimSpace(status) == "" {
			summary.Dirty = 0
		}
	}
	return summary, nil
}

// PromoteOrcaToolResult 把工具直调的输出转正：存为任务 Issue 或产物，进入正式流程。
func (a *Service) PromoteOrcaToolResult(ctx context.Context, user model.User, result OrcaToolResult, target string) (string, error) {
	output := strings.TrimSpace(result.Output)
	if output == "" {
		return "", errors.New("没有可转正的输出")
	}
	switch target {
	case "issue":
		issue, err := a.SaveWorkIssue(user, "", WorkIssueInput{
			Title:    "工具直调：" + result.Tool,
			Body:     output,
			Assignee: "opencode",
		})
		if err != nil {
			return "", err
		}
		return issue.ID, nil
	case "artifact":
		artifact, err := a.SaveWorkArtifact(user, "", model.WorkArtifact{
			Name:        "工具直调 · " + result.Tool,
			ContentType: "text/markdown",
			Content:     output,
		})
		if err != nil {
			return "", err
		}
		return artifact.ID, nil
	}
	return "", errors.New("转正目标无效")
}

// OrcaOpenInCLI 生成在本地终端打开 opencode 的命令行，用户复制到终端即可接管会话。
// 这是 Chat↔CLI 切换的 Web 端形态：平台把上下文拼好，终端里跑原生 CLI。
func OrcaOpenInCLI(projectDir, sessionID string) string {
	dir := projectDir
	if dir == "" {
		dir = "."
	}
	if sessionID != "" {
		return fmt.Sprintf("cd %s && opencode run --session %s", filepath.ToSlash(dir), sessionID)
	}
	return fmt.Sprintf("cd %s && opencode", filepath.ToSlash(dir))
}
