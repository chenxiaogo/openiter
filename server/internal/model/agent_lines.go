package model

import "slices"

var architectureCapability = AgentCapability{ID: "architecture", Name: "技术方案设计", Description: "依据业务需求设计系统方案、接口和数据变更，并说明风险与验证方式。"}

// builtinAgentLines 是内置业务线的子能力目录，与前端 agentCapabilityCatalog 保持同一套口径。
//
// 为什么需要它：业务线配置（kind=agent-line）是「交付流水线阶段」的唯一来源，
// 早期版本只把业务线写在前端常量里，后端 data.Configs 里根本没有这条配置，
// 于是 BuildPipelineStages 只能兜底成单阶段「需求理解」，与前端展示的阶段数对不上。
var builtinAgentLines = []Config{
	{
		ID: "delivery", Name: "研发交付", Kind: "agent-line",
		Description: "需求、开发、测试与发布",
		Capabilities: []AgentCapability{
			{ID: "general", Name: "通用协作", Description: "跨角色的日常协作、问答与信息整理。"},
			{ID: "requirement", Name: "需求理解", Description: "梳理需求边界、验收标准与未知信息。"},
			architectureCapability,
			{ID: "coding", Name: "功能开发", Description: "按评审设计实现代码、单测与变更说明。"},
			{ID: "testing", Name: "自动化测试", Description: "生成并执行回归测试、自动化用例与验证结论。"},
			{ID: "defect", Name: "缺陷分析", Description: "定位缺陷根因、影响范围与修复建议。"},
			{ID: "release", Name: "发布与交付", Description: "执行发布、回滚与上线后健康检查。"},
		},
	},
	{
		ID: "ai-drama", Name: "AI 短剧创作", Kind: "agent-line",
		Description: "剧本、分镜与视频生成",
		Capabilities: []AgentCapability{
			{ID: "general", Name: "通用协作", Description: "创作业务线内的通用问答与协作。"},
			{ID: "script", Name: "剧本创作", Description: "生成或改写短剧剧本、人物小传与对白。"},
			{ID: "storyboard", Name: "分镜设计", Description: "拆解镜头、画面描述与转场节奏。"},
			{ID: "character", Name: "角色设定", Description: "维护角色形象、性格与视觉一致性。"},
			{ID: "video", Name: "视频生成", Description: "根据分镜生成或拼接视频片段。"},
		},
	},
	{
		ID: "commerce", Name: "电商运营", Kind: "agent-line",
		Description: "选品、内容与客服协作",
		Capabilities: []AgentCapability{
			{ID: "general", Name: "通用协作", Description: "运营业务线内的通用问答与协作。"},
			{ID: "selection", Name: "选品分析", Description: "分析商品、竞品与市场机会。"},
			{ID: "content", Name: "内容生成", Description: "生成商品标题、详情页与投放素材。"},
			{ID: "service", Name: "客服助手", Description: "处理售前售后咨询与话术建议。"},
			{ID: "campaign", Name: "活动策划", Description: "设计促销活动、节奏与复盘指标。"},
		},
	},
}

func addArchitectureCapability(d *Data) {
	line, exists := d.Configs["delivery"]
	if !exists || line.Kind != "agent-line" || line.OrgID != "" {
		return
	}
	if slices.ContainsFunc(line.Capabilities, func(cap AgentCapability) bool { return cap.ID == architectureCapability.ID }) {
		return
	}
	index := slices.IndexFunc(line.Capabilities, func(cap AgentCapability) bool { return cap.ID == "requirement" })
	if index >= 0 {
		line.Capabilities = slices.Insert(slices.Clone(line.Capabilities), index+1, architectureCapability)
		d.Configs[line.ID] = line
	}
}

// SeedAgentLines 幂等补齐内置业务线配置：
//   - 业务线配置不存在时按内置目录创建（含子能力）；
//   - 已存在但子能力为空时补上内置目录（不覆盖用户已配置的内容）；
//   - 顺手把没有归属业务线的 Agent 按角色归位，并补上 category（已有值不覆盖）。
//
// 返回是否发生了改动，便于调用方决定要不要落盘。
func SeedAgentLines(d *Data) bool {
	if d.Configs == nil {
		return false
	}
	changed := false
	for _, line := range builtinAgentLines {
		saved, exists := d.Configs[line.ID]
		if exists {
			// 已存在：只在「不是业务线」或「子能力为空」时补，避免覆盖用户配置。
			if saved.Kind != "agent-line" && saved.Kind != "agent-team" {
				continue
			}
			if len(saved.Capabilities) > 0 {
				continue
			}
			saved.Capabilities = line.Capabilities
			if saved.Name == "" {
				saved.Name = line.Name
			}
			if saved.Description == "" {
				saved.Description = line.Description
			}
			d.Configs[line.ID] = saved
			changed = true
			continue
		}
		d.Configs[line.ID] = line
		changed = true
	}
	// Agent 归位：只补空值，人工选择的能力与业务线一律不动。
	for id, config := range d.Configs {
		if config.Kind != "agent" {
			continue
		}
		if config.Group == "" {
			// 历史 Agent 没有业务线时统一归到研发交付，与 AgentGroup() 的默认值一致。
			config.Group = "delivery"
		}
		if config.Category == "" {
			if mapped, exists := agentRoleCategories[config.Role]; exists {
				config.Category = mapped
			}
		}
		d.Configs[id] = config
	}
	return changed
}

// RetireLegacyStorageLine moves saved references to the default line while preserving record IDs and scopes.
func RetireLegacyStorageLine(d *Data) {
	const retired = "ai-storage"
	const replacement = "delivery"
	if line := d.Configs[retired]; line.Kind == "agent-line" || line.Kind == "agent-team" {
		delete(d.Configs, retired)
	}
	move := func(group *string) {
		if *group == retired {
			*group = replacement
		}
	}
	moveNodes := func(nodes []Node) {
		for i := range nodes {
			move(&nodes[i].Group)
		}
	}
	for id, config := range d.Configs {
		move(&config.Group)
		moveNodes(config.Stages)
		d.Configs[id] = config
	}
	for _, flow := range d.Workflows {
		moveNodes(flow.Nodes)
		moveNodes(flow.SharedTail)
	}
	for _, template := range d.Templates {
		moveNodes(template.Nodes)
	}
	for id, issue := range d.WorkIssues {
		if issue.Group == retired {
			issue.Group = replacement
			d.WorkIssues[id] = issue
		}
	}
	for id, run := range d.Runs {
		for i := range run.Steps {
			move(&run.Steps[i].Group)
		}
		if run.Group == retired {
			run.Group = replacement
			d.Runs[id] = run
		}
	}
	for id, session := range d.Sessions {
		if session.Group == retired {
			session.Group = replacement
			d.Sessions[id] = session
		}
	}
}
