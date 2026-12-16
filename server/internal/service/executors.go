package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"openiter/internal/model"
)

// ChatExecutor 描述聊天输入框可以选择的「执行器」：
// builtin 表示平台自带助手（模型 + 内置工具），cli 表示把需求交给本机的编码 Agent 命令行执行。
type ChatExecutor struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Kind        string   `json:"kind"` // builtin | cli
	Binary      string   `json:"binary,omitempty"`
	Path        string   `json:"path,omitempty"`
	Version     string   `json:"version,omitempty"`
	Available   bool     `json:"available"`
	Hint        string   `json:"hint,omitempty"`
	Install     string   `json:"install,omitempty"`
	Models      []string `json:"models,omitempty"`
}

const (
	ChatExecutorBuiltin = "builtin"
	ChatExecutorAuto    = "auto"
)

// chatExecutorSpec 是内置执行器目录。可用性在运行时按 PATH 探测，
// 不写进 state.json，老库无需迁移也能看到新执行器。
//
// 目录数据统一来自 model.CLIExecutors()：聊天下拉、能力中心配置卡片、
// 小队成员校验共用一份，新增执行器只改 model 层即可，避免三处漂移。
type chatExecutorSpec struct {
	ID          string
	Name        string
	Description string
	Env         string
	Binary      string
	Install     string
	Hint        string
}

func chatExecutorSpecs() []chatExecutorSpec {
	catalog := model.CLIExecutors()
	specs := make([]chatExecutorSpec, 0, len(catalog))
	for _, item := range catalog {
		specs = append(specs, chatExecutorSpec{
			ID: item.ID, Name: item.Name, Description: item.Description,
			Env: item.Env, Binary: item.Binary, Install: item.Install, Hint: item.Hint,
		})
	}
	return specs
}

func lookupChatExecutorSpec(id string) (chatExecutorSpec, bool) {
	for _, spec := range chatExecutorSpecs() {
		if spec.ID == id {
			return spec, true
		}
	}
	return chatExecutorSpec{}, false
}

func builtinChatExecutor() ChatExecutor {
	return ChatExecutor{
		ID: ChatExecutorBuiltin, Name: "系统自带", Kind: "builtin", Available: true,
		Description: "平台内置助手：按所选模型对话，可直接读写所选项目并调用平台工具",
		Hint:        "不依赖本机命令行，始终可用",
	}
}

var (
	executorModelMu    sync.Mutex
	executorModelCache = map[string]executorModelEntry{}
)

type executorModelEntry struct {
	models  []string
	expired time.Time
}

const executorModelTTL = 15 * time.Minute

// probeExecutorModels 探测执行器支持的模型列表。结果缓存 15 分钟，失败或超时返回空，
// 不阻断执行器目录下发；模型列表是「帮我选」的提示，真正能不能用由 CLI 自己校验。
func probeExecutorModels(ctx context.Context, id, path string) []string {
	executorModelMu.Lock()
	entry, ok := executorModelCache[id]
	if ok && time.Now().Before(entry.expired) {
		executorModelMu.Unlock()
		return entry.models
	}
	executorModelMu.Unlock()

	models := queryExecutorModels(ctx, id, path)

	executorModelMu.Lock()
	executorModelCache[id] = executorModelEntry{models: models, expired: time.Now().Add(executorModelTTL)}
	executorModelMu.Unlock()
	return models
}

