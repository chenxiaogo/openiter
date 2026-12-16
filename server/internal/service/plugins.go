package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"openiter/internal/model"
)

const pluginOutputLimit = 48 << 10

// Plugin processes run in an isolated clone of an operator-configured, trusted project.
// Run input supplies intent and test context. Executables and config paths come from the operator.
func builtinStage(run Run, step Step, agent Config) string {
	if run.Mode != "live" {
		return ""
	}
	switch step.Command {
	case model.LocalCodeCommand, model.LocalTestCommand:
		if step.Kind == "agent" {
			return step.Command
		}
	case "/opsx:explore", "/opsx:propose", "/opsx:apply", "/opsx:verify":
		return step.Command
	}
	if step.Kind == "archive" {
		for _, item := range run.Steps {
			if item.Command == "/opsx:propose" && item.Status == "completed" {
				return "/opsx:archive"
			}
		}
	}
	if step.Kind == "agent" && agent.Executor == "playwright" && os.Getenv("OPENITER_ENDPOINT_PLAYWRIGHT") == "" {
		return "playwright"
	}
	if step.Kind == "post-test" {
		if os.Getenv("OPENITER_PLAYWRIGHT_POST_CONFIG") != "" {
			return "playwright-post"
		}
		for _, item := range run.Steps {
			if item.Command == "/opsx:verify" && item.Status == "completed" {
				return "playwright-post"
			}
		}
	}
	return ""
}

func localDevelopmentRun(run Run) bool {
	for _, step := range run.Steps {
		if step.Command == model.LocalCodeCommand || step.Command == model.LocalTestCommand {
			return true
		}
	}
	return false
}

type localWorkspace struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Aliases          []string `json:"aliases,omitempty"`
	ProjectDir       string   `json:"projectDir"`
	TestCommand      []string `json:"testCommand,omitempty"`
	PlaywrightConfig string   `json:"playwrightConfig,omitempty"`
	DeviceID         string   `json:"deviceId,omitempty"`
	OrgID            string   `json:"orgId,omitempty"`
	Space            string   `json:"space,omitempty"`
}

type LocalWorkspaceOption struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Test    string   `json:"test"`
	Aliases []string `json:"aliases,omitempty"`
}

func legacyLocalWorkspace() (localWorkspace, error) {
	project := os.Getenv("OPENITER_PROJECT_DIR")
	target := localWorkspace{ID: "default", Name: filepath.Base(project), ProjectDir: project}
	if raw := os.Getenv("OPENITER_LOCAL_TEST_COMMAND"); raw != "" {
		if json.Unmarshal([]byte(raw), &target.TestCommand) != nil || len(target.TestCommand) == 0 {
			return target, errors.New("OPENITER_LOCAL_TEST_COMMAND 须为非空的 JSON 参数数组")
		}
	} else {
		target.PlaywrightConfig = os.Getenv("OPENITER_PLAYWRIGHT_CONFIG")
	}
	return target, nil
}

func configuredLocalWorkspaces() ([]localWorkspace, error) {
	raw := os.Getenv("OPENITER_LOCAL_WORKSPACES")
	if raw == "" {
		target, err := legacyLocalWorkspace()
		if err != nil || target.ProjectDir == "" {
			return nil, err
		}
		return []localWorkspace{target}, nil
	}
	var targets []localWorkspace
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&targets); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("OPENITER_LOCAL_WORKSPACES 须为工作区 JSON 数组")
	}
	seen := make(map[string]bool, len(targets))
	for _, target := range targets {
		if !model.ValidID.MatchString(target.ID) || strings.TrimSpace(target.Name) == "" || seen[target.ID] {
			return nil, errors.New("本地工作区须有唯一有效 ID 和名称")
		}
		seen[target.ID] = true
	}
	return targets, nil
}

// projectWorkspace 把平台上登记的本机项目转成执行用的工作区描述。
func projectWorkspace(project model.LocalProject) localWorkspace {
	return localWorkspace{
		ID:               project.ID,
		Name:             project.Name,
		Aliases:          project.Aliases,
		ProjectDir:       project.ProjectDir,
		TestCommand:      project.TestCommand,
		PlaywrightConfig: project.PlaywrightConfig,
		OrgID:            project.OrgID,
		Space:            project.Space,
		DeviceID:         project.DeviceID,
	}
}

// mergeLocalWorkspaces 合并平台登记与环境变量登记的工作区，同 ID 时以平台登记为准。
// 拆成纯函数，便于在已持有 Store 写锁的 Update 回调里直接复用。
func mergeLocalWorkspaces(projects map[string]model.LocalProject, env []localWorkspace) []localWorkspace {
	merged := make([]localWorkspace, 0, len(projects)+len(env))
	seen := make(map[string]bool, len(projects)+len(env))
	for _, project := range projects {
		if strings.TrimSpace(project.ProjectDir) == "" {
			continue
		}
		merged = append(merged, projectWorkspace(project))
		seen[project.ID] = true
	}
	for _, target := range env {
		if seen[target.ID] {
			continue
		}
		merged = append(merged, target)
		seen[target.ID] = true
	}
	return merged
}

// localWorkspaces 汇总可用工作区：平台登记优先，环境变量登记作为兜底。
// 环境变量仍保留，方便容器化部署时由运维统一下发；同 ID 时以平台登记为准。
func (a *Service) localWorkspaces() ([]localWorkspace, error) {
	env, envErr := configuredLocalWorkspaces()
	data, err := a.Data()
	if err != nil {
		return env, envErr
	}
	merged := mergeLocalWorkspaces(data.LocalProjects, env)
	if len(merged) == 0 && envErr != nil {
		return nil, envErr
	}
	return merged, nil
}

func (target localWorkspace) accessible(space, orgID string) bool {
	return (target.Space == "" || target.Space == space) && (target.OrgID == "" || target.OrgID == orgID)
}

