package model

import "time"

// ExportTarget 描述一个可接收 OpenIter 能力下沉的目标工具。
type ExportTarget struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ConfigPath  string `json:"configPath"`
	SkillsPath  string `json:"skillsPath"`
	Docs        string `json:"docs"`
}

// ExportTargets 返回按推荐顺序排列的下沉目标。
func ExportTargets() []ExportTarget {
	return []ExportTarget{
		{ID: "codex", Name: "Codex CLI", Description: "OpenAI 官方命令行工具 · MCP 走 config.toml，Skills 走 ~/.codex/skills/", ConfigPath: "~/.codex/config.toml", SkillsPath: "~/.codex/skills/", Docs: "https://developers.openai.com/codex/mcp"},
		{ID: "codebuddy", Name: "CodeBuddy", Description: "腾讯云代码助手 IDE / CLI · MCP 走 .mcp.json，Skills 走 .codebuddy/skills/", ConfigPath: ".mcp.json", SkillsPath: ".codebuddy/skills/", Docs: "https://www.codebuddy.ai/docs/zh/cli/mcp"},
		{ID: "claude", Name: "Claude Code", Description: "项目级斜杠命令、Skills 和 MCP", ConfigPath: ".mcp.json", SkillsPath: ".claude/skills/", Docs: "https://code.claude.com/docs/en/skills"},
		{ID: "opencode", Name: "OpenCode", Description: "开源 AI 编码 Agent · MCP 走 opencode.json，Skills 走 .opencode/skills/", ConfigPath: "opencode.json", SkillsPath: ".opencode/skills/", Docs: "https://opencode.ai/docs/mcp"},
		{ID: "workbuddy", Name: "WorkBuddy", Description: "腾讯 WorkBuddy Code CLI · 与 CodeBuddy 同构，共用 .codebuddy 目录", ConfigPath: ".mcp.json", SkillsPath: ".codebuddy/skills/", Docs: "https://www.workbuddy.cn/docs/cli/mcp"},
		{ID: "gemini", Name: "Gemini CLI", Description: "Google 编码 Agent · MCP 配置写入 Gemini settings，技能使用 Agent Skills", ConfigPath: ".gemini/settings.json", SkillsPath: ".gemini/skills/", Docs: "https://github.com/google-gemini/gemini-cli"},
		{ID: "copilot", Name: "GitHub Copilot CLI", Description: "GitHub 终端编码 Agent · 支持 HTTP MCP 与 Agent Skills", ConfigPath: ".mcp.json", SkillsPath: ".github/skills/", Docs: "https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers"},
	}
}

// ExportFile 是下沉产物中的一个文件，path 相对于包根目录。
type ExportFile struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Language string `json:"language,omitempty"`
	Note     string `json:"note,omitempty"`
}

// ExportBundle 是一次下沉的完整产物。
type ExportBundle struct {
	Target      string       `json:"target"`
	TargetName  string       `json:"targetName"`
	Files       []ExportFile `json:"files"`
	Warnings    []string     `json:"warnings,omitempty"`
	EnvVars     []string     `json:"envVars,omitempty"`
	InstallHint string       `json:"installHint"`
	GeneratedAt time.Time    `json:"generatedAt"`
}

// InstalledFile 记录单个文件在本机的安装结果。
type InstalledFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

// InstallResult 是一次本机安装的结果。
type InstallResult struct {
	Target     string          `json:"target"`
	TargetName string          `json:"targetName"`
	Root       string          `json:"root"`
	Scope      string          `json:"scope"`
	Files      []InstalledFile `json:"files"`
	Warnings   []string        `json:"warnings,omitempty"`
}