func queryExecutorModels(ctx context.Context, id, path string) []string {
	if path == "" {
		return nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	switch id {
	case "codebuddy":
		out, err := exec.CommandContext(runCtx, path, "--help").Output()
		if err != nil {
			return nil
		}
		match := regexp.MustCompile(`Currently supported: \(([^)]*)\)`).FindSubmatch(out)
		if len(match) < 2 {
			return nil
		}
		return splitExecutorModels(string(match[1]))
	case "opencode":
		out, err := exec.CommandContext(runCtx, path, "models").Output()
		if err != nil {
			return nil
		}
		var models []string
		for _, line := range strings.Split(stripAnsi(string(out)), "\n") {
			line = strings.TrimSpace(line)
			if strings.Contains(line, "/") && !strings.ContainsAny(line, " \t") {
				models = append(models, line)
			}
		}
		return models
	case "codex":
		out, err := exec.CommandContext(runCtx, path, "debug", "models").Output()
		if err != nil {
			return nil
		}
		var payload struct {
			Models []struct {
				Slug string `json:"slug"`
			} `json:"models"`
		}
		if json.Unmarshal([]byte(stripAnsi(string(out))), &payload) != nil {
			return nil
		}
		var models []string
		for _, model := range payload.Models {
			if model.Slug != "" {
				models = append(models, model.Slug)
			}
		}
		return models
	default:
		return nil
	}
}

var (
	executorWindowMu    sync.Mutex
	executorWindowCache = map[string]executorWindowEntry{}
)

type executorWindowEntry struct {
	window  int
	expired time.Time
}

// probeExecutorModelWindow 探测某个执行器模型的上下文窗口大小（token）。
// 目前只有 OpenCode 的 `models --verbose` 在模型 ID 后附带含 limit.context 的 JSON 块。
// 结果按「执行器/模型」缓存 15 分钟；失败、超时或拿不到返回 0，不阻断执行。
func probeExecutorModelWindow(ctx context.Context, id, path, model string) int {
	model = strings.TrimSpace(model)
	if model == "" || path == "" {
		return 0
	}
	key := id + "|" + model
	executorWindowMu.Lock()
	entry, ok := executorWindowCache[key]
	if ok && time.Now().Before(entry.expired) {
		executorWindowMu.Unlock()
		return entry.window
	}
	executorWindowMu.Unlock()

	window := queryExecutorModelWindow(ctx, id, path, model)

	executorWindowMu.Lock()
	executorWindowCache[key] = executorWindowEntry{window: window, expired: time.Now().Add(executorModelTTL)}
	executorWindowMu.Unlock()
	return window
}

// queryExecutorModelWindow 从 `opencode models --verbose` 输出里取指定模型的 limit.context。
// 输出形如：先一行 provider/model，紧跟着一段缩进 JSON（含 "limit":{"context":960000,...}）。
func queryExecutorModelWindow(ctx context.Context, id, path, model string) int {
	if id != "opencode" {
		return 0
	}
	runCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	out, err := exec.CommandContext(runCtx, path, "models", "--verbose").Output()
	if err != nil {
		return 0
	}
	lines := strings.Split(stripAnsi(string(out)), "\n")
	for i := 0; i < len(lines); i++ {
		lineID := strings.TrimSpace(lines[i])
		if lineID == "" || !strings.Contains(lineID, "/") || strings.ContainsAny(lineID, " \t") {
			continue
		}
		// 只解析目标模型的 JSON 块，跳过其它模型。模型名可能是 provider/model 或裸 model。
		if lineID != model && !strings.HasSuffix(lineID, "/"+model) {
			continue
		}
		// 收集紧随其后的 JSON 块（直到大括号配平）。
		var buf strings.Builder
		depth := 0
		started := false
		for j := i + 1; j < len(lines); j++ {
			trimmed := strings.TrimSpace(lines[j])
			if !started {
				if trimmed == "" {
					continue
				}
				if !strings.HasPrefix(trimmed, "{") {
					break
				}
				started = true
			}
			buf.WriteString(trimmed)
			depth += strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
			if started && depth <= 0 {
				break
			}
		}
		var info struct {
			Limit struct {
				Context int `json:"context"`
			} `json:"limit"`
		}
		if json.Unmarshal([]byte(buf.String()), &info) == nil && info.Limit.Context > 0 {
			return info.Limit.Context
		}
	}
	return 0
}

func splitExecutorModels(raw string) []string {
	var models []string
	seen := map[string]bool{}
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		models = append(models, item)
	}
	return models
}