func (target localWorkspace) testLabel() string {
	if len(target.TestCommand) != 0 {
		return strings.Join(target.TestCommand, " ")
	}
	if target.PlaywrightConfig != "" {
		return "Playwright · " + target.PlaywrightConfig
	}
	return "未配置测试"
}

func (target localWorkspace) reference() model.LocalWorkspaceRef {
	config, _ := json.Marshal([]any{target.ProjectDir, target.TestCommand, target.PlaywrightConfig})
	return model.LocalWorkspaceRef{ID: target.ID, Name: target.Name, Test: target.testLabel(), Revision: fmt.Sprintf("%x", sha256.Sum256(config))}
}

func (a *Service) LocalWorkspaceOptions(user model.User) ([]LocalWorkspaceOption, error) {
	targets, err := a.localWorkspaces()
	if err != nil {
		return nil, err
	}
	options := make([]LocalWorkspaceOption, 0, len(targets))
	var unavailable string
	for _, target := range targets {
		if !target.accessible(user.Space, user.OrgID) {
			continue
		}
		if _, reachable, reason := probeProject(model.LocalProject{ProjectDir: target.ProjectDir}); !reachable {
			unavailable = reason
			continue
		}
		options = append(options, LocalWorkspaceOption{ID: target.ID, Name: target.Name, Test: target.testLabel(), Aliases: target.Aliases})
	}
	if len(options) == 0 && unavailable != "" {
		return nil, errors.New(unavailable)
	}
	return options, nil
}

func (a *Service) chooseLocalWorkspace(run Run, id string) (localWorkspace, error) {
	targets, err := a.localWorkspaces()
	if err != nil {
		return localWorkspace{}, err
	}
	return pickLocalWorkspace(targets, run, id)
}

// pickLocalWorkspace 在给定候选里选出唯一可用工作区，不做任何 IO。
func pickLocalWorkspace(targets []localWorkspace, run Run, id string) (localWorkspace, error) {
	var chosen localWorkspace
	count := 0
	for _, target := range targets {
		if target.accessible(run.Space, run.OrgID) && (id == "" || id == target.ID) {
			chosen = target
			count++
		}
	}
	if count == 1 {
		return chosen, nil
	}
	if id != "" {
		return localWorkspace{}, errors.New("所选本地工作区不可用")
	}
	if count > 1 {
		return localWorkspace{}, errors.New("请选择本地工作区")
	}
	return localWorkspace{}, errors.New("还没有登记本机项目，请先在「研发机」页登记项目目录")
}

func (a *Service) BindLocalWorkspace(run *Run, id string) error {
	if !localDevelopmentRun(*run) {
		if id != "" {
			return errors.New("当前工作流不使用本地工作区")
		}
		return nil
	}
	target, err := a.chooseLocalWorkspace(*run, id)
	if err != nil {
		return err
	}
	return bindWorkspace(run, target)
}

// WorkflowNeedsCLIProject 判断解析后的节点是否需要项目目录运行本机 CLI。
func WorkflowNeedsCLIProject(run Run, configs map[string]Config) bool {
	if run.Mode != "live" {
		return false
	}
	for _, step := range run.Steps {
		if step.Kind != "agent" || step.Status == "skipped" || frameworkArtifact(step.Command) != "" {
			continue
		}
		agent := configs[step.Agent]
		action := builtinStage(run, step, agent)
		// Agent 变量在启动时才绑定具体 Agent，一律按本机 CLI 处理。
		if step.Executor != "" || step.AgentVariable != "" || strings.HasPrefix(action, "/opsx:") || (action == "" && model.IsCLIExecutor(configs[agent.Executor])) {
			return true
		}
	}
	return false
}

// BindWorkflowWorkspaceFrom 为工作流冻结项目引用，供各本机执行节点复用。
func BindWorkflowWorkspaceFrom(data *Data, run *Run, id string) error {
	if localDevelopmentRun(*run) || !WorkflowNeedsCLIProject(*run, data.Configs) {
		return BindLocalWorkspaceFrom(data.LocalProjects, run, id)
	}
	target, err := pickRegisteredWorkspace(data.LocalProjects, *run, id)
	if err != nil {
		return err
	}
	if _, reachable, reason := probeProject(model.LocalProject{ProjectDir: target.ProjectDir}); !reachable {
		return errors.New(reason)
	}
	ref := target.reference()
	run.LocalWorkspace = &ref
	return nil
}

// BindLocalWorkspaceFrom 在已持有 Store 写锁的 Update 回调里绑定工作区。
// 调用方直接把回调中的 data.LocalProjects 传进来，避免二次读 Store 造成自锁。
func BindLocalWorkspaceFrom(projects map[string]model.LocalProject, run *Run, id string) error {
	if !localDevelopmentRun(*run) {
		if id != "" {
			return errors.New("当前工作流不使用本地工作区")
		}
		return nil
	}
	target, err := pickRegisteredWorkspace(projects, *run, id)
	if err != nil {
		return err
	}
	return bindWorkspace(run, target)
}

func pickRegisteredWorkspace(projects map[string]model.LocalProject, run Run, id string) (localWorkspace, error) {
	env, envErr := configuredLocalWorkspaces()
	targets := mergeLocalWorkspaces(projects, env)
	if len(targets) == 0 && envErr != nil {
		return localWorkspace{}, envErr
	}
	return pickLocalWorkspace(targets, run, id)
}

// bindWorkspace 校验并写入工作区快照，不读取 Store，可在 Update 回调内安全调用。
func bindWorkspace(run *Run, target localWorkspace) error {
	if err := validateWorkspace(*run, target); err != nil {
		return err
	}
	ref := target.reference()
	run.LocalWorkspace = &ref
	return nil
}

