package store

import "openiter/internal/model"

// Data 与 Seed 来自 model 层，Store 只负责持久化。
type Data = model.Data

var (
	Seed = model.Seed
	// SeedAgentLines 在启动时补齐内置业务线子能力目录（流水线阶段的来源）。
	SeedAgentLines = model.SeedAgentLines
	// 工作台示例种子：按版本号只注入一次，用户删掉不复活。
	SeedWorkboardExamples = model.SeedWorkboardExamples
	// 能力中心种子：内置 Skills + MCP 服务目录，按版本号只注入一次。
	SeedCapabilities = model.SeedCapabilities
	// 执行器卡片种子：CLI 执行器目录与聊天下拉同源，按版本号只注入一次。
	SeedExecutorCatalog = model.SeedExecutorCatalog
)