// ChatExecutors 返回聊天输入框可选的执行器列表。
// 列表只做 PATH 探测与版本读取，不执行任何用户需求；版本探测并发跑，避免首屏串行等待。
func ChatExecutors(ctx context.Context) []ChatExecutor {
	specs := chatExecutorSpecs()
	list := make([]ChatExecutor, len(specs)+1)
	list[0] = builtinChatExecutor()
	var wg sync.WaitGroup
	for i, spec := range specs {
		wg.Add(1)
		go func(index int, spec chatExecutorSpec) {
			defer wg.Done()
			item := ChatExecutor{ID: spec.ID, Name: spec.Name, Description: spec.Description, Kind: "cli", Binary: spec.Binary, Hint: spec.Hint, Install: spec.Install}
			if path, err := exec.LookPath(pluginBinary(spec.Env, spec.Binary)); err == nil {
				item.Path, item.Available = path, true
				item.Version = probeToolVersion(ctx, path, []string{"--version"})
				item.Models = probeExecutorModels(ctx, spec.ID, path)
			}
			list[index+1] = item
		}(i, spec)
	}
	wg.Wait()
	return list
}

// FindChatExecutor 返回单个执行器及供目录展示的版本和模型。
func FindChatExecutor(ctx context.Context, id string) (ChatExecutor, bool) {
	item, ok := resolveChatExecutor(id)
	if item.Path != "" {
		item.Version = probeToolVersion(ctx, item.Path, []string{"--version"})
		item.Models = probeExecutorModels(ctx, item.ID, item.Path)
	}
	return item, ok
}

func resolveChatExecutor(id string) (ChatExecutor, bool) {
	id = normalizeChatExecutorID(id)
	if id == ChatExecutorBuiltin {
		return builtinChatExecutor(), true
	}
	spec, ok := lookupChatExecutorSpec(id)
	if !ok {
		return ChatExecutor{}, false
	}
	item := ChatExecutor{ID: spec.ID, Name: spec.Name, Description: spec.Description, Kind: "cli", Binary: spec.Binary, Hint: spec.Hint, Install: spec.Install}
	if path, err := exec.LookPath(pluginBinary(spec.Env, spec.Binary)); err == nil {
		item.Path, item.Available = path, true
	}
	return item, true
}

// normalizeChatExecutorID 把空值 / auto 归一成 builtin，保证存量请求行为不变。
func normalizeChatExecutorID(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", ChatExecutorAuto, "system", "builtin":
		return ChatExecutorBuiltin
	default:
		return strings.ToLower(strings.TrimSpace(id))
	}
}

// ChatExecutorNeedsProject 判断执行器是否必须绑定本机项目才能运行。
func ChatExecutorNeedsProject(id string) bool {
	return normalizeChatExecutorID(id) != ChatExecutorBuiltin
}

// chatExecutorInstallCommand 返回执行器的安装命令，只允许内置白名单或运维显式配置的命令。
func chatExecutorInstallCommand(id string) (string, error) {
	id = normalizeChatExecutorID(id)
	if id == ChatExecutorBuiltin {
		return "", errors.New("系统自带执行器无需安装")
	}
	spec, ok := lookupChatExecutorSpec(id)
	if !ok {
		return "", fmt.Errorf("未知的执行器：%s", id)
	}
	if raw := strings.TrimSpace(os.Getenv("OPENITER_EXECUTOR_INSTALL_" + strings.ToUpper(id))); raw != "" {
		return raw, nil
	}
	if strings.TrimSpace(spec.Install) == "" {
		return "", fmt.Errorf("%s 暂不支持一键安装，请手动安装后加入 PATH", spec.Name)
	}
	return spec.Install, nil
}