func (a *Service) localWorkspaceForRun(run Run) (localWorkspace, error) {
	if run.LocalWorkspace == nil {
		return a.chooseLocalWorkspace(run, "")
	}
	target, err := a.chooseLocalWorkspace(run, run.LocalWorkspace.ID)
	if err == nil && target.reference().Revision != run.LocalWorkspace.Revision {
		return localWorkspace{}, errors.New("工作区仓库或测试命令已变更，请创建新任务")
	}
	return target, err
}

// validateWorkspace 校验本地研发的执行前置条件，不读写 Store。
func validateWorkspace(run Run, target localWorkspace) error {
	if run.Mode != "live" || run.Environment != "dev" {
		return errors.New("本地研发验证需要正式账号和 dev 环境")
	}
	for _, step := range run.Steps {
		if step.Kind == "deploy" || step.Kind == "post-test" {
			return errors.New("本地研发验证流程只能包含本地交付阶段")
		}
	}
	if _, reachable, reason := probeProject(model.LocalProject{ProjectDir: target.ProjectDir}); !reachable {
		return errors.New(reason)
	}
	if _, err := exec.LookPath(pluginBinary("OPENITER_OPENCODE_BIN", "opencode")); err != nil {
		return errors.New("未找到 OpenCode，请安装后将其加入服务的 PATH，或配置 OPENITER_OPENCODE_BIN")
	}
	if len(target.TestCommand) == 0 {
		if target.PlaywrightConfig != "" && !filepath.IsLocal(target.PlaywrightConfig) {
			return errors.New("Playwright 配置须为项目内的相对路径")
		}
		return nil
	}
	if _, err := exec.LookPath(target.TestCommand[0]); err != nil {
		return errors.New("找不到该工作区配置的测试执行器")
	}
	return nil
}

func (a *Service) validateLocalDevelopment(run Run, target localWorkspace) error {
	return validateWorkspace(run, target)
}

// ToolStatus 描述本机研发链路的依赖就绪情况，供界面提示与一键安装使用。
type ToolStatus struct {
	Name      string `json:"name"`
	Binary    string `json:"binary"`
	Path      string `json:"path,omitempty"`
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	Install   string `json:"install,omitempty"` // 可一键执行的安装命令；空表示不提供自动安装
	Required  bool   `json:"required"`
	Hint      string `json:"hint,omitempty"`
}

// toolSpec 声明链路依赖的二进制、探测参数与安装方式。
var toolSpecs = []struct {
	Name     string
	Env      string
	Binary   string
	Version  []string
	Required bool
	Install  string
	Hint     string
}{
	{Name: "OpenCode", Env: "OPENITER_OPENCODE_BIN", Binary: "opencode", Version: []string{"--version"}, Required: true,
		Install: "curl -fsSL https://opencode.ai/install | bash", Hint: "本地研发的代码实现与测试修复依赖 OpenCode"},
	{Name: "Git", Env: "OPENITER_GIT_BIN", Binary: "git", Version: []string{"--version"}, Required: true,
		Hint: "在隔离副本中建立本地项目基线并生成可下载补丁；项目本身无需是 Git 仓库"},
	{Name: "Node.js", Env: "OPENITER_NODE_BIN", Binary: "node", Version: []string{"--version"}, Required: false,
		Hint: "Playwright 前端自动化测试需要 Node.js"},
	{Name: "npm", Env: "OPENITER_NPM_BIN", Binary: "npm", Version: []string{"--version"}, Required: false,
		Hint: "安装项目测试依赖时使用"},
}

// LocalToolStatus 探测本机研发依赖，返回是否可用、版本与安装命令。
// 各工具的版本探测并发执行，避免串行等待拖慢调用方。
func LocalToolStatus(ctx context.Context) []ToolStatus {
	statuses := make([]ToolStatus, len(toolSpecs))
	var wg sync.WaitGroup
	for i, spec := range toolSpecs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			binary := pluginBinary(spec.Env, spec.Binary)
			status := ToolStatus{Name: spec.Name, Binary: spec.Binary, Required: spec.Required, Hint: spec.Hint}
			path, err := exec.LookPath(binary)
			if err != nil {
				status.Install = spec.Install
				statuses[i] = status
				return
			}
			status.Path, status.Installed = path, true
			status.Version = probeToolVersion(ctx, path, spec.Version)
			statuses[i] = status
		}()
	}
	wg.Wait()
	return statuses
}

// QuickToolStatus 只做 PATH 查找、不探测版本，供 bootstrap 这类首屏接口使用。
func QuickToolStatus() []ToolStatus {
	statuses := make([]ToolStatus, 0, len(toolSpecs))
	for _, spec := range toolSpecs {
		status := ToolStatus{Name: spec.Name, Binary: spec.Binary, Required: spec.Required, Hint: spec.Hint}
		if path, err := exec.LookPath(pluginBinary(spec.Env, spec.Binary)); err == nil {
			status.Path, status.Installed = path, true
		} else {
			status.Install = spec.Install
		}
		statuses = append(statuses, status)
	}
	return statuses
}

// probeToolVersion 读取工具版本；失败不影响可用性判断。
func probeToolVersion(ctx context.Context, path string, args []string) string {
	if len(args) == 0 {
		return ""
	}
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(runCtx, path, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.SplitN(string(output), "\n", 2)[0])
}

// InstallLocalTool 在本机执行工具安装命令，仅允许白名单内的固定命令。
func InstallLocalTool(ctx context.Context, name string) (string, error) {
	var command string
	for _, spec := range toolSpecs {
		if spec.Name == name {
			command = spec.Install
			break
		}
	}
	if command == "" {
		return "", fmt.Errorf("%s 不支持自动安装，请手动安装后加入 PATH", name)
	}
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "sh", "-c", command)
	cmd.Env = append(os.Environ(), "CI=1")
	output, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(output))
	if err != nil {
		if text == "" {
			text = err.Error()
		}
		return text, fmt.Errorf("安装 %s 失败：%s", name, firstLine(text))
	}
	return text, nil
}

