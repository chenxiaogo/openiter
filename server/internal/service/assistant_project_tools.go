package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"openiter/internal/model"
)

// 项目工具：移植自 k8s 平台运维助手的 exec_command / list_dir / read_file / write_file
// （server/internal/service/ops_assistant.go）。差异是作用域从「纳管主机」换成「对话里选中的本机项目」：
// 路径一律收敛在项目目录内，命令以项目目录为工作目录，写操作和执行走人工确认。

const (
	ProjectToolListFiles  = "openiter_list_files"
	ProjectToolReadFile   = "openiter_read_file"
	ProjectToolWriteFile  = "openiter_write_file"
	ProjectToolRunScript  = "openiter_run_script"
	ProjectToolPlaywright = "openiter_playwright"

	projectToolReadLimit  = 200
	projectToolReadBytes  = 256 << 10
	projectToolWriteBytes = 1 << 20
	projectToolDefaultRun = 120 * time.Second
	projectToolMaxRun     = 600 * time.Second
	projectToolOutputCap  = 8000
)

// AssistantProjectTools 返回选中项目后追加给模型的项目工具。
func AssistantProjectTools() []MCPTool {
	return []MCPTool{
		{Name: ProjectToolListFiles, Description: "列出所选本机项目内的目录内容（名称/类型/大小）", InputSchema: toolSchema(map[string]any{
			"path": toolString("项目内的目录路径，留空表示项目根目录"),
		})},
		{Name: ProjectToolReadFile, Description: "读取所选本机项目内的文件内容（默认取末尾 200 行，避免刷屏）", InputSchema: toolSchema(map[string]any{
			"path":  toolString("项目内的文件路径"),
			"lines": toolString("读取行数，默认 200"),
		}, "path")},
		{Name: ProjectToolWriteFile, Description: "写入所选本机项目内的文件（默认先备份原文件）。会修改项目文件，执行前必须向用户说明改什么", InputSchema: toolSchema(map[string]any{
			"path":    toolString("项目内的文件路径"),
			"content": toolString("完整文件内容"),
			"backup":  toolString("是否备份原文件，true/false，默认 true"),
		}, "path", "content")},
		{Name: ProjectToolRunScript, Description: "在所选本机项目的目录里执行一条 shell 命令，返回退出码与输出。危险命令会被红线拦截", InputSchema: toolSchema(map[string]any{
			"command":     toolString("要执行的 shell 命令"),
			"timeout_sec": toolString("超时秒数，默认 120，最大 600"),
		}, "command")},
		{Name: ProjectToolPlaywright, Description: "用 Playwright 打开运行中的项目页面并截图。仅在本次改动涉及页面/样式且需要肉眼核对渲染结果时按需调用；纯后端、配置、文档类改动不要启动浏览器。不要为了确认而反复截图，一次即可。", InputSchema: toolSchema(map[string]any{
			"url": toolString("本机项目正在监听的环回地址，带实际端口和页面路由，例如 http://127.0.0.1:5173/settings"),
		}, "url")},
	}
}

// IsAssistantProjectTool 判断工具名是否属于项目工具，供对话派发时区分。
func IsAssistantProjectTool(name string) bool {
	switch name {
	case ProjectToolListFiles, ProjectToolReadFile, ProjectToolWriteFile, ProjectToolRunScript, ProjectToolPlaywright:
		return true
	}
	return false
}