// InstallChatExecutor 在服务所在机器执行白名单安装命令，并返回安装后是否已可用。
// 安装可能需要下载依赖，超时放宽到 10 分钟；命令输出会回显给前端排查。
func InstallChatExecutor(ctx context.Context, id string) (string, bool, error) {
	id = normalizeChatExecutorID(id)
	spec, _ := lookupChatExecutorSpec(id)
	command, err := chatExecutorInstallCommand(id)
	if err != nil {
		return "", false, err
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "sh", "-c", command)
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(executorEnv(), "CI=1", "npm_config_yes=true")
	var stdout, stderr limitedOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	output := stripAnsi(stdout.String() + "\n" + stderr.String())
	info, _ := FindChatExecutor(ctx, id)
	if runErr != nil {
		if runCtx.Err() != nil {
			runErr = runCtx.Err()
		}
		return output, info.Available, fmt.Errorf("安装 %s 失败：%w", spec.Name, runErr)
	}
	return output, info.Available, nil
}

// RunChatExecutor 把一个需求交给本机编码 Agent 执行，返回可展示的文本结果。
// permission 与工作台的权限档位一致：full=完整访问，其余按安全沙箱处理。
func RunChatExecutor(ctx context.Context, id, projectDir, prompt, permission string, model ...string) (string, error) {
	return runChatExecutor(ctx, id, projectDir, prompt, permission, nil, model...)
}

// executorStalledError 表示 CLI 已启动但始终没有产出（常见于连不上模型服务）。
// 这类失败可以换一个 CLI 重试，和「任务本身执行失败」区分开。
type executorStalledError struct {
	executor string
	reason   string
}

func (e *executorStalledError) Error() string { return e.reason }

// executorHealth 记录暂时不可用的 CLI，冷却期内不再作为候选，
// 避免每次都先卡在同一台连不上模型的 CLI 上。
type executorHealth struct {
	mu    sync.Mutex
	until map[string]time.Time
}

var chatExecutorHealth = &executorHealth{until: map[string]time.Time{}}

const executorCooldown = 10 * time.Minute

func (h *executorHealth) markUnhealthy(id string) {
	if id == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.until[id] = time.Now().Add(executorCooldown)
}

func (h *executorHealth) markHealthy(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.until, id)
}

func (h *executorHealth) cooling(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	until, ok := h.until[id]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(h.until, id)
		return false
	}
	return true
}

// executorCandidates 返回本次可尝试的 CLI 顺序：优先用户所选，其次其它已安装且未冷却的 CLI。
func executorCandidates(primary string) []string {
	primary = normalizeChatExecutorID(primary)
	candidates := make([]string, 0, 4)
	if primary != "" && primary != ChatExecutorBuiltin && !chatExecutorHealth.cooling(primary) {
		candidates = append(candidates, primary)
	}
	for _, spec := range chatExecutorSpecs() {
		if spec.ID == primary || chatExecutorHealth.cooling(spec.ID) {
			continue
		}
		if _, err := exec.LookPath(pluginBinary(spec.Env, spec.Binary)); err == nil {
			candidates = append(candidates, spec.ID)
		}
	}
	return candidates
}

// runChatExecutorAuto 在所选 CLI 卡死时自动换下一个可用 CLI，返回实际使用的执行器。
// 只有「启动后无输出」这类卡死会触发切换；任务本身执行失败照常返回，避免重复改代码。
func runChatExecutorAuto(ctx context.Context, id, projectDir, prompt, permission string, progress *chatProgressBuffer, model ...string) (string, string, error) {
	candidates := executorCandidates(id)
	if len(candidates) == 0 {
		// 全部冷却时仍按用户所选执行一次，避免无候选直接拒绝。
		candidates = []string{normalizeChatExecutorID(id)}
	}
	var lastErr error
	for index, candidate := range candidates {
		if ctx.Err() != nil {
			return "", candidate, ctx.Err()
		}
		output, err := runChatExecutor(ctx, candidate, projectDir, prompt, permission, progress, model...)
		if err == nil {
			chatExecutorHealth.markHealthy(candidate)
			return output, candidate, nil
		}
		lastErr = err
		var stalled *executorStalledError
		if !errors.As(err, &stalled) {
			return output, candidate, err
		}
		chatExecutorHealth.markUnhealthy(candidate)
		if index+1 < len(candidates) {
			next := candidates[index+1]
			if name := executorDisplayName(next); name != "" && progress != nil {
				progress.appendText(fmt.Sprintf("\n%s 无响应，已自动切换到 %s 继续执行。\n", stalled.executor, name))
			}
		}
	}
	return "", normalizeChatExecutorID(id), lastErr
}