func firstLine(text string) string {
	if line, _, found := strings.Cut(text, "\n"); found {
		return strings.TrimSpace(line)
	}
	return strings.TrimSpace(text)
}

func (a *Service) executePlugin(ctx context.Context, run Run, step Step, agent Config, action string, upstream map[string]string, selectedExecutor Config) (string, error) {
	target := localWorkspace{ProjectDir: os.Getenv("OPENITER_PROJECT_DIR")}
	localDevelopment := localDevelopmentRun(run)
	if run.LocalWorkspace != nil || localDevelopment {
		var err error
		target, err = a.localWorkspaceForRun(run)
		if err != nil {
			return "", err
		}
		if localDevelopment {
			if err := a.validateLocalDevelopment(run, target); err != nil {
				return "", err
			}
		}
	}
	start := time.Now()
	project, err := pluginWorkspace(ctx, run.ID, target.ProjectDir)
	if err != nil {
		return "", err
	}
	session := pluginSession{ctx: ctx, project: project, change: strings.ToLower(run.ID), target: target, executor: selectedExecutor}
	output, err := session.execute(run, step, agent, action, upstream)
	if session.logs.Len() > 0 {
		a.AppendLog(run.ID, step.ID, action, session.logs.String())
	}
	a.RecordToolCall(run.ID, step.ID, action, map[string]any{"change": session.change}, output, time.Since(start).Milliseconds())
	return output, err
}

func pluginWorkspace(ctx context.Context, runID, source string) (string, error) {
	if !model.ValidID.MatchString(runID) {
		return "", errors.New("运行 ID 无效")
	}
	if !filepath.IsAbs(source) {
		return "", errors.New("请将 OPENITER_PROJECT_DIR 配置为项目目录的绝对路径")
	}
	base, err := pluginBase()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", fmt.Errorf("创建插件工作目录：%w", err)
	}
	workspace := filepath.Join(base, runID)
	if _, err := os.Stat(filepath.Join(workspace, ".git")); err == nil {
		return workspace, nil
	}
	staging, err := os.MkdirTemp(base, ".checkout-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	session := pluginSession{ctx: ctx, project: staging}
	checkout := filepath.Join(staging, "project")
	git := pluginBinary("OPENITER_GIT_BIN", "git")
	if isGitRoot(source) {
		if _, err := session.run(git, nil, "clone", "--no-local", "--no-tags", "--", source, checkout); err != nil {
			return "", fmt.Errorf("准备目标项目：%w", err)
		}
		session.project = checkout
		if _, err := session.run(git, nil, "remote", "remove", "origin"); err != nil {
			return "", err
		}
	} else {
		if err := copyLocalWorkspace(ctx, source, checkout, base); err != nil {
			return "", fmt.Errorf("复制项目到隔离目录：%w", err)
		}
		session.project = checkout
		if _, err := session.run(git, nil, "init", "--quiet", "--template="); err != nil {
			return "", err
		}
		if _, err := session.run(git, nil, "add", "--all", "--", "."); err != nil {
			return "", err
		}
		if _, err := session.run(git, nil, "-c", "user.name=OpenIter", "-c", "user.email=openiter@localhost", "commit", "--quiet", "--allow-empty", "--no-gpg-sign", "-m", "Workspace baseline"); err != nil {
			return "", err
		}
	}
	if _, err := session.run(git, nil, "update-ref", "refs/openiter/base", "HEAD"); err != nil {
		return "", err
	}
	if err := os.Rename(checkout, workspace); err != nil {
		if _, statErr := os.Stat(filepath.Join(workspace, ".git")); statErr != nil {
			return "", err
		}
	}
	return workspace, nil
}

func copyLocalWorkspace(ctx context.Context, source, checkout, base string) error {
	source, err := filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return err
	}
	if source == base {
		return errors.New("项目目录不能与隔离工作目录相同")
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		switch entry.Name() {
		case ".git", "node_modules", "test-results", "playwright-report":
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		rel := filepath.FromSlash(name)
		if entry.IsDir() {
			if filepath.Join(source, rel) == base {
				return fs.SkipDir
			}
			return os.Mkdir(filepath.Join(checkout, rel), 0700)
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			// 只复制指向项目内部的普通文件，其余链接跳过，避免复制越界或成环。
			resolved, err := filepath.EvalSymlinks(filepath.Join(source, rel))
			if err != nil || !strings.HasPrefix(resolved, source+string(os.PathSeparator)) {
				return nil
			}
			input, err := os.Open(resolved)
			if err != nil {
				return nil
			}
			defer input.Close()
			info, err := input.Stat()
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
			return writeLocalFile(filepath.Join(checkout, rel), input, info.Mode())
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		input, err := root.Open(rel)
		if err != nil {
			return err
		}
		defer input.Close()
		info, err := input.Stat()
		if err != nil {
			return err
		}
		return writeLocalFile(filepath.Join(checkout, rel), input, info.Mode())
	})
}

func writeLocalFile(dst string, input io.Reader, mode fs.FileMode) error {
	output, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600|mode.Perm()&0100)
	if err != nil {
		return err
	}
	_, err = io.Copy(output, input)
	return errors.Join(err, output.Close())
}

func pluginBase() (string, error) {
	base := os.Getenv("OPENITER_PLUGIN_WORKDIR")
	if base == "" {
		base = "data/plugin-runs"
	}
	return filepath.Abs(base)
}

