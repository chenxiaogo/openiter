package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"openiter/internal/model"
)

const (
	AssistantHostListTool       = "openiter_list_hosts"
	AssistantHostExecTool       = "openiter_exec_host"
	AssistantHostListFilesTool  = "openiter_list_host_files"
	AssistantHostReadFileTool   = "openiter_read_host_file"
	AssistantHostWriteFileTool  = "openiter_write_host_file"
	assistantHostDefaultTimeout = 60 * time.Second
	assistantHostMaxTimeout     = 10 * time.Minute
	assistantHostReadBytes      = 256 << 10
	assistantHostWriteBytes     = 1 << 20
)

// AssistantHostTools 返回当前用户可访问的在线 host-agent 工具。
// 除命令执行外，补齐 k8s 运维助手里的 list_dir / read_file / write_file：
// host-agent 早已实现 file_list / file_read / file_write，平台侧此前只接了 exec，
// 导致「看看日志」「改个配置」只能靠 shell 拼命令，既不可审计也容易误伤。
func AssistantHostTools() []MCPTool {
	return []MCPTool{
		{Name: AssistantHostListTool, Description: "列出当前用户和工作空间已连接的运维主机", InputSchema: toolSchema(nil)},
		{Name: AssistantHostExecTool, Description: "在指定的在线运维主机执行 shell 命令；遵循当前会话审批策略，危险命令会被红线拦截", InputSchema: toolSchema(map[string]any{
			"device_id":   toolString("从主机列表获取的主机 ID"),
			"command":     toolString("要执行的 shell 命令"),
			"timeout_sec": toolString("超时秒数，默认 60，最大 600"),
		}, "device_id", "command")},
		{Name: AssistantHostListFilesTool, Description: "列出运维主机上的目录内容（名称/类型/大小/权限），路径留空进入账号家目录", InputSchema: toolSchema(map[string]any{
			"device_id": toolString("从主机列表获取的主机 ID"),
			"path":      toolString("主机上的目录路径，支持 ~/ 展开，留空进入家目录"),
		}, "device_id")},
		{Name: AssistantHostReadFileTool, Description: "读取运维主机上的文件内容（默认只取末尾 200 行，避免刷屏）", InputSchema: toolSchema(map[string]any{
			"device_id": toolString("从主机列表获取的主机 ID"),
			"path":      toolString("主机上的文件路径，支持 ~/ 展开"),
			"lines":     toolString("读取行数，默认 200"),
		}, "device_id", "path")},
		{Name: AssistantHostWriteFileTool, Description: "写入运维主机上的文件（默认先备份原文件）。会修改目标主机，执行前必须向用户说明改什么", InputSchema: toolSchema(map[string]any{
			"device_id": toolString("从主机列表获取的主机 ID"),
			"path":      toolString("主机上的文件路径，支持 ~/ 展开"),
			"content":   toolString("完整文件内容"),
			"backup":    toolString("是否备份原文件，true/false，默认 true"),
		}, "device_id", "path", "content")},
	}
}

// IsAssistantHostTool 判断是否为纳管主机运维工具。
func IsAssistantHostTool(name string) bool {
	switch name {
	case AssistantHostListTool, AssistantHostExecTool, AssistantHostListFilesTool, AssistantHostReadFileTool, AssistantHostWriteFileTool:
		return true
	}
	return false
}