func executorDisplayName(id string) string {
	if spec, ok := lookupChatExecutorSpec(normalizeChatExecutorID(id)); ok {
		return spec.Name
	}
	return ""
}

func runChatExecutor(ctx context.Context, id, projectDir, prompt, permission string, progress *chatProgressBuffer, model ...string) (string, error) {
	id = normalizeChatExecutorID(id)
	spec, ok := lookupChatExecutorSpec(id)
	if !ok {
		return "", fmt.Errorf("未知的执行器：%s", id)
	}
	projectDir = strings.TrimSpace(projectDir)
	if projectDir == "" {
		return "", errors.New("请先在输入框下方选择本机项目，再交给执行器处理")
	}
	if stat, err := os.Stat(projectDir); err != nil || !stat.IsDir() {
		return "", fmt.Errorf("项目目录不可用：%s", projectDir)
	}
	bin, args, extraEnv, err := chatExecutorCommand(spec, projectDir, prompt, permission, model...)
	if err != nil {
		return "", err
	}
	if _, err := exec.LookPath(bin); err != nil {
		return "", fmt.Errorf("未找到 %s 的执行命令，请检查服务 PATH 或 %s", spec.Name, spec.Env)
	}
	timeout := 30 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("OPENITER_EXECUTOR_TIMEOUT")); raw != "" {
		if parsed, parseErr := time.ParseDuration(raw); parseErr == nil && parsed > 0 {
			timeout = parsed
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin, args...)
	cmd.Dir = projectDir
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(executorEnv(), extraEnv...)
	stdout := chatCLIOutput{executor: id, progress: progress}
	stdout.lastOutput.Store(time.Now().UnixNano())
	// CLI 启动后长时间没有任何输出时自动终止，避免任务一直停在「正在理解任务」。
	// 默认 5 分钟；设为 0 可关闭该保护。
	idleTimeout := 5 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("OPENITER_EXECUTOR_IDLE_TIMEOUT")); raw != "" {
		if parsed, parseErr := time.ParseDuration(raw); parseErr == nil && parsed >= 0 {
			idleTimeout = parsed
		}
	}
	// 首包超时：CLI 连不上模型服务时会静默挂起，这类情况应尽快失败并说明原因。
	firstOutputTimeout := 2 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("OPENITER_EXECUTOR_FIRST_OUTPUT_TIMEOUT")); raw != "" {
		if parsed, parseErr := time.ParseDuration(raw); parseErr == nil && parsed > 0 {
			firstOutputTimeout = parsed
		}
	}

	stopWatchdog := make(chan struct{})
	// stallReason 记录被看门狗终止的原因，用于区分「卡死」与普通执行失败。
	var stallMu sync.Mutex
	stallReason := ""
	if idleTimeout > 0 || firstOutputTimeout > 0 {
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			start := time.Now()
			report := func(reason string) {
				stallMu.Lock()
				if stallReason == "" {
					stallReason = reason
				}
				stallMu.Unlock()
				if progress != nil {
					progress.appendText("\n" + reason + "\n")
				}
				cancel()
			}
			for {
				select {
				case <-stopWatchdog:
					return
				case <-runCtx.Done():
					return
				case <-ticker.C:
					if firstOutputTimeout > 0 && !stdout.received.Load() && time.Since(start) >= firstOutputTimeout {
						report(fmt.Sprintf("执行器启动 %s 后仍无输出，已自动停止。请检查 %s 的模型配置与网络连通性。", firstOutputTimeout, spec.Name))
						return
					}
					if idleTimeout <= 0 {
						continue
					}
					last := time.Unix(0, stdout.lastOutput.Load())
					if last.Before(start) {
						last = start
					}
					if time.Since(last) >= idleTimeout {
						report(fmt.Sprintf("执行器超过 %s 没有输出，已自动停止。", idleTimeout))
						return
					}
				}
			}
		}()
	}
	var stderr limitedOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	close(stopWatchdog)
	output, outputErr := stdout.finish()
	if runErr == nil {
		runErr = outputErr
	}
	logText := stripAnsi(stderr.String())
	if runErr != nil {
		stallMu.Lock()
		stalled := stallReason
		stallMu.Unlock()
		if stalled != "" {
			// 卡死不算任务失败，交给上层换一个 CLI 重试。
			return output, &executorStalledError{executor: spec.Name, reason: stalled}
		}
		if runCtx.Err() != nil {
			runErr = runCtx.Err()
		}
		detail := output
		if strings.TrimSpace(detail) == "" {
			detail = logText
		}
		if strings.TrimSpace(detail) != "" {
			return detail, fmt.Errorf("%s 执行失败：%w", spec.Name, runErr)
		}
		return "", fmt.Errorf("%s 执行失败：%w", spec.Name, runErr)
	}
	if strings.TrimSpace(output) == "" {
		output = logText
	}
	if strings.TrimSpace(output) == "" {
		output = fmt.Sprintf("%s 已执行完成，但没有返回文字结果。", spec.Name)
	}
	return output, nil
}