func toolString(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func toolSchema(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// CallAssistantProjectTool 执行项目工具。远端研发机项目经 host-agent 通道执行，平台主机项目直接本机执行。
func (a *Service) CallAssistantProjectTool(ctx context.Context, user model.User, project model.LocalProject, name string, args map[string]any) (string, error) {
	if strings.TrimSpace(project.ProjectDir) == "" {
		return "", errors.New("当前对话还没有选择本机项目，请先在输入框下方选择项目")
	}
	switch name {
	case ProjectToolListFiles:
		return projectListFiles(ctx, user, project, args)
	case ProjectToolReadFile:
		return projectReadFile(ctx, user, project, args)
	case ProjectToolWriteFile:
		return projectWriteFile(ctx, user, project, args)
	case ProjectToolRunScript:
		return projectRunScript(ctx, user, project, args)
	case ProjectToolPlaywright:
		if project.DeviceID != "" {
			return "", errors.New("Playwright 页面检查需要平台主机上的本机项目")
		}
		return captureChatPreview(ctx, stringArg(args, "url"))
	}
	return "", fmt.Errorf("未知项目工具：%s", name)
}

func projectListFiles(ctx context.Context, user model.User, project model.LocalProject, args map[string]any) (string, error) {
	target, rel, err := projectToolPath(project, stringArg(args, "path"))
	if err != nil {
		return "", err
	}
	if project.DeviceID != "" {
		output, _, _, err := AgentHub.AgentExec(user, project.DeviceID, "ls -la -- "+shellQuote(target), project.ProjectDir, int(projectToolDefaultRun/time.Millisecond))
		return projectToolClip(output), err
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return "", err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	lines := make([]string, 0, len(entries)+1)
	lines = append(lines, "目录："+filepath.ToSlash(orDot(rel)))
	for _, entry := range entries {
		detail, err := entry.Info()
		if err != nil {
			lines = append(lines, entry.Name())
			continue
		}
		kind := "文件"
		if entry.IsDir() {
			kind = "目录"
		}
		lines = append(lines, fmt.Sprintf("%s\t%s\t%d 字节", entry.Name(), kind, detail.Size()))
	}
	if len(entries) == 0 {
		lines = append(lines, "（空目录）")
	}
	return projectToolClip(strings.Join(lines, "\n")), nil
}

func projectReadFile(ctx context.Context, user model.User, project model.LocalProject, args map[string]any) (string, error) {
	target, rel, err := projectToolPath(project, stringArg(args, "path"))
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(rel) == "" {
		return "", errors.New("请指定要读取的文件路径")
	}
	lines := intArg(args, "lines", projectToolReadLimit)
	if lines <= 0 || lines > 2000 {
		lines = projectToolReadLimit
	}
	if project.DeviceID != "" {
		content, err := AgentHub.AgentFileRead(user, project.DeviceID, project.ProjectDir, filepath.ToSlash(rel), projectToolReadBytes)
		if err != nil {
			return "", err
		}
		return lastLines(content, lines), nil
	}
	file, err := os.Open(target)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("目标是目录，请用 " + ProjectToolListFiles)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("只能读取普通文件")
	}
	if info.Size() > projectToolReadBytes {
		if _, err := file.Seek(info.Size()-projectToolReadBytes, 0); err != nil {
			return "", err
		}
	}
	data := make([]byte, projectToolReadBytes)
	read, err := file.Read(data)
	if err != nil && read == 0 {
		return "", err
	}
	return lastLines(string(data[:read]), lines), nil
}

func projectWriteFile(_ context.Context, user model.User, project model.LocalProject, args map[string]any) (string, error) {
	content := stringArg(args, "content")
	if len(content) > projectToolWriteBytes {
		return "", fmt.Errorf("内容超过 %d KB，请拆分写入", projectToolWriteBytes>>10)
	}
	target, rel, err := projectToolPath(project, stringArg(args, "path"))
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(rel) == "" {
		return "", errors.New("请指定要写入的文件路径")
	}
	if project.DeviceID != "" {
		backup := !strings.EqualFold(strings.TrimSpace(stringArg(args, "backup")), "false")
		if err := AgentHub.AgentFileWrite(user, project.DeviceID, project.ProjectDir, filepath.ToSlash(rel), content, backup); err != nil {
			return "", err
		}
		return fmt.Sprintf("已写入 %s（%d 字节）", filepath.ToSlash(rel), len(content)), nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	backupPath := ""
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		if !strings.EqualFold(strings.TrimSpace(stringArg(args, "backup")), "false") {
			backupPath = target + ".bak"
			if data, err := os.ReadFile(target); err == nil {
				if err := os.WriteFile(backupPath, data, info.Mode().Perm()); err != nil {
					return "", err
				}
			}
		}
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		return "", err
	}
	message := fmt.Sprintf("已写入 %s（%d 字节）", filepath.ToSlash(rel), len(content))
	if backupPath != "" {
		message += "，原文件已备份为 " + filepath.ToSlash(rel) + ".bak"
	}
	return message, nil
}

func projectRunScript(ctx context.Context, user model.User, project model.LocalProject, args map[string]any) (string, error) {
	command := strings.TrimSpace(stringArg(args, "command"))
	if command == "" {
		return "", errors.New("命令不能为空")
	}
	timeout := time.Duration(intArg(args, "timeout_sec", int(projectToolDefaultRun/time.Second))) * time.Second
	if timeout <= 0 || timeout > projectToolMaxRun {
		timeout = projectToolDefaultRun
	}
	if project.DeviceID != "" {
		output, code, _, err := AgentHub.AgentExec(user, project.DeviceID, command, project.ProjectDir, int(timeout/time.Millisecond))
		if err != nil && code < 0 {
			return "", err
		}
		return renderScriptResult(output, code, err), nil
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "/bin/sh", "-c", command)
	cmd.Dir = project.ProjectDir
	cmd.WaitDelay = 2 * time.Second
	output, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
			err = nil
		} else if runCtx.Err() != nil {
			return projectToolClip(string(output)) + fmt.Sprintf("\n\n[超时] 命令超过 %s 被终止", timeout), nil
		} else {
			return "", err
		}
	}
	return renderScriptResult(string(output), code, err), nil
}

