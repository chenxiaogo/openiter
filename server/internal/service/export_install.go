package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"openiter/internal/model"
)

var jsonTrailingComma = regexp.MustCompile(`,\s*([}\]])`)

// InstallExport 把生成结果写入当前机器的用户目录或项目目录。
// 演示模式（仅绑定本机）直接允许；正式部署需显式设置 OPENITER_LOCAL_INSTALL=1。
func (a *Service) InstallExport(targetID, scope, projectDir string, skillIDs ...string) (model.InstallResult, error) {
	target := exportTarget(targetID)
	if target.ID == "" {
		return model.InstallResult{}, fmt.Errorf("未知的下沉目标 %q", targetID)
	}
	if !a.Demo && os.Getenv("OPENITER_LOCAL_INSTALL") != "1" {
		return model.InstallResult{}, fmt.Errorf("本机安装未开启：请在服务端设置 OPENITER_LOCAL_INSTALL=1")
	}
	bundle, err := a.ExportBundle(targetID, skillIDs...)
	if err != nil {
		return model.InstallResult{}, err
	}
	root, err := InstallRoot(scope, projectDir)
	if err != nil {
		return model.InstallResult{}, err
	}
	result := model.InstallResult{
		Target:     targetID,
		TargetName: target.Name,
		Root:       root,
		Scope:      scope,
		Files:      []model.InstalledFile{},
		Warnings:   bundle.Warnings,
	}
	if scope == "" || scope == "user" {
		result.Scope = "user"
	}
	installed, err := InstallFiles(targetID, result.Scope, root, bundle.Files)
	if err != nil {
		return model.InstallResult{}, err
	}
	result.Files = installed
	return result, nil
}

// InstallFiles 把配置包写入指定根目录，供本机直装与远程 agent 共用。
func InstallFiles(targetID, scope, root string, files []model.ExportFile) ([]model.InstalledFile, error) {
	installed := make([]model.InstalledFile, 0, len(files))
	for _, file := range files {
		if file.Path == "OPENITER-README.md" {
			continue
		}
		rel := installRelPath(targetID, scope, file.Path)
		full, err := safeInstallPath(root, rel)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			return nil, fmt.Errorf("创建目录失败：%w", err)
		}
		status := ""
		if isInstallConfig(file.Path) {
			var text string
			if strings.HasSuffix(full, ".json") {
				text, status, err = mergeJSONConfig(full, file.Content)
			} else {
				text, status, err = mergeTOMLConfig(full, file.Content)
			}
			if err != nil {
				return nil, fmt.Errorf("合并 %s 失败：%w", rel, err)
			}
			if err := os.WriteFile(full, []byte(text), 0600); err != nil {
				return nil, fmt.Errorf("写入 %s 失败：%w", rel, err)
			}
		} else {
			if _, statErr := os.Stat(full); statErr == nil {
				status = "updated"
			} else if os.IsNotExist(statErr) {
				status = "created"
			} else {
				return nil, fmt.Errorf("检查 %s 失败：%w", rel, statErr)
			}
			if err := os.WriteFile(full, []byte(file.Content), 0600); err != nil {
				return nil, fmt.Errorf("写入 %s 失败：%w", rel, err)
			}
		}
		installed = append(installed, model.InstalledFile{Path: rel, Status: status})
	}
	return installed, nil
}

func InstallRoot(scope, projectDir string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", "user":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("无法定位当前用户目录：%w", err)
		}
		return home, nil
	case "project":
		dir := strings.TrimSpace(projectDir)
		if dir == "" {
			current, err := os.Getwd()
			if err != nil {
				return "", err
			}
			dir = current
		}
		if !filepath.IsAbs(dir) {
			return "", fmt.Errorf("项目目录需要绝对路径")
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("项目目录不存在或不是目录")
		}
		return dir, nil
	default:
		return "", fmt.Errorf("未知的安装范围 %q", scope)
	}
}

func isInstallConfig(path string) bool {
	switch path {
	case "config.toml", ".mcp.json", "opencode.json", ".gemini/settings.json":
		return true
	}
	return false
}

func installRelPath(targetID, scope, path string) string {
	if scope == "project" {
		return path
	}
	switch {
	case path == "config.toml":
		return ".codex/config.toml"
	case path == ".mcp.json" && targetID == "claude":
		return ".claude.json"
	case path == ".mcp.json" && targetID == "copilot":
		return ".copilot/mcp-config.json"
	case path == ".mcp.json":
		return ".codebuddy/.mcp.json"
	case targetID == "copilot" && strings.HasPrefix(path, ".github/skills/"):
		return ".copilot/skills/" + strings.TrimPrefix(path, ".github/skills/")
	case path == "opencode.json":
		return ".config/opencode/opencode.json"
	case targetID == "opencode" && strings.HasPrefix(path, ".opencode/skills/"):
		return ".config/opencode/" + strings.TrimPrefix(path, ".opencode/")
	}
	return path
}