// chatExecutorCommand 构造执行命令。默认参数覆盖主流 CLI 的非交互模式；
// 运维可以用 OPENITER_EXECUTOR_CMD_<ID> 覆盖（JSON 数组，支持 {dir} / {prompt} / {perm} 占位）。
func chatExecutorCommand(spec chatExecutorSpec, projectDir, prompt, permission string, model ...string) (string, []string, []string, error) {
	selectedModel := ""
	if len(model) > 0 {
		selectedModel = strings.TrimSpace(model[0])
	}
	if raw := strings.TrimSpace(os.Getenv("OPENITER_EXECUTOR_CMD_" + strings.ToUpper(spec.ID))); raw != "" {
		parts, err := parseExecutorCommandTemplate(raw)
		if err != nil {
			return "", nil, nil, err
		}
		for i := range parts {
			parts[i] = replaceExecutorPlaceholder(parts[i], projectDir, prompt, permission)
		}
		return parts[0], parts[1:], nil, nil
	}
	binary := pluginBinary(spec.Env, spec.Binary)
	switch spec.ID {
	case "codex":
		args := []string{"exec", "--cd", projectDir, "--skip-git-repo-check", "--full-auto", "--json"}
		if selectedModel != "" {
			args = append(args, "--model", selectedModel)
		}
		return binary, append(args, "--", prompt), nil, nil
	case "opencode":
		args := []string{"run", "--pure", "--dir", projectDir, "--format", "json"}
		if selectedModel != "" {
			args = append(args, "--model", selectedModel)
		} else {
			var env []string
			args, env = opencodeModelRoute(args)
			return binary, append(args, prompt), append(env, "OPENCODE_PERMISSION="+opencodePermission(permission)), nil
		}
		return binary, append(args, prompt), []string{"OPENCODE_PERMISSION=" + opencodePermission(permission)}, nil
	case "gemini":
		approval := "auto_edit"
		if permission == "full" {
			approval = "yolo"
		}
		return binary, []string{"--prompt", prompt, "--output-format", "text", "--approval-mode", approval}, nil, nil
	case "copilot":
		args := []string{"-p", prompt, "-s"}
		if permission == "full" {
			args = append(args, "--allow-all-tools")
		}
		return binary, args, nil, nil
	case "codebuddy", "claude":
		args := []string{"--verbose", "--output-format", "stream-json", "--include-partial-messages"}
		if selectedModel != "" {
			args = append(args, "--model", selectedModel)
		}
		if permission == "full" {
			// 完整访问：放开全部权限（含删除）。
			args = append(args, "--dangerously-skip-permissions")
		} else {
			// 默认：常规读写与命令放行，只拦删除类操作（-p 非交互下不能逐次确认）。
			args = append(args, "--permission-mode", "acceptEdits",
				"--allowedTools", "Read Write Edit Glob Grep Bash",
				"--disallowedTools", "Bash(rm:*) Bash(rmdir:*) Bash(unlink:*) Bash(shred:*)")
		}
		return binary, append(args, "-p", prompt), nil, nil
	case "qwen":
		// Qwen Code 与 Gemini CLI 同构：-p 非交互，--output-format json 便于汇总。
		args := []string{"--prompt", prompt, "--output-format", "json"}
		if selectedModel != "" {
			args = append(args, "--model", selectedModel)
		}
		if permission == "full" {
			args = append(args, "--approval-mode", "yolo")
		} else {
			args = append(args, "--approval-mode", "auto_edit")
		}
		return binary, args, nil, nil
	case "cursor":
		// Cursor Agent：-p 打印模式，--output-format json 输出结构化结果；
		// --force 允许自动执行命令与改动（等价完整访问）。
		args := []string{"-p", prompt, "--output-format", "json"}
		if selectedModel != "" {
			args = append(args, "--model", selectedModel)
		}
		if permission == "full" {
			args = append(args, "--force")
		}
		return binary, args, nil, nil
	case "droid":
		// Factory Droid：exec 子命令非交互，--output-format json 输出事件；
		// --auto medium/low 是自动批准档位，完整访问用 high。
		args := []string{"exec", "--output-format", "json"}
		if selectedModel != "" {
			args = append(args, "--model", selectedModel)
		}
		if permission == "full" {
			args = append(args, "--auto", "high")
		} else {
			args = append(args, "--auto", "low")
		}
		return binary, append(args, prompt), nil, nil
	case "crush":
		// Crush：run 子命令一次性执行，--quiet 关闭交互界面，-q 为兼容写法。
		args := []string{"run", "--quiet"}
		if selectedModel != "" {
			args = append(args, "--model", selectedModel)
		}
		return binary, append(args, prompt), nil, nil
	case "goose":
		// Goose：run -t 单次执行文本任务，-q 静默；扩展与权限由用户配置决定。
		args := []string{"run", "-t", prompt, "-q"}
		if selectedModel != "" {
			args = append(args, "--model", selectedModel)
		}
		return binary, args, nil, nil
	case "aider":
		// Aider：--message 非交互执行一次，--yes 自动确认，--no-auto-commits 不自动提交。
		args := []string{"--message", prompt, "--yes", "--no-auto-commits", "--no-stream"}
		if selectedModel != "" {
			args = append(args, "--model", selectedModel)
		}
		return binary, args, nil, nil
	default:
		return "", nil, nil, fmt.Errorf("执行器 %s 没有内置命令，请配置 OPENITER_EXECUTOR_CMD_%s", spec.Name, strings.ToUpper(spec.ID))
	}
}