func renderScriptResult(output string, code int, err error) string {
	var text strings.Builder
	fmt.Fprintf(&text, "退出码：%d\n", code)
	if body := strings.TrimSpace(output); body != "" {
		text.WriteString(projectToolClip(body))
	} else {
		text.WriteString("（无输出）")
	}
	if err != nil {
		fmt.Fprintf(&text, "\n\n错误：%v", err)
	}
	return text.String()
}

// projectToolPath 把工具入参收敛到项目目录内，返回绝对路径与相对项目根的路径。
func projectToolPath(project model.LocalProject, path string) (string, string, error) {
	root, err := filepath.Abs(strings.TrimSpace(project.ProjectDir))
	if err != nil {
		return "", "", err
	}
	path = strings.TrimSpace(path)
	if path == "" {
		path = "."
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	target := filepath.Clean(path)
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return "", "", errors.New("路径无法解析：" + path)
	}
	if rel != "." && (rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator))) {
		return "", "", errors.New("路径超出项目目录：" + path)
	}
	if rel == "." {
		rel = ""
	}
	return target, rel, nil
}

func lastLines(content string, lines int) string {
	if strings.TrimSpace(content) == "" {
		return "（文件为空）"
	}
	all := strings.Split(strings.TrimRight(content, "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
		return "[仅显示末尾 " + fmt.Sprint(lines) + " 行]\n" + strings.Join(all, "\n")
	}
	return strings.Join(all, "\n")
}

func projectToolClip(text string) string {
	runes := []rune(text)
	if len(runes) <= projectToolOutputCap {
		return text
	}
	return string(runes[:projectToolOutputCap]) + "\n…（输出过长，已截断）"
}

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}

func intArg(args map[string]any, key string, fallback int) int {
	switch typed := args[key].(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		var parsed int
		if _, err := fmt.Sscan(strings.TrimSpace(typed), &parsed); err == nil {
			return parsed
		}
	}
	return fallback
}

func orDot(rel string) string {
	if strings.TrimSpace(rel) == "" {
		return "."
	}
	return rel
}

// shellQuote 用单引号包裹参数，供远端主机执行时安全拼命令。
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
