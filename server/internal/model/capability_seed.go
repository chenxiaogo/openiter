package model

// 能力中心内置资产：Skills 技能库 + MCP 服务目录。
//
// 背景：老库里 Assistant.Skills 只有 4 条 IoT 变更技能（iot-*），和本平台没关系，
// 却被默认启用注入助手提示词；MCP 服务则是空的，插件市场里 12 个连接全是「待配置」。
// 这里按「大厂开箱即用」的口径补一批真正用得上的内置资产，并清掉无关种子。
//
// 三条硬约束（与 workboard_seed.go 一致）：
//  1. 版本号只跑一次：用户主动删掉内置技能/连接后，重启不会复活。
//  2. 不覆盖用户数据：同 ID 已有内容原样保留，只补缺失的。
//  3. 不误伤自建内容：IoT 技能按 ID 精确清理，用户自建的同名技能不动。

// capabilitySeedVersionCurrent 是能力中心种子的版本号。
// 只在需要给老库补一批新资产时递增；递增会让已删光内置资产的用户重新拿到它们。
const capabilitySeedVersionCurrent = 1

// obsoleteSkillIDs 是历史版本里注入的、与本平台无关的技能。
// 它们来自 IoT 变更 workflows，默认启用却只会污染助手提示词。
var obsoleteSkillIDs = map[string]bool{
	"iot-apply": true, "iot-propose": true, "iot-explore": true, "iot-archive": true,
}

// SeedCapabilities 给老库补齐内置 Skills 与 MCP 服务目录。
// 返回是否改动了数据，供调用方决定是否落盘。
func SeedCapabilities(d *Data) bool {
	if d.CapabilitySeedVersion >= capabilitySeedVersionCurrent {
		return false
	}
	changed := false

	// 1. 清掉无用的 IoT 技能种子（只按 ID 清理，用户自建同名技能保留）。
	kept := make([]AssistantSkill, 0, len(d.Assistant.Skills))
	for _, skill := range d.Assistant.Skills {
		if obsoleteSkillIDs[skill.ID] {
			changed = true
			continue
		}
		kept = append(kept, skill)
	}
	d.Assistant.Skills = kept

	// 2. 按 ID 补齐内置技能：用户已装的同 ID 技能内容优先，不被覆盖。
	existing := map[string]bool{}
	for _, skill := range d.Assistant.Skills {
		existing[skill.ID] = true
		if skill.Name != "" {
			existing[skill.Name] = true
		}
	}
	for _, skill := range builtinAssistantSkills() {
		if existing[skill.ID] {
			continue
		}
		d.Assistant.Skills = append(d.Assistant.Skills, skill)
		existing[skill.ID] = true
		changed = true
	}

	// 3. 按 ID 补齐 MCP 服务目录：用户已登记的同 ID 连接保持原样。
	if d.MCPServers == nil {
		d.MCPServers = map[string]MCPServer{}
	}
	for _, server := range builtinMCPServers() {
		if _, ok := d.MCPServers[server.ID]; ok {
			continue
		}
		d.MCPServers[server.ID] = server
		changed = true
	}

	// 即使这次没有改动（用户早就把内置资产都建好了），也要推进版本号：
	// 否则以后每次启动都会重新检查一遍，且用户删空后会被再次注入。
	d.CapabilitySeedVersion = capabilitySeedVersionCurrent
	return changed
}