func safeInstallPath(root, rel string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("非法安装路径 %q", rel)
	}
	full := filepath.Join(root, clean)
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	fullAbs, err := filepath.Abs(full)
	if err != nil {
		return "", err
	}
	if fullAbs != rootAbs && !strings.HasPrefix(fullAbs, rootAbs+string(filepath.Separator)) {
		return "", fmt.Errorf("安装路径越出根目录 %q", rel)
	}
	return full, nil
}

func stripJSONComments(text string) string {
	var b strings.Builder
	inString, escaped := false, false
	lineComment, blockComment := false, false
	for i := 0; i < len(text); i++ {
		char := text[i]
		if lineComment {
			if char == '\n' {
				lineComment = false
				b.WriteByte(char)
			}
			continue
		}
		if blockComment {
			if char == '*' && i+1 < len(text) && text[i+1] == '/' {
				blockComment = false
				i++
			} else if char == '\n' {
				b.WriteByte(char)
			}
			continue
		}
		if inString {
			b.WriteByte(char)
			switch {
			case escaped:
				escaped = false
			case char == '\\':
				escaped = true
			case char == '"':
				inString = false
			}
			continue
		}
		if char == '"' {
			inString = true
			b.WriteByte(char)
			continue
		}
		if char == '/' && i+1 < len(text) && text[i+1] == '/' {
			lineComment = true
			i++
			continue
		}
		if char == '/' && i+1 < len(text) && text[i+1] == '*' {
			blockComment = true
			i++
			continue
		}
		b.WriteByte(char)
	}
	return jsonTrailingComma.ReplaceAllString(b.String(), "$1")
}

func mergeJSONText(existingText, content string) (string, error) {
	incoming := map[string]any{}
	if err := json.Unmarshal([]byte(content), &incoming); err != nil {
		return "", err
	}
	existing := map[string]any{}
	if strings.TrimSpace(existingText) != "" {
		if err := json.Unmarshal([]byte(stripJSONComments(existingText)), &existing); err != nil {
			return "", fmt.Errorf("已有配置不是合法 JSON/JSONC，未覆盖")
		}
	}
	for key, value := range incoming {
		incomingMap, ok := value.(map[string]any)
		if !ok {
			existing[key] = value
			continue
		}
		current, ok := existing[key].(map[string]any)
		if !ok {
			current = map[string]any{}
		}
		for name, entry := range incomingMap {
			current[name] = entry
		}
		existing[key] = current
	}
	payload, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return "", err
	}
	return string(payload) + "\n", nil
}

func mergeJSONConfig(path, content string) (string, string, error) {
	raw, err := os.ReadFile(path)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return "", "", err
	}
	text, err := mergeJSONText(string(raw), content)
	if err != nil {
		return "", "", err
	}
	if missing {
		return text, "created", nil
	}
	return text, "merged", nil
}

type tomlBlock struct {
	header string
	lines  []string
}

func splitTOML(text string) ([]string, []tomlBlock) {
	var preamble []string
	var blocks []tomlBlock
	index := -1
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			blocks = append(blocks, tomlBlock{header: trimmed})
			index = len(blocks) - 1
			continue
		}
		if index < 0 {
			preamble = append(preamble, line)
		} else {
			blocks[index].lines = append(blocks[index].lines, line)
		}
	}
	return preamble, blocks
}

func mergeTOMLText(existingText, content string) string {
	_, incoming := splitTOML(content)
	preamble := []string{"# 由 OpenIter「能力下沉」安装，后续合并会保留其他段落。"}
	existing := []tomlBlock{}
	if strings.TrimSpace(existingText) != "" {
		preamble, existing = splitTOML(existingText)
	}
	index := map[string]int{}
	for i, block := range existing {
		index[block.header] = i
	}
	for _, block := range incoming {
		if i, ok := index[block.header]; ok {
			existing[i] = block
			continue
		}
		index[block.header] = len(existing)
		existing = append(existing, block)
	}
	var out strings.Builder
	head := strings.TrimRight(strings.Join(preamble, "\n"), "\n")
	if head != "" {
		out.WriteString(head + "\n\n")
	}
	for i, block := range existing {
		if i > 0 {
			out.WriteString("\n")
		}
		out.WriteString(block.header + "\n")
		body := strings.TrimRight(strings.Join(block.lines, "\n"), "\n")
		if body != "" {
			out.WriteString(body + "\n")
		}
	}
	return out.String()
}

func mergeTOMLConfig(path, content string) (string, string, error) {
	raw, err := os.ReadFile(path)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return "", "", err
	}
	text := mergeTOMLText(string(raw), content)
	if missing {
		return text, "created", nil
	}
	return text, "merged", nil
}