func pluginArtifactPath(runID string, step Step, name string) (string, error) {
	if !model.ValidID.MatchString(runID) || !model.ValidID.MatchString(step.ID) || step.Attempts < 1 {
		return "", os.ErrNotExist
	}
	switch name {
	case "report.json", "source.patch", "revision.txt":
		return filepath.Join(runID+"-artifacts", step.ID, fmt.Sprint(step.Attempts)+"-"+fmt.Sprint(step.Started.UnixNano()), name), nil
	default:
		return "", os.ErrNotExist
	}
}

func PluginArtifact(runID string, step Step, name string) ([]byte, error) {
	path, err := pluginArtifactPath(runID, step, name)
	if err != nil {
		return nil, err
	}
	base, err := pluginBase()
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readPluginFile(root, path, 16<<20)
}

func storePluginArtifact(base string, run Run, step Step, name string, data []byte) error {
	path, err := pluginArtifactPath(run.ID, step, name)
	if err != nil {
		return err
	}
	path = filepath.Join(base, path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".artifact-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

type pluginSession struct {
	ctx     context.Context
	project string
	change  string
	logs    limitedOutput
	target  localWorkspace
	// executor 是本次运行选定的编码 CLI；留空时沿用内置 OpenCode。
	executor model.Config
}

func (p *pluginSession) execute(run Run, step Step, agent Config, action string, upstream map[string]string) (string, error) {
	switch action {
	case model.LocalCodeCommand:
		return p.codingAgent(agent, "根据已确认的工作项在当前 Git 工作区实施修改。增加相关测试并保留现有测试。独立测试节点负责执行验证。完成后说明改动，禁止提交或推送。", run, upstream, "allow")
	case model.LocalTestCommand:
		return p.testLocalChange(run, step)
	case "playwright", "playwright-post":
		return p.playwright(run, step, action == "playwright-post")
	case "/opsx:explore":
		return p.codingAgent(agent, "阅读当前项目和下面的工作项，梳理范围、约束及可行方案。此阶段只读。", run, upstream, "deny")
	case "/opsx:propose":
		return p.propose(agent, run, upstream)
	case "/opsx:apply":
		return p.apply(agent, run, upstream)
	case "/opsx:verify":
		if err := p.validateChange(); err != nil {
			return "", err
		}
		if err := p.verifyTasks(); err != nil {
			return "", err
		}
		output, err := p.playwright(run, step, false)
		if err != nil {
			return output, err
		}
		return output, p.saveVerifiedSource(run, step)
	case "/opsx:archive":
		return p.archive()
	default:
		return "", errors.New("未知插件阶段")
	}
}

func (p *pluginSession) testLocalChange(run Run, step Step) (string, error) {
	args := p.target.TestCommand
	if len(args) == 0 {
		if p.target.PlaywrightConfig == "" {
			const output = "未配置测试命令或 Playwright，已跳过自动测试。"
			if err := storePluginArtifact(filepath.Dir(p.project), run, step, "report.json", []byte(`{"passed":false,"skipped":true,"reason":"未配置自动测试"}`)); err != nil {
				return output, err
			}
			return output, p.saveVerifiedSource(run, step)
		}
		output, err := p.playwrightWithConfig(run, step, p.target.PlaywrightConfig, nil)
		if err != nil {
			return output, err
		}
		return output, p.saveVerifiedSource(run, step)
	}
	started := time.Now()
	_, testErr := p.run(args[0], nil, args[1:]...)
	output := p.logs.String()
	report := struct {
		Passed     bool     `json:"passed"`
		Command    []string `json:"command"`
		DurationMS int64    `json:"durationMs"`
		Output     string   `json:"output"`
	}{Passed: testErr == nil, Command: args, DurationMS: time.Since(started).Milliseconds(), Output: output}
	data, err := json.MarshalIndent(report, "", "  ")
	if err == nil {
		err = storePluginArtifact(filepath.Dir(p.project), run, step, "report.json", data)
	}
	if err := errors.Join(testErr, err); err != nil {
		return output, err
	}
	return output, p.saveVerifiedSource(run, step)
}

func (p *pluginSession) openspec(args ...string) (string, error) {
	return p.run(pluginBinary("OPENITER_OPENSPEC_BIN", "openspec"), nil, args...)
}

func (p *pluginSession) propose(agent Config, run Run, upstream map[string]string) (string, error) {
	if _, err := os.Stat(filepath.Join(p.project, "openspec")); errors.Is(err, os.ErrNotExist) {
		if _, err := p.openspec("init", "--tools", "none", "--no-animation", "--scope", "project"); err != nil {
			return "", err
		}
	}
	changePath := filepath.Join("openspec", "changes", p.change)
	if _, err := os.Stat(filepath.Join(p.project, changePath, ".openspec.yaml")); errors.Is(err, os.ErrNotExist) {
		if _, err := p.openspec("new", "change", p.change); err != nil {
			return "", err
		}
	}
	instruction := fmt.Sprintf("只在 %s 创建规划产物。依照下方 OpenSpec 说明编写 proposal.md、design.md、tasks.md 及 specs 下至少一份带场景的增量规范。任务使用未勾选的 Markdown 清单。", changePath)
	for _, name := range []string{"proposal", "specs", "design", "tasks"} {
		guide, err := p.openspec("instructions", name, "--change", p.change, "--json")
		if err != nil {
			return "", err
		}
		instruction += "\n\n" + guide
	}
	edit := map[string]string{"*": "deny", filepath.ToSlash(changePath) + "/**": "allow"}
	if _, err := p.codingAgent(agent, instruction, run, upstream, edit); err != nil {
		return "", err
	}
	if err := p.validateChange(); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(filepath.Join(p.project, changePath))
	if err != nil {
		return "", err
	}
	defer root.Close()
	var report limitedOutput
	for _, name := range []string{"proposal.md", "design.md", "tasks.md"} {
		content, err := readPluginFile(root, name, 16<<10)
		if err != nil || strings.TrimSpace(string(content)) == "" {
			return "", fmt.Errorf("OpenSpec 规划产物 %s 缺失或为空", name)
		}
		fmt.Fprintf(&report, "## %s\n\n%s\n\n", name, content)
	}
	err = fs.WalkDir(root.FS(), "specs", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Base(name) != "spec.md" {
			return err
		}
		content, err := readPluginFile(root, name, 16<<10)
		if err != nil {
			return err
		}
		fmt.Fprintf(&report, "## %s\n\n%s\n\n", name, content)
		return nil
	})
	return report.String(), err
}

func (p *pluginSession) apply(agent Config, run Run, upstream map[string]string) (string, error) {
	if err := p.validateChange(); err != nil {
		return "", err
	}
	instructions, err := p.openspec("instructions", "apply", "--change", p.change, "--json")
	if err != nil {
		return "", err
	}
	result, err := p.codingAgent(agent, "按 OpenSpec 实施说明修改当前项目。逐项实施并在 tasks.md 勾选真实完成的任务。保留测试和检查，禁止提交或推送。\n"+instructions, run, upstream, "allow")
	if err != nil {
		return result, err
	}
	if err := p.verifyTasks(); err != nil {
		return result, err
	}
	stat, err := p.run("git", nil, "status", "--short", "--untracked-files=all")
	if err != nil {
		return result, err
	}
	return result + "\n\n## 工作区变更\n\n" + stat, nil
}

func (p *pluginSession) validateChange() error {
	_, err := p.openspec("validate", p.change, "--type", "change", "--no-interactive", "--strict")
	return err
}

func (p *pluginSession) verifyTasks() error {
	output, err := p.openspec("instructions", "apply", "--change", p.change, "--json")
	if err != nil {
		return err
	}
	var result struct {
		State    string `json:"state"`
		Progress struct {
			Total    int `json:"total"`
			Complete int `json:"complete"`
		} `json:"progress"`
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		return fmt.Errorf("读取 OpenSpec 任务进度：%w", err)
	}
	if result.State != "all_done" || result.Progress.Total == 0 || result.Progress.Complete != result.Progress.Total {
		return fmt.Errorf("OpenSpec 任务尚未完成（%d/%d）", result.Progress.Complete, result.Progress.Total)
	}
	return nil
}

func (p *pluginSession) archive() (string, error) {
	changes := filepath.Join(p.project, "openspec", "changes")
	if _, err := os.Stat(filepath.Join(changes, p.change)); errors.Is(err, os.ErrNotExist) {
		items, _ := os.ReadDir(filepath.Join(changes, "archive"))
		for _, item := range items {
			if item.IsDir() && strings.HasSuffix(item.Name(), "-"+p.change) {
				return "OpenSpec 已归档：" + item.Name(), nil
			}
		}
	}
	if err := p.verifyTasks(); err != nil {
		return "", err
	}
	return p.openspec("archive", p.change, "--yes")
}

func (p *pluginSession) codingAgent(agent Config, instruction string, run Run, upstream map[string]string, edit any) (string, error) {
	contextJSON, err := json.Marshal(map[string]any{"intent": run.Intent, "upstream": upstream})
	if err != nil {
		return "", err
	}
	prompt := instruction + "\n" + agent.Prompt + "\n工作项与上游产物：\n" + string(contextJSON)
	file, err := os.CreateTemp(filepath.Dir(p.project), ".plugin-intent-")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(prompt)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return "", err
	}
	// 启动时选了别的编码 CLI，整个运行的编码步骤都交给它执行，
	// 这样同一份工作流换 CLI 不需要改蓝图。
	if id := p.executor.ID; id != "" && id != "opencode" {
		output, runErr := runChatExecutor(p.ctx, id, p.project, prompt, "sandbox", nil)
		if runErr != nil {
			return output, runErr
		}
		if strings.TrimSpace(output) == "" {
			if change, err := p.workspaceChangeSummary(); err == nil && strings.TrimSpace(change) != "" {
				return change, nil
			}
			return "", fmt.Errorf("%s 未返回阶段结果，请检查执行日志", id)
		}
		return output, nil
	}
	args := []string{"run", "--pure", "--dir", p.project, "--format", "json"}
	args, routeEnv := opencodeModelRoute(args)
	args = append(args, "按附件中的阶段要求执行当前工作区的任务。", "--file", file.Name())
	permissions, err := json.Marshal(map[string]any{"bash": "deny", "external_directory": "deny", "edit": edit, "task": "deny", "webfetch": "deny", "websearch": "deny"})
	if err != nil {
		return "", err
	}
	output, err := p.run(pluginBinary("OPENITER_OPENCODE_BIN", "opencode"), append(routeEnv, "OPENCODE_PERMISSION="+string(permissions)), args...)
	if err != nil {
		return output, err
	}
	summary, runErr := parseOpencodeEvents(output)
	if runErr != nil {
		return summary, runErr
	}
	if strings.TrimSpace(summary) == "" {
		// 新版 OpenCode 只回 step/tool 事件、不一定有 text；此时用工作区变更兜底，
		// 避免「代码确实改了但被判失败」。
		if change, err := p.workspaceChangeSummary(); err == nil && strings.TrimSpace(change) != "" {
			return change, nil
		}
		return "", errors.New("OpenCode 未返回阶段结果，请检查模型配置和执行日志")
	}
	return summary, nil
}