func opencodeModelRoute(args []string) ([]string, []string) {
	if model := strings.TrimSpace(os.Getenv("OPENITER_OPENCODE_MODEL")); model != "" {
		return append(args, "--model", model), nil
	}
	base := strings.TrimSpace(os.Getenv("OPENITER_MODEL_URL"))
	model := strings.TrimSpace(os.Getenv("OPENITER_MODEL"))
	if base == "" || model == "" || os.Getenv("OPENCODE_CONFIG_CONTENT") != "" || os.Getenv("OPENCODE_CONFIG") != "" {
		return args, nil
	}
	options := map[string]string{"baseURL": strings.TrimRight(base, "/")}
	var env []string
	if key := os.Getenv("OPENITER_MODEL_KEY"); key != "" {
		options["apiKey"] = "{env:OPENITER_OPENCODE_GATEWAY_KEY}"
		env = append(env, "OPENITER_OPENCODE_GATEWAY_KEY="+key)
	}
	config, _ := json.Marshal(map[string]any{"provider": map[string]any{
		"openiter-gateway": map[string]any{
			"npm": "@ai-sdk/openai-compatible", "name": "OpenIter Gateway", "options": options,
			"models": map[string]any{model: map[string]string{"name": model}},
		},
	}})
	return append(args, "--model", "openiter-gateway/"+model, "--print-logs", "--log-level", "ERROR"), append(env, "OPENCODE_CONFIG_CONTENT="+string(config), "OPENCODE_DISABLE_MODELS_FETCH=1")
}

