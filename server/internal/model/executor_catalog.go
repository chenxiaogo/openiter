package model

// CLIExecutor 是「本机编码 Agent 命令行」的目录条目，是执行器能力面的唯一数据源：
// 聊天输入框的执行器下拉、能力中心「执行器」配置卡片、小队成员校验都从这里派生，
// 避免以前「service 目录一份、model 映射一份、配置种子又一份」三处漂移。
//
// Install 是官方最新安装脚本：未安装时前端一键执行（服务端白名单），
// 也可以由运维用 OPENITER_EXECUTOR_INSTALL_<ID> 覆盖成内网镜像地址。
type CLIExecutor struct {
	ID          string
	Name        string
	Description string
	// Env 是覆盖可执行文件路径的环境变量（如 OPENITER_QWEN_BIN）。
	Env    string
	Binary string
	// Install 是官方安装命令；为空表示只能手工安装。
	Install string
	Hint    string
}

// cliExecutors 按「平台推荐顺序」排列。新增执行器只需在这里加一条，
// 目录、配置种子、可读名映射与前端卡片会自动跟上。
func cliExecutors() []CLIExecutor {
	return []CLIExecutor{
		{ID: "codex", Name: "Codex CLI", Description: "OpenAI 官方编码 Agent，在所选项目里读代码、改文件并自测", Env: "OPENITER_CODEX_BIN", Binary: "codex",
			Install: "npm install -g @openai/codex", Hint: "适合本机项目里的多文件改动与实现"},
		{ID: "opencode", Name: "OpenCode", Description: "开源编码 Agent，平台本地研发链路默认使用它", Env: "OPENITER_OPENCODE_BIN", Binary: "opencode",
			Install: "curl -fsSL https://opencode.ai/install | bash", Hint: "平台本地研发任务默认执行器"},
		{ID: "codebuddy", Name: "CodeBuddy", Description: "腾讯云代码助手 CLI，读写项目并给出改动说明", Env: "OPENITER_CODEBUDDY_BIN", Binary: "codebuddy",
			Install: "npm install -g @tencent-ai/codebuddy-code", Hint: "已安装 CodeBuddy CLI 时可直接选用"},
		{ID: "claude", Name: "Claude Code", Description: "Anthropic Claude Code CLI，在项目目录内自主编码", Env: "OPENITER_CLAUDE_BIN", Binary: "claude",
			Install: "npm install -g @anthropic-ai/claude-code", Hint: "需要先登录 Claude Code 或配置 ANTHROPIC_API_KEY"},
		{ID: "gemini", Name: "Gemini CLI", Description: "Google 开源编码 Agent，支持 MCP 与 Agent Skills", Env: "OPENITER_GEMINI_BIN", Binary: "gemini",
			Install: "npm install -g @google/gemini-cli", Hint: "需要配置 Google 登录或 Gemini API Key"},
		{ID: "copilot", Name: "GitHub Copilot CLI", Description: "GitHub 终端编码 Agent，支持 MCP 与 Agent Skills", Env: "OPENITER_COPILOT_BIN", Binary: "copilot",
			Install: "npm install -g @github/copilot", Hint: "需要先使用 GitHub 账号登录 Copilot CLI"},
		{ID: "qwen", Name: "Qwen Code", Description: "通义千问开源的编码 Agent，兼容 Gemini CLI 的交互习惯", Env: "OPENITER_QWEN_BIN", Binary: "qwen",
			Install: "npm install -g @qwen-code/qwen-code", Hint: "需要配置 DashScope API Key 或通义账号登录"},
		{ID: "cursor", Name: "Cursor CLI", Description: "Cursor 官方终端 Agent，可复用订阅额度在项目里改代码", Env: "OPENITER_CURSOR_BIN", Binary: "cursor-agent",
			Install: "curl https://cursor.com/install -fsS | bash", Hint: "需要先执行 cursor-agent login 授权"},
		{ID: "droid", Name: "Factory Droid", Description: "Factory 的终端编码 Agent，支持自动批准档位", Env: "OPENITER_DROID_BIN", Binary: "droid",
			Install: "curl -fsSL https://app.factory.ai/cli | sh", Hint: "需要先登录 Factory 账号"},
		{ID: "crush", Name: "Charm Crush", Description: "Charm 出品的终端编码 Agent，支持多模型切换", Env: "OPENITER_CRUSH_BIN", Binary: "crush",
			Install: "npm install -g @charmland/crush", Hint: "首次运行按提示配置模型提供方"},
		{ID: "goose", Name: "Block Goose", Description: "Block 开源的本地 Agent，可编排扩展与工具", Env: "OPENITER_GOOSE_BIN", Binary: "goose",
			Install: "curl -fsSL https://github.com/block/goose/releases/download/stable/download_cli.sh | CONFIGURE=false bash", Hint: "需要先配置模型提供方"},
		{ID: "aider", Name: "Aider", Description: "老牌开源结对编程 CLI，擅长精确生成 diff", Env: "OPENITER_AIDER_BIN", Binary: "aider",
			Install: "python3 -m pip install -U aider-chat", Hint: "需要配置 OPENAI_API_KEY 等模型密钥"},
	}
}

// CLIExecutors 返回执行器目录的副本，调用方可以安全修改。
func CLIExecutors() []CLIExecutor {
	return append([]CLIExecutor(nil), cliExecutors()...)
}

// LookupCLIExecutor 按 ID 查执行器目录。
func LookupCLIExecutor(id string) (CLIExecutor, bool) {
	for _, item := range cliExecutors() {
		if item.ID == id {
			return item, true
		}
	}
	return CLIExecutor{}, false
}

// ExecutorRoleCLI 标记「本机 CLI 执行器」：由服务所在机器上的编码 Agent 命令执行，
// 不需要 HTTP 端点与凭证，界面展示安装状态与一键安装。
const ExecutorRoleCLI = "cli"

// IsCLIExecutor 判断配置是否指向本机 CLI 执行器。
// 以 Role 为准：老状态文件里 opencode / codebuddy 是 role=container 且可能配了远程端点，
// 必须保持原有 HTTP 行为，不能因为 ID 命中目录就被改成本机执行。
// Role 为空且 ID 命中目录时也视为 CLI（新建配置未显式选类型的情况）。
func IsCLIExecutor(config Config) bool {
	if config.Kind != "executor" {
		return false
	}
	if config.Role == ExecutorRoleCLI {
		return true
	}
	if config.Role != "" {
		return false
	}
	_, ok := LookupCLIExecutor(config.ID)
	return ok
}

// executorCatalogSeedVersion 记录「执行器配置卡片」补种的版本号。
// 与其它种子一致：只跑一次，用户删掉的卡片不会被反复加回来。
const executorCatalogSeedVersion = 1

// SeedExecutorCatalog 给老库补齐 CLI 执行器的配置卡片，让「能力中心 → 执行器」
// 与聊天输入框的执行器下拉一一对应；已存在的同 ID 配置保持用户原样。
func SeedExecutorCatalog(d *Data) bool {
	if d.ExecutorCatalogSeedVersion >= executorCatalogSeedVersion {
		return false
	}
	if d.Configs == nil {
		d.Configs = map[string]Config{}
	}
	changed := false
	for _, item := range cliExecutors() {
		if _, exists := d.Configs[item.ID]; exists {
			continue
		}
		d.Configs[item.ID] = Config{
			ID: item.ID, Name: item.Name, Kind: "executor", Role: ExecutorRoleCLI,
			Description: item.Description + " · " + item.Hint,
		}
		changed = true
	}
	d.ExecutorCatalogSeedVersion = executorCatalogSeedVersion
	return changed
}