// builtinAssistantSkills 是可直接装进 AI 助手的技能片段。
// 选取口径参考主流 AI 产品的内置技能：覆盖研发规范、数据分析、运维响应与协作沟通，
// 同时补上和本平台三条主线（功能交付 / 缺陷修复 / 自动化测试）对齐的技能。
// 内容是纯提示词，装完即生效，不依赖任何外部脚本或文件。
func builtinAssistantSkills() []AssistantSkill {
	return []AssistantSkill{
		// 研发规范
		{ID: "code-review", Name: "代码评审清单", Group: "研发规范", Description: "按正确性、可读性、测试与风险四个维度评审变更。", Content: "评审代码时，先确认变更目标与影响面，再依次检查：边界条件、错误处理、并发与幂等、权限与敏感信息、测试覆盖、回滚方案。输出必须给出文件与行号，区分阻塞项和建议项。", Enabled: true, Builtin: true},
		{ID: "commit-style", Name: "提交信息规范", Group: "研发规范", Description: "生成符合 Conventional Commits 的提交说明与变更摘要。", Content: "根据变更内容生成提交信息：type(scope): subject，正文说明动机、影响范围与验证方式；破坏性变更标注 BREAKING CHANGE。", Enabled: true, Builtin: true},
		{ID: "change-impact", Name: "变更影响分析", Group: "研发规范", Description: "从调用链、数据与配置三个角度评估改动影响。", Content: "分析变更影响时，列出直接调用方、间接依赖、数据迁移、配置变更、监控与回滚路径，并给出需要回归的模块清单。", Enabled: true, Builtin: true},
		{ID: "api-design", Name: "API 设计检查单", Group: "研发规范", Description: "设计或评审接口时核对契约、错误语义与兼容性。", Content: "设计或评审 API 时，先确认资源模型与调用方，再检查：命名与幂等语义、请求/响应字段的必填与类型、错误码与重试策略、鉴权与限流、版本兼容与迁移路径。输出契约定义、风险与验证方式。", Enabled: true, Builtin: true},
		{ID: "test-case-design", Name: "测试用例设计", Group: "研发规范", Description: "把验收点展开成可执行的正常/边界/异常用例。", Content: "为变更设计测试用例：先列验收点，再按正常路径、边界值、异常与并发四类补齐；每条用例写清前置条件、输入、预期输出。优先覆盖状态流转与数据一致性，标注哪些可做自动化。", Enabled: true, Builtin: true},
		{ID: "bug-diagnosis", Name: "缺陷定位四步法", Group: "研发规范", Description: "先确认现象再缩小范围，避免没定位就改代码。", Content: "生产报错、用户反馈异常、监控告警时：1. 确认现象（谁、什么操作、报什么错）；2. 按堆栈找到第一个我方代码帧；3. 只关注数据流，验证并写下一个根因；4. 只改根因相关代码，补复现用例。没确认根因前不改代码，不声称测试通过。", Enabled: true, Builtin: true},
		// 数据分析
		{ID: "sql-assistant", Name: "SQL 查询助手", Group: "数据分析", Description: "把业务问题翻译成可审查的 SQL，并解释口径。", Content: "写 SQL 前先确认指标口径、时间范围与过滤条件；优先使用只读查询，限制返回行数；输出 SQL、口径说明与结果解读。", Enabled: true, Builtin: true},
		{ID: "insight-summary", Name: "指标洞察摘要", Group: "数据分析", Description: "把指标波动整理成结论、原因与下一步动作。", Content: "汇总指标时，先给结论，再列关键变化与可能原因，最后给出 3 条可执行建议。区分相关性与因果性，标注数据缺口。", Enabled: true, Builtin: true},
		{ID: "weekly-report", Name: "周报生成", Group: "数据分析", Description: "把运行与交付数据整理成管理层可读的周报。", Content: "生成周报：本周完成、关键指标、风险与阻塞、下周计划。控制在一页内，数字必须来自实际运行记录。", Enabled: true, Builtin: true},
		// 运维响应
		{ID: "alert-triage", Name: "告警研判", Group: "运维响应", Description: "按影响面、紧急度与可恢复性给出处置顺序。", Content: "收到告警后，先确认影响用户与业务范围，再判断是单点还是系统性故障；给出立即止损、根因排查与升级路径。", Enabled: true, Builtin: true},
		{ID: "postmortem", Name: "故障复盘模板", Group: "运维响应", Description: "输出时间线、根因、影响、改进项与责任人。", Content: "复盘故障：按时间线记录发现、响应、恢复与验证；区分直接原因与系统性原因；改进项必须有负责人和截止时间。", Enabled: true, Builtin: true},
		{ID: "release-checklist", Name: "发布前自查", Group: "运维响应", Description: "发布前把回滚路径想清楚，比发布本身更重要。", Content: "发布前自查：1. 变更清单（本次包含哪些改动）；2. 回滚方案（回滚到哪个版本、命令、执行人）；3. 观测点（发布后 5 分钟看哪些指标）；4. 通知（告知谁，异常找谁）。生产发布需独立审批人，没有回滚方案不允许执行。", Enabled: true, Builtin: true},
		// 协作沟通
		{ID: "meeting-notes", Name: "会议纪要", Group: "协作沟通", Description: "把讨论整理成决策、待办与风险。", Content: "输出会议纪要：结论与决策、待办（负责人/时间）、未决问题与风险。不要逐字记录。", Enabled: true, Builtin: true},
		{ID: "release-notice", Name: "发布通知", Group: "协作沟通", Description: "生成面向业务方的发布说明与回滚提示。", Content: "发布通知包含：变更内容、影响范围、发布时间、验证结果、回滚方式与联系人。用业务语言描述，避免堆砌技术细节。", Enabled: true, Builtin: true},
	}
}