// parseOpencodeEvents 解析 OpenCode 的 JSONL 事件流，汇总文本与工具动作。
// 兼容两代格式：旧版有 text 事件；新版只有 step_start / tool_use / step_finish。
func parseOpencodeEvents(output string) (string, error) {
	var summary limitedOutput
	tools := 0
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var event struct {
			Type  string          `json:"type"`
			Error json.RawMessage `json:"error"`
			Part  struct {
				Text  string `json:"text"`
				Type  string `json:"type"`
				Tool  string `json:"tool"`
				State struct {
					Status string `json:"status"`
					Title  string `json:"title"`
				} `json:"state"`
			} `json:"part"`
		}
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		switch event.Type {
		case "error":
			return summary.String(), fmt.Errorf("OpenCode 执行失败：%s", string(event.Error))
		case "text":
			if text := strings.TrimSpace(event.Part.Text); text != "" {
				fmt.Fprintln(&summary, text)
			}
		case "tool_use":
			tools++
			name := event.Part.Tool
			if name == "" {
				name = event.Part.Type
			}
			if title := strings.TrimSpace(event.Part.State.Title); title != "" {
				fmt.Fprintf(&summary, "- %s：%s\n", name, title)
			} else if name != "" {
				fmt.Fprintf(&summary, "- %s\n", name)
			}
		}
	}
	if strings.TrimSpace(summary.String()) == "" && tools > 0 {
		fmt.Fprintf(&summary, "OpenCode 执行完成，共 %d 次工具调用（未返回文字摘要）", tools)
	}
	return summary.String(), nil
}

