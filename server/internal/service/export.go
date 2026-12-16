package service

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"openiter/internal/model"
)

var exportSlugPattern = regexp.MustCompile(`[^a-z0-9]+`)

func exportSlug(value string) string {
	return strings.Trim(exportSlugPattern.ReplaceAllString(strings.ToLower(strings.TrimSpace(value)), "-"), "-")
}

func exportYAMLQuote(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	value = strings.ReplaceAll(value, "\r", `\r`)
	return `"` + value + `"`
}

func exportTarget(id string) model.ExportTarget {
	for _, target := range model.ExportTargets() {
		if target.ID == id {
			return target
		}
	}
	return model.ExportTarget{}
}

type exportMCP struct {
	ID         string
	Name       string
	Transport  string
	Address    string
	AddressRef string
	TokenRef   string
	Tools      []string
	ReadOnly   bool
}

type exportSkill struct {
	ID          string
	Name        string
	Description string
	Content     string
	Dir         string
}

func (a *Service) exportSources(data *model.Data) ([]exportMCP, []exportSkill, []string, []string) {
	var warnings, envVars []string
	seenEnv := map[string]bool{}
	addEnv := func(ref string) {
		ref = strings.TrimSpace(ref)
		if ref == "" || seenEnv[ref] {
			return
		}
		seenEnv[ref] = true
		envVars = append(envVars, ref)
	}

	servers := make([]exportMCP, 0, len(data.MCPServers))
	for _, item := range data.MCPServers {
		if !item.Enabled {
			continue
		}
		address := strings.TrimSpace(os.Getenv(item.URLRef))
		if address == "" {
			warnings = append(warnings, fmt.Sprintf("MCP「%s」的端点环境变量 %s 未设置，配置中保留了占位符；请在目标工具运行环境设置该变量或手工替换。", item.Name, item.URLRef))
		}
		addEnv(item.URLRef)
		addEnv(item.HeadersRef)
		transport := strings.ToLower(strings.TrimSpace(item.Transport))
		switch transport {
		case "sse":
		case "streamable-http", "http", "":
			transport = "http"
		default:
			transport = "http"
		}
		servers = append(servers, exportMCP{
			ID:         item.ID,
			Name:       item.Name,
			Transport:  transport,
			Address:    address,
			AddressRef: item.URLRef,
			TokenRef:   strings.TrimSpace(item.HeadersRef),
			Tools:      append([]string(nil), item.Tools...),
			ReadOnly:   item.ReadOnly,
		})
	}
	sort.Slice(servers, func(i, j int) bool { return servers[i].ID < servers[j].ID })

	used := map[string]bool{}
	skills := make([]exportSkill, 0, len(data.Assistant.Skills))
	for _, item := range data.Assistant.Skills {
		if !item.Enabled || strings.TrimSpace(item.Content) == "" {
			continue
		}
		dir := exportSlug(item.Name)
		if dir == "" {
			dir = exportSlug(item.ID)
		}
		if dir == "" {
			dir = "skill"
		}
		base := dir
		for suffix := 2; used[dir]; suffix++ {
			dir = base + "-" + strconv.Itoa(suffix)
		}
		used[dir] = true
		skills = append(skills, exportSkill{
			ID:          item.ID,
			Name:        strings.TrimSpace(item.Name),
			Description: strings.TrimSpace(item.Description),
			Content:     strings.TrimSpace(item.Content),
			Dir:         dir,
		})
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
	return servers, skills, warnings, envVars
}

func skillDocument(skill exportSkill) string {
	name := skill.Name
	if name == "" {
		name = skill.Dir
	}
	description := skill.Description
	if description == "" {
		description = "OpenIter 下沉的技能：" + name
	}
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", exportYAMLQuote(name))
	fmt.Fprintf(&b, "description: %s\n", exportYAMLQuote(description))
	b.WriteString("---\n\n")
	b.WriteString(skill.Content)
	b.WriteString("\n")
	return b.String()
}

func skillFiles(base string, skills []exportSkill) []model.ExportFile {
	files := make([]model.ExportFile, 0, len(skills))
	for _, skill := range skills {
		files = append(files, model.ExportFile{
			Path:     base + "/" + skill.Dir + "/SKILL.md",
			Content:  skillDocument(skill),
			Language: "markdown",
			Note:     "技能「" + skill.Name + "」",
		})
	}
	return files
}

func renderCodexFiles(servers []exportMCP, skills []exportSkill, envVars []string) []model.ExportFile {
	var b strings.Builder
	b.WriteString("# 由 OpenIter「能力下沉」生成：MCP 端点来自平台配置，鉴权仅引用环境变量名，密钥不落盘。\n")
	b.WriteString("# 若已有 config.toml，请把下面的片段合并进去，不要整文件覆盖。\n\n")
	b.WriteString("[features]\nskills = true\n\n")
	for _, item := range servers {
		fmt.Fprintf(&b, "[mcp_servers.%s]\n", exportYAMLQuote(item.ID))
		address := item.Address
		if address == "" {
			address = "${" + item.AddressRef + "}"
		}
		fmt.Fprintf(&b, "url = %s\n", strconv.Quote(address))
		if item.TokenRef != "" {
			fmt.Fprintf(&b, "bearer_token_env_var = %s\n", strconv.Quote(item.TokenRef))
		}
		if len(item.Tools) > 0 {
			quoted := make([]string, 0, len(item.Tools))
			for _, tool := range item.Tools {
				quoted = append(quoted, strconv.Quote(tool))
			}
			fmt.Fprintf(&b, "enabled_tools = [%s]\n", strings.Join(quoted, ", "))
		}
		approval := "prompt"
		if item.ReadOnly {
			approval = "auto"
		}
		fmt.Fprintf(&b, "default_tools_approval_mode = %s\n", strconv.Quote(approval))
		b.WriteString("enabled = true\n\n")
	}
	files := []model.ExportFile{{
		Path:     "config.toml",
		Content:  b.String(),
		Language: "toml",
		Note:     "合并到 ~/.codex/config.toml（或项目级 .codex/config.toml）",
	}}
	files = append(files, skillFiles(".codex/skills", skills)...)
	return files
}

func renderMCPEntry(item exportMCP, opencode bool) map[string]any {
	address := item.Address
	if address == "" {
		address = "${" + item.AddressRef + "}"
	}
	entry := map[string]any{}
	if opencode {
		entry["type"] = "remote"
		entry["url"] = address
		entry["enabled"] = true
	} else {
		entry["type"] = item.Transport
		entry["url"] = address
		entry["description"] = item.Name
	}
	if item.TokenRef != "" {
		entry["headers"] = map[string]string{"Authorization": "Bearer ${" + item.TokenRef + "}"}
	}
	return entry
}

func renderGeminiFiles(servers []exportMCP, skills []exportSkill) []model.ExportFile {
	items := map[string]any{}
	for _, item := range servers {
		address := item.Address
		if address == "" {
			address = "${" + item.AddressRef + "}"
		}
		entry := map[string]any{"url": address, "description": item.Name}
		if item.Transport == "sse" {
			entry["type"] = "sse"
		}
		if item.TokenRef != "" {
			entry["headers"] = map[string]string{"Authorization": "Bearer ${" + item.TokenRef + "}"}
		}
		items[item.ID] = entry
	}
	payload, _ := json.MarshalIndent(map[string]any{"mcpServers": items}, "", "  ")
	files := []model.ExportFile{{Path: ".gemini/settings.json", Content: string(payload), Language: "json", Note: "Gemini CLI MCP 配置"}}
	return append(files, skillFiles(".gemini/skills", skills)...)
}

func renderCopilotFiles(servers []exportMCP, skills []exportSkill) []model.ExportFile {
	items := map[string]any{}
	for _, item := range servers {
		transport := "http"
		if item.Transport == "sse" {
			transport = "sse"
		}
		address := item.Address
		if address == "" {
			address = "${" + item.AddressRef + "}"
		}
		entry := map[string]any{"type": transport, "url": address}
		if item.TokenRef != "" {
			entry["headers"] = map[string]string{"Authorization": "Bearer ${" + item.TokenRef + "}"}
		}
		if len(item.Tools) > 0 {
			entry["tools"] = item.Tools
		} else {
			entry["tools"] = []string{"*"}
		}
		items[item.ID] = entry
	}
	payload, _ := json.MarshalIndent(map[string]any{"mcpServers": items}, "", "  ")
	files := []model.ExportFile{{Path: ".mcp.json", Content: string(payload), Language: "json", Note: "GitHub Copilot CLI MCP 配置"}}
	return append(files, skillFiles(".github/skills", skills)...)
}

func renderJSONFiles(target string, servers []exportMCP, skills []exportSkill) []model.ExportFile {
	opencode := target == "opencode"
	if target == "gemini" {
		return renderGeminiFiles(servers, skills)
	}
	if target == "copilot" {
		return renderCopilotFiles(servers, skills)
	}
	items := map[string]any{}
	for _, item := range servers {
		items[item.ID] = renderMCPEntry(item, opencode)
	}
	var config map[string]any
	path := ".mcp.json"
	language := "json"
	if opencode {
		config = map[string]any{"$schema": "https://opencode.ai/config.json", "mcp": items}
		path = "opencode.json"
	} else {
		config = map[string]any{"mcpServers": items}
	}
	payload, _ := json.MarshalIndent(config, "", "  ")
	files := []model.ExportFile{{
		Path:     path,
		Content:  string(payload),
		Language: language,
		Note:     "项目级 MCP 配置，放到目标项目根目录",
	}}
	directory := ".codebuddy"
	switch target {
	case "opencode":
		directory = ".opencode"
	case "claude":
		directory = ".claude"
	}
	files = append(files, skillFiles(directory+"/skills", skills)...)
	if target == "codebuddy" || target == "workbuddy" || target == "claude" {
		for _, skill := range skills {
			description := skill.Description
			if description == "" {
				description = skill.Name
			}
			files = append(files, model.ExportFile{
				Path:     directory + "/commands/" + skill.Dir + ".md",
				Content:  fmt.Sprintf("---\ndescription: %s\n---\n\n%s\n\n$ARGUMENTS\n", exportYAMLQuote(description), skill.Content),
				Language: "markdown",
				Note:     "命令 /" + skill.Dir,
			})
		}
	}
	return files
}

func renderReadme(target model.ExportTarget, servers []exportMCP, skills []exportSkill, warnings, envVars []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# OpenIter 能力下沉 → %s\n\n", target.Name)
	fmt.Fprintf(&b, "本包包含 %d 个 MCP 服务、%d 个技能，来源为平台的「MCP 服务」与「AI 助手设置」。\n\n", len(servers), len(skills))
	b.WriteString("## 安装\n\n")
	b.WriteString("公网部署时，先在目标电脑启动 host-agent（复制自 aiagent 的 server/cmd/host-agent），平台即可通过反向隧道下发：\n\n")
	b.WriteString("```bash\ngo run ./cmd/host-agent -server wss://<平台地址>/api/agent/connect -token <设备ID> -user <平台账号> -password <密码>\n```\n\n")
	b.WriteString("随后在 OpenIter「能力下沉」页选择在线代理并点击「下发到本机」；已有配置会按段落合并，不会整体覆盖。\n\n")
	b.WriteString("手工安装方式：\n\n")
	switch target.ID {
	case "codex":
		b.WriteString("```bash\n# 合并 config.toml 到用户级或项目级配置（已存在时请先手工合并，勿直接覆盖）\nmkdir -p ~/.codex\ncp config.toml ~/.codex/config.toml\ncp -r .codex/skills ~/.codex/skills/\n```\n\n")
	case "gemini":
		b.WriteString("将 `.gemini/settings.json` 合并到 Gemini CLI 用户配置，并将 `.gemini/skills/` 放到用户目录或项目根目录。\n\n")
	case "copilot":
		b.WriteString("将 `.mcp.json` 放到项目根目录；将 `.github/skills/` 放到项目中。用户级 MCP 配置可合并到 `~/.copilot/mcp-config.json`。\n\n")
	case "opencode":
		b.WriteString("```bash\ncp opencode.json <项目根目录>/opencode.json\ncp -r .opencode/skills <项目根目录>/.opencode/\n```\n\n")
	default:
		directory := ".codebuddy"
		if target.ID == "claude" {
			directory = ".claude"
		}
		fmt.Fprintf(&b, "将 `%s/commands/` 与 `%s/skills/` 合并到项目中，并把 `.mcp.json` 中的条目合并到项目根目录的 MCP 配置。\n\n", directory, directory)
	}
	if len(envVars) > 0 {
		b.WriteString("## 环境变量\n\n配置只引用变量名，密钥不写入文件。请先设置：\n\n")
		for _, ref := range envVars {
			fmt.Fprintf(&b, "- `%s`（MCP 端点或鉴权 token）\n", ref)
		}
		b.WriteString("\n")
	}
	if len(warnings) > 0 {
		b.WriteString("## 注意\n\n")
		for _, warning := range warnings {
			fmt.Fprintf(&b, "- %s\n", warning)
		}
		b.WriteString("\n")
	}
	if target.ID == "codex" {
		b.WriteString("> Codex 的 `url` 不支持 `${VAR}` 展开。若上面出现占位符，请先把对应环境变量的值填入 `config.toml` 的 `url`，或设置后重新导出。\n\n")
	}
	b.WriteString("## 校验\n\n")
	fmt.Fprintf(&b, "- 配置说明：%s\n", target.Docs)
	b.WriteString("- CodeBuddy / WorkBuddy 可用 `/mcp` 查看连通性；Codex 可用 `codex mcp list`；OpenCode 启动后查看 MCP 状态。\n")
	return b.String()
}

// ExportBundle 根据平台当前配置生成目标工具的配置包。
func (a *Service) ExportBundle(targetID string, skillIDs ...string) (model.ExportBundle, error) {
	target := exportTarget(targetID)
	if target.ID == "" {
		return model.ExportBundle{}, fmt.Errorf("未知的下沉目标 %q", targetID)
	}
	data, err := a.Data()
	if err != nil {
		return model.ExportBundle{}, err
	}
	servers, skills, warnings, envVars := a.exportSources(&data)
	if len(skillIDs) > 0 {
		skills = slices.DeleteFunc(skills, func(skill exportSkill) bool {
			return !slices.Contains(skillIDs, skill.ID)
		})
		servers, warnings, envVars = nil, nil, nil
		if len(skills) == 0 {
			return model.ExportBundle{}, fmt.Errorf("该智能体没有可下发的已启用技能")
		}
	}
	if len(skills) == 0 {
		warnings = append(warnings, "当前没有启用的技能。在 AI 助手设置中新增或启用技能后，刷新配置包预览。")
	}
	var files []model.ExportFile
	switch targetID {
	case "codex":
		files = renderCodexFiles(servers, skills, envVars)
	default:
		files = renderJSONFiles(targetID, servers, skills)
	}
	readme := renderReadme(target, servers, skills, warnings, envVars)
	installHint := target.ConfigPath + " · " + target.SkillsPath
	if len(skillIDs) > 0 {
		// The first renderer entry is the platform MCP configuration.
		files = files[1:]
		installHint = target.SkillsPath
		var instructions strings.Builder
		fmt.Fprintf(&instructions, "# OpenIter 智能体技能 · %s\n\n", target.Name)
		instructions.WriteString("在能力下沉页面选择目标电脑下发，或解压 ZIP 后将下列文件放到项目根目录，保留相对路径。项目级安装后，从该项目启动编码工具。\n\n")
		for _, file := range files {
			fmt.Fprintf(&instructions, "- `%s`\n", file.Path)
		}
		readme = instructions.String()
	}
	files = append(files, model.ExportFile{
		Path:     "OPENITER-README.md",
		Content:  readme,
		Language: "markdown",
		Note:     "安装说明",
	})
	return model.ExportBundle{
		Target:      targetID,
		TargetName:  target.Name,
		Files:       files,
		Warnings:    warnings,
		EnvVars:     envVars,
		InstallHint: installHint,
		GeneratedAt: time.Now().UTC(),
	}, nil
}

// ExportZip 把配置包打成 zip，返回建议文件名与字节内容。
func (a *Service) ExportZip(targetID string, skillIDs ...string) (string, []byte, error) {
	bundle, err := a.ExportBundle(targetID, skillIDs...)
	if err != nil {
		return "", nil, err
	}
	buf := &bytes.Buffer{}
	writer := zip.NewWriter(buf)
	prefix := "openiter-" + bundle.Target + "/"
	for _, file := range bundle.Files {
		header := &zip.FileHeader{Name: prefix + file.Path, Method: zip.Deflate}
		header.SetModTime(bundle.GeneratedAt)
		target, err := writer.CreateHeader(header)
		if err != nil {
			return "", nil, err
		}
		if _, err := io.WriteString(target, file.Content); err != nil {
			return "", nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return "", nil, err
	}
	return strings.TrimSuffix(prefix, "/") + ".zip", buf.Bytes(), nil
}