// builtinMCPServers 是插件市场里可直接启用的 MCP 服务目录。
// 端点与鉴权只登记环境变量名，密钥不落库；默认全部停用，用户配好环境变量再启用。
// 只读类服务默认打开免审批（查询类操作无需每次确认），可写服务保持人工审批。
func builtinMCPServers() []MCPServer {
	type spec struct {
		id, name, group, urlRef, headersRef string
		readOnly                            bool
	}
	specs := []spec{
		{"github", "GitHub", "研发工具", "OPENITER_MCP_GITHUB_URL", "OPENITER_MCP_GITHUB_HEADERS", false},
		{"gitlab", "GitLab", "研发工具", "OPENITER_MCP_GITLAB_URL", "OPENITER_MCP_GITLAB_HEADERS", false},
		{"jenkins", "Jenkins", "研发工具", "OPENITER_MCP_JENKINS_URL", "OPENITER_MCP_JENKINS_HEADERS", false},
		{"context7", "Context7 文档检索", "研发工具", "OPENITER_MCP_CONTEXT7_URL", "OPENITER_MCP_CONTEXT7_HEADERS", true},
		{"playwright", "Playwright 浏览器", "研发工具", "OPENITER_MCP_PLAYWRIGHT_URL", "OPENITER_MCP_PLAYWRIGHT_HEADERS", true},
		{"postgres", "PostgreSQL", "数据服务", "OPENITER_MCP_POSTGRES_URL", "OPENITER_MCP_POSTGRES_HEADERS", true},
		{"mysql", "MySQL", "数据服务", "OPENITER_MCP_MYSQL_URL", "OPENITER_MCP_MYSQL_HEADERS", true},
		{"analytics", "分析平台", "数据服务", "OPENITER_MCP_ANALYTICS_URL", "OPENITER_MCP_ANALYTICS_HEADERS", true},
		{"k8s", "Kubernetes", "运维监控", "OPENITER_MCP_K8S_URL", "OPENITER_MCP_K8S_HEADERS", true},
		{"prometheus", "Prometheus", "运维监控", "OPENITER_MCP_PROMETHEUS_URL", "OPENITER_MCP_PROMETHEUS_HEADERS", true},
		{"grafana", "Grafana", "运维监控", "OPENITER_MCP_GRAFANA_URL", "OPENITER_MCP_GRAFANA_HEADERS", true},
		{"feishu", "飞书", "协作办公", "OPENITER_MCP_FEISHU_URL", "OPENITER_MCP_FEISHU_HEADERS", false},
		{"dingtalk", "钉钉", "协作办公", "OPENITER_MCP_DINGTALK_URL", "OPENITER_MCP_DINGTALK_HEADERS", false},
		{"slack", "Slack", "协作办公", "OPENITER_MCP_SLACK_URL", "OPENITER_MCP_SLACK_HEADERS", false},
	}
	servers := make([]MCPServer, 0, len(specs))
	for _, item := range specs {
		servers = append(servers, MCPServer{
			ID: item.id, Name: item.name, Group: item.group,
			Transport: "streamable-http", URLRef: item.urlRef, HeadersRef: item.headersRef,
			Tools: []string{}, ReadOnly: item.readOnly,
			Enabled: false, SkipApproval: item.readOnly, Builtin: true,
		})
	}
	return servers
}