// workspaceChangeSummary 汇总工作区实际改动，作为 OpenCode 无文字输出时的兜底产物。
func (p *pluginSession) workspaceChangeSummary() (string, error) {
	stat, err := p.run("git", nil, "status", "--short", "--untracked-files=all")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(stat) == "" {
		return "", nil
	}
	diff, _ := p.run("git", nil, "diff", "--stat")
	var text strings.Builder
	text.WriteString("OpenCode 已在工作区完成修改（未返回文字摘要）。\n\n## 变更文件\n\n")
	text.WriteString(strings.TrimSpace(stat))
	if trimmed := strings.TrimSpace(diff); trimmed != "" {
		text.WriteString("\n\n## 变更统计\n\n")
		text.WriteString(trimmed)
	}
	return text.String(), nil
}

func (p *pluginSession) saveVerifiedSource(run Run, step Step) error {
	const baseRef = "refs/openiter/base"
	revision, err := p.run("git", nil, "rev-parse", baseRef)
	if err != nil {
		return err
	}
	paths := []string{".", ":(exclude,glob)**/node_modules/**", ":(exclude,glob)**/test-results/**", ":(exclude,glob)**/playwright-report/**"}
	if _, err := p.run("git", nil, append([]string{"add", "--intent-to-add", "--"}, paths...)...); err != nil {
		return err
	}
	base := filepath.Dir(p.project)
	temp, err := os.MkdirTemp(base, ".source-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	patchName := filepath.Join(temp, "source.patch")
	args := []string{"diff", "--binary", "--no-ext-diff", "--no-textconv", "--output=" + patchName, baseRef, "--"}
	if _, err := p.run("git", nil, append(args, paths...)...); err != nil {
		return err
	}
	root, err := os.OpenRoot(temp)
	if err != nil {
		return err
	}
	defer root.Close()
	patch, err := readPluginFile(root, "source.patch", 4<<20)
	if err != nil {
		return err
	}
	if len(patch) == 0 {
		return errors.New("没有可交付的 OpenSpec 变更")
	}
	if err := storePluginArtifact(base, run, step, "source.patch", patch); err != nil {
		return err
	}
	return storePluginArtifact(base, run, step, "revision.txt", []byte(strings.TrimSpace(revision)))
}

func saveSpecKitEvidence(run Run, step Step, artifacts map[string]string) error {
	var report struct {
		Passed bool `json:"passed"`
	}
	if err := json.Unmarshal([]byte(artifacts["report.json"]), &report); err != nil || !report.Passed {
		return errors.New("Spec Kit 收敛验证未通过，report.json 须包含 passed=true")
	}
	revision := strings.TrimSpace(artifacts["revision.txt"])
	patch := artifacts["source.patch"]
	if (len(revision) != 40 && len(revision) != 64) || strings.Trim(revision, "0123456789abcdef") != "" || !strings.HasPrefix(patch, "diff --git ") {
		return errors.New("Spec Kit 收敛验证须返回提交 SHA 和对应的 Git 补丁")
	}
	base, err := pluginBase()
	if err != nil {
		return err
	}
	for name, content := range map[string]string{"report.json": artifacts["report.json"], "revision.txt": revision, "source.patch": patch} {
		if err := storePluginArtifact(base, run, step, name, []byte(content)); err != nil {
			return err
		}
	}
	return nil
}

func verifiedPluginSource(run Run) (revision, patch string, err error) {
	for _, step := range run.Steps {
		if step.Status != "completed" || (step.Command != "/opsx:verify" && step.Command != "/speckit.converge") {
			continue
		}
		base, baseErr := PluginArtifact(run.ID, step, "revision.txt")
		content, patchErr := PluginArtifact(run.ID, step, "source.patch")
		if err := errors.Join(baseErr, patchErr); err != nil {
			return "", "", fmt.Errorf("读取已验证的 OpenSpec 变更：%w", err)
		}
		return string(base), string(content), nil
	}
	return "", "", nil
}

func playwrightPostSettings(environment string) (config, baseURL string, err error) {
	config = os.Getenv("OPENITER_PLAYWRIGHT_POST_CONFIG")
	if !filepath.IsLocal(config) {
		return "", "", errors.New("请通过 OPENITER_PLAYWRIGHT_POST_CONFIG 配置项目内的发布后测试配置")
	}
	key := "OPENITER_PLAYWRIGHT_BASE_URL_" + strings.ToUpper(strings.ReplaceAll(environment, "-", "_"))
	baseURL = os.Getenv(key)
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", "", fmt.Errorf("请配置有效的发布后测试地址 %s", key)
	}
	return config, baseURL, nil
}