func parseExecutorCommandTemplate(raw string) ([]string, error) {
	if strings.HasPrefix(raw, "[") {
		var parts []string
		if err := json.Unmarshal([]byte(raw), &parts); err != nil {
			return nil, fmt.Errorf("执行器命令模板须为 JSON 字符串数组：%w", err)
		}
		if len(parts) == 0 {
			return nil, errors.New("执行器命令模板不能为空")
		}
		return parts, nil
	}
	parts := strings.Fields(raw)
	if len(parts) == 0 {
		return nil, errors.New("执行器命令模板不能为空")
	}
	return parts, nil
}

func replaceExecutorPlaceholder(value, projectDir, prompt, permission string) string {
	return strings.NewReplacer("{dir}", projectDir, "{prompt}", prompt, "{perm}", permission).Replace(value)
}

// opencodePermission 把平台权限档位翻译成 OpenCode 的非交互权限表，避免命令在等待确认时卡死。
func opencodePermission(permission string) string {
	policy := map[string]any{"bash": "deny", "external_directory": "deny", "edit": "allow", "task": "deny", "webfetch": "deny", "websearch": "deny"}
	if strings.TrimSpace(permission) == "full" {
		policy = map[string]any{"bash": "allow", "external_directory": "allow", "edit": "allow", "task": "deny", "webfetch": "allow", "websearch": "allow"}
	}
	encoded, err := json.Marshal(policy)
	if err != nil {
		return `{"bash":"deny","edit":"allow"}`
	}
	return string(encoded)
}

// executorEnv 继承用户环境（保留 OPENAI_API_KEY 等执行器凭据），
// 但剔除平台自身的 OPENITER_* 配置，避免把平台密钥透给第三方 CLI。
func executorEnv() []string {
	env := make([]string, 0, len(os.Environ())+4)
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if strings.HasPrefix(key, "OPENITER_") {
			continue
		}
		env = append(env, item)
	}
	return append(env, "CI=1", "GIT_TERMINAL_PROMPT=0", "NO_COLOR=1", "FORCE_COLOR=0")
}

func summarizeExecutorOutput(id, raw string) (string, error) {
	if id == "opencode" {
		text, err := parseOpencodeEvents(raw)
		if err != nil || strings.TrimSpace(text) != "" {
			return text, err
		}
	}
	// 以下执行器用 JSON / JSONL 输出（--output-format json、stream-json 等），
	// 原始事件里既有内部元数据也有结构化结果，兜底时绝不能把原始 JSON 当答案展示给用户。
	switch id {
	case "codebuddy", "claude", "qwen", "cursor", "droid", "codex":
		plain := make([]string, 0)
		for _, line := range strings.Split(raw, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
				continue
			}
			plain = append(plain, stripAnsi(trimmed))
		}
		return strings.Join(plain, "\n"), nil
	}
	return stripAnsi(raw), nil
}

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func stripAnsi(text string) string {
	if !strings.Contains(text, "\x1b") {
		return strings.TrimSpace(text)
	}
	return strings.TrimSpace(ansiPattern.ReplaceAllString(text, ""))
}