// CallAssistantHostTool 执行纳管主机工具；AgentHub 会再次校验设备归属。
func (a *Service) CallAssistantHostTool(ctx context.Context, user model.User, name string, args map[string]any) (string, error) {
	switch name {
	case AssistantHostListTool:
		devices := AgentHub.List(user.Name, user.Space)
		items := make([]map[string]any, 0, len(devices))
		for _, device := range devices {
			items = append(items, map[string]any{
				"deviceId": device.ID,
				"name":     device.Name,
				"hostname": device.Hostname,
				"os":       device.OS,
				"ip":       device.IP,
				"online":   device.Online,
				"lastSeen": device.LastSeen,
			})
		}
		encoded, err := json.Marshal(items)
		return string(encoded), err
	case AssistantHostExecTool:
		deviceID := strings.TrimSpace(stringArg(args, "device_id"))
		command := strings.TrimSpace(stringArg(args, "command"))
		if deviceID == "" {
			return "", errors.New("请先通过 openiter_list_hosts 选择主机")
		}
		if command == "" {
			return "", errors.New("命令不能为空")
		}
		if hit, reason := assessDangerousCommand(command); hit {
			return "", errors.New(reason)
		}
		timeout := time.Duration(intArg(args, "timeout_sec", int(assistantHostDefaultTimeout/time.Second))) * time.Second
		if timeout <= 0 || timeout > assistantHostMaxTimeout {
			timeout = assistantHostDefaultTimeout
		}
		output, code, duration, err := AgentHub.AgentExec(user, deviceID, command, "", int(timeout/time.Millisecond))
		detail := fmt.Sprintf("command=%q exitCode=%d durationMs=%d", command, code, duration)
		if err != nil {
			detail += " error=" + err.Error()
		}
		a.Audit(user.Name, "assistant.host_exec", deviceID, detail, user.Space)
		if err != nil && code < 0 {
			return "", err
		}
		return renderScriptResult(output, code, err), nil
	case AssistantHostListFilesTool:
		deviceID, err := hostDeviceArg(args)
		if err != nil {
			return "", err
		}
		path := strings.TrimSpace(stringArg(args, "path"))
		entries, err := AgentHub.AgentFileList(user, deviceID, path)
		a.Audit(user.Name, "assistant.host_list_files", deviceID, "path="+path, user.Space)
		if err != nil {
			return "", err
		}
		if len(entries) == 0 {
			return "目录为空：" + orDot(path), nil
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
		lines := make([]string, 0, len(entries)+1)
		lines = append(lines, "目录："+orDot(path))
		for _, entry := range entries {
			kind := "文件"
			switch entry.Type {
			case "dir":
				kind = "目录"
			case "link":
				kind = "链接"
			}
			lines = append(lines, fmt.Sprintf("%s\t%s\t%d 字节\t%s\t%s", entry.Name, kind, entry.Size, entry.Permission, entry.Modified))
		}
		return projectToolClip(strings.Join(lines, "\n")), nil
	case AssistantHostReadFileTool:
		deviceID, err := hostDeviceArg(args)
		if err != nil {
			return "", err
		}
		path := strings.TrimSpace(stringArg(args, "path"))
		if path == "" {
			return "", errors.New("请指定要读取的文件路径")
		}
		lines := intArg(args, "lines", 200)
		if lines <= 0 || lines > 2000 {
			lines = 200
		}
		content, err := AgentHub.AgentReadFile(user, deviceID, path, assistantHostReadBytes)
		a.Audit(user.Name, "assistant.host_read_file", deviceID, "path="+path, user.Space)
		if err != nil {
			return "", err
		}
		return lastLines(content, lines), nil
	case AssistantHostWriteFileTool:
		deviceID, err := hostDeviceArg(args)
		if err != nil {
			return "", err
		}
		path := strings.TrimSpace(stringArg(args, "path"))
		if path == "" {
			return "", errors.New("请指定要写入的文件路径")
		}
		content := stringArg(args, "content")
		if len(content) > assistantHostWriteBytes {
			return "", fmt.Errorf("内容超过 %d KB，请拆分写入", assistantHostWriteBytes>>10)
		}
		backup := !strings.EqualFold(strings.TrimSpace(stringArg(args, "backup")), "false")
		err = AgentHub.AgentWriteFile(user, deviceID, path, content, backup)
		a.Audit(user.Name, "assistant.host_write_file", deviceID, fmt.Sprintf("path=%s backup=%v bytes=%d", path, backup, len(content)), user.Space)
		if err != nil {
			return "", err
		}
		message := fmt.Sprintf("已写入 %s（%d 字节）", filepath.ToSlash(path), len(content))
		if backup {
			message += "，原文件已备份为 .bak"
		}
		return message, nil
	default:
		return "", fmt.Errorf("未知主机工具：%s", name)
	}
}

// hostDeviceArg 统一校验 device_id 入参，避免每个分支重复提示。
func hostDeviceArg(args map[string]any) (string, error) {
	deviceID := strings.TrimSpace(stringArg(args, "device_id"))
	if deviceID == "" {
		return "", errors.New("请先通过 openiter_list_hosts 选择主机")
	}
	return deviceID, nil
}