func (p *pluginSession) playwright(run Run, step Step, post bool) (string, error) {
	config := os.Getenv("OPENITER_PLAYWRIGHT_CONFIG")
	var extras []string
	if post {
		postConfig, base, err := playwrightPostSettings(run.Environment)
		if err != nil {
			return "", err
		}
		config = postConfig
		extras = append(extras, "PLAYWRIGHT_BASE_URL="+base, "BASE_URL="+base)
	}
	return p.playwrightWithConfig(run, step, config, extras)
}

func (p *pluginSession) playwrightWithConfig(run Run, step Step, config string, extras []string) (string, error) {
	args := []string{"test", "--reporter=json"}
	if config != "" {
		if !filepath.IsLocal(config) {
			return "", errors.New("Playwright 配置路径须相对于目标项目")
		}
		args = append(args, "--config", config)
	}
	if _, err := os.Stat(filepath.Join(p.project, "node_modules", "@playwright", "test", "cli.js")); errors.Is(err, os.ErrNotExist) {
		if _, err := p.run("npm", nil, "ci", "--include=dev", "--ignore-scripts", "--no-audit", "--no-fund"); err != nil {
			return "", fmt.Errorf("安装目标项目测试依赖：%w", err)
		}
	}
	base := filepath.Dir(p.project)
	reports, err := os.MkdirTemp(base, ".playwright-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(reports)
	extras = append(extras, "PLAYWRIGHT_JSON_OUTPUT_FILE="+filepath.Join(reports, "report.json"), "OPENITER_RUN_ID="+run.ID, "OPENITER_NODE_ID="+step.ID)
	logs, testErr := p.run("node", extras, append([]string{"node_modules/@playwright/test/cli.js"}, args...)...)
	root, err := os.OpenRoot(reports)
	if err != nil {
		return logs, errors.Join(err, testErr)
	}
	defer root.Close()
	data, err := readPluginFile(root, "report.json", 16<<20)
	if err != nil {
		return logs, errors.Join(errors.New("Playwright 未生成可读取的 JSON 报告"), testErr)
	}
	var report struct {
		Stats struct {
			Expected   int `json:"expected"`
			Unexpected int `json:"unexpected"`
			Flaky      int `json:"flaky"`
			Skipped    int `json:"skipped"`
		} `json:"stats"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return logs, fmt.Errorf("解析 Playwright 报告：%w", err)
	}
	if err := storePluginArtifact(base, run, step, "report.json", data); err != nil {
		return logs, fmt.Errorf("保存 Playwright 报告：%w", err)
	}
	stats := report.Stats
	var summary limitedOutput
	fmt.Fprintf(&summary, "Playwright 测试结果\n通过 %d · 失败 %d · 重试后通过 %d · 跳过 %d", stats.Expected, stats.Unexpected, stats.Flaky, stats.Skipped)
	for _, detail := range report.Errors {
		fmt.Fprintf(&summary, "\n%s", detail.Message)
	}
	if stats.Unexpected > 0 || len(report.Errors) > 0 {
		testErr = fmt.Errorf("Playwright 验证失败（%d 个失败用例，%d 个运行错误）", stats.Unexpected, len(report.Errors))
	} else if stats.Expected+stats.Flaky == 0 && testErr == nil {
		testErr = errors.New("Playwright 没有执行并通过任何测试")
	}
	return summary.String(), testErr
}

func readPluginFile(root *os.Root, name string, limit int64) ([]byte, error) {
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("插件产物 %s 不可读取或超过大小限制", name)
	}
	return io.ReadAll(io.LimitReader(file, limit))
}

func pluginBinary(key, fallback string) string {
	if path := os.Getenv(key); path != "" {
		return path
	}
	return fallback
}

func (p *pluginSession) run(binary string, extra []string, args ...string) (string, error) {
	cmd := exec.CommandContext(p.ctx, binary, args...)
	cmd.Dir = p.project
	cmd.WaitDelay = 2 * time.Second
	allowed := map[string]bool{"PATH": true, "HOME": true, "LANG": true, "LC_ALL": true, "TZ": true, "TMPDIR": true,
		"XDG_CONFIG_HOME": true, "XDG_DATA_HOME": true, "XDG_CACHE_HOME": true, "XDG_STATE_HOME": true,
		"PLAYWRIGHT_BROWSERS_PATH": true, "npm_config_cache": true, "SSL_CERT_FILE": true, "SSL_CERT_DIR": true}
	for _, key := range strings.Split(os.Getenv("OPENITER_PLUGIN_ENV"), ",") {
		key = strings.TrimSpace(key)
		if key != "" && !strings.HasPrefix(key, "OPENITER_") && !strings.HasPrefix(key, "GIT_") && key != "NODE_OPTIONS" {
			allowed[key] = true
		}
	}
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if allowed[key] {
			cmd.Env = append(cmd.Env, item)
		}
	}
	cmd.Env = append(cmd.Env, "CI=1", "GIT_TERMINAL_PROMPT=0", "OPENSPEC_TELEMETRY=0", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/dev/null")
	cmd.Env = append(cmd.Env, extra...)
	var stdout, stderr limitedOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	fmt.Fprintf(&p.logs, "$ %s\n%s\n%s\n", filepath.Base(binary), stdout.String(), stderr.String())
	if err != nil {
		if p.ctx.Err() != nil {
			err = p.ctx.Err()
		}
		return stdout.String(), fmt.Errorf("%s 执行失败：%w", filepath.Base(binary), err)
	}
	return stdout.String(), nil
}

type limitedOutput struct{ buffer bytes.Buffer }

func (b *limitedOutput) Len() int       { return b.buffer.Len() }
func (b *limitedOutput) String() string { return b.buffer.String() }

func (b *limitedOutput) Write(data []byte) (int, error) {
	count := len(data)
	_, _ = b.buffer.Write(data[:min(count, pluginOutputLimit-b.Len())])
	return count, nil
}
