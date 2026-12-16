package model

import "time"

// 工作台内置示例：用户第一次进来时，Playbook / Autopilot / 小队 / Orca Automation
// 四块都是空的，不知道该怎么用。这里预置一批「真实可跑、看一眼就懂」的示例，降低上手门槛。
//
// 三条硬约束：
//  1. **幂等**：只在对应集合为空时注入，用户删掉后不会复活。
//  2. **不覆盖**：用户已有任何一条数据时整块跳过，绝不混进用户自己的内容。
//  3. **可跑**：示例里的 cron 合法、执行器是内置的、prompt 直接能交给 Agent。

// workboardSeedVersionCurrent 是示例种子的版本号。以后想给老用户补新示例时递增即可，
// 但不要随意递增：每次递增都会给「已删光示例」的用户重新注入一遍。
//
// v2：补充 8 条大厂工程实践 Playbook（逆向工作法 / 5 Whys / 无责复盘 / 测试金字塔 /
// 灰度发布 / 代码评审 / 设计文档 / 事故响应）。升级时只按 ID 补这几条新增项，
// 不复活用户在 v1 主动删掉的旧示例（见 builtinWorkSkillsV2）。
// v3：补充 8 条大厂工程节奏 Autopilot（CI 健康 / 错误预算 / 评审 SLA / DORA / 值班交接 /
// 技术债雷达 / 小队负载 / 告警降噪）。同样按 ID 增量补，默认暂停（见 builtinWorkAutopilotsV3）。
// v4：补充 6 支大厂工程小队（需求/交付、测试质量、SRE 稳定性、安全、数据、平台工程），
// 按 ID 增量补，不覆盖用户已有小队、不复活用户删掉的旧示例（见 builtinWorkSquadsV4）。
// v5：补充 6 条大厂工程自动化（覆盖 schedule / event / webhook / once 四种触发），
// 按 ID 增量补，默认暂停、Space 留空全局可见（见 builtinWorkAutomations）。
const workboardSeedVersionCurrent = 5

// SeedWorkboardExamples 注入工作台示例（Playbook / 定时任务 / 小队 / 自动化）。
//
// 只在**首次**注入（WorkboardSeedVersion < 当前版本），之后无论用户删光还是保留都不再动。
// 这一点很关键：如果只看「集合是否为空」，用户删光示例后重启会被重新注入，
// 「删除」按钮就形同虚设。三个集合各自独立判断，避免其中一个被用户用过就全都不注入。
func SeedWorkboardExamples(d *Data) bool {
	if d.WorkboardSeedVersion >= workboardSeedVersionCurrent {
		return false
	}
	now := time.Now().UTC()
	changed := false
	prevVersion := d.WorkboardSeedVersion
	// 每个集合单独判空：用户可能只用了 Playbook，此时不该因为「已有数据」就连
	// 定时任务、小队和自动化的示例一起跳过。
	if len(d.WorkSkills) == 0 {
		if d.WorkSkills == nil {
			d.WorkSkills = map[string]WorkSkill{}
		}
		for _, item := range builtinWorkSkills(now) {
			d.WorkSkills[item.ID] = item
		}
		changed = true
	} else if prevVersion == 1 {
		// v1 老库升级：集合非空（用户已沉淀自己的经验），只按 ID 补 v2 新增的
		// 大厂实践 Playbook，不覆盖用户已有条目，也不复活用户删掉的旧示例。
		// 注意 version=0 且集合非满是「未种子化但用户已有数据」，不能混入示例。
		for _, item := range builtinWorkSkillsV2(now) {
			if _, exists := d.WorkSkills[item.ID]; !exists {
				d.WorkSkills[item.ID] = item
				changed = true
			}
		}
	}
	if len(d.WorkAutopilots) == 0 {
		if d.WorkAutopilots == nil {
			d.WorkAutopilots = map[string]WorkAutopilot{}
		}
		for _, item := range builtinWorkAutopilots(now) {
			d.WorkAutopilots[item.ID] = item
		}
		changed = true
	} else if prevVersion < 3 {
		// v1/v2 老库升级：集合非空时只按 ID 补 v3 新增的大厂节奏调度，
		// 不覆盖用户已有任务，也不复活用户删掉的旧示例。
		for _, item := range builtinWorkAutopilotsV3(now) {
			if _, exists := d.WorkAutopilots[item.ID]; !exists {
				d.WorkAutopilots[item.ID] = item
				changed = true
			}
		}
	}
	if len(d.WorkSquads) == 0 {
		if d.WorkSquads == nil {
			d.WorkSquads = map[string]WorkSquad{}
		}
		for _, item := range builtinWorkSquads(now) {
			d.WorkSquads[item.ID] = item
		}
		changed = true
	} else if prevVersion < 4 {
		// v1~v3 老库升级：集合非空时只按 ID 补 v4 新增的大厂工程小队，
		// 不覆盖用户已有小队，也不复活用户删掉的旧示例。
		for _, item := range builtinWorkSquadsV4(now) {
			if _, exists := d.WorkSquads[item.ID]; !exists {
				d.WorkSquads[item.ID] = item
				changed = true
			}
		}
	}
	if len(d.WorkAutomations) == 0 {
		if d.WorkAutomations == nil {
			d.WorkAutomations = map[string]WorkAutomation{}
		}
		for _, item := range builtinWorkAutomations(now) {
			d.WorkAutomations[item.ID] = item
		}
		changed = true
	} else if prevVersion < 5 {
		// v1~v4 老库升级：集合非空时只按 ID 补 v5 新增的大厂工程自动化，
		// 不覆盖用户已有自动化，也不复活用户删掉的旧示例。
		for _, item := range builtinWorkAutomations(now) {
			if _, exists := d.WorkAutomations[item.ID]; !exists {
				d.WorkAutomations[item.ID] = item
				changed = true
			}
		}
	}
	// 即使这次四个集合都非空（用户自己先建了），也要记版本号：
	// 否则每次启动都会重新检查一遍，而且以后用户删空时又会注入。
	d.WorkboardSeedVersion = workboardSeedVersionCurrent
	return changed
}

// builtinWorkSkills 示例经验库：前四条是通用场景（缺陷定位 / 需求交付 / 评审 / 发布），
// 后四条直接对应本仓库（OpenIter：Go 后端 + Vite 前端 + 工作台/执行器）的日常改动类型，
// 照着改一遍就能上手。内容写成「步骤 + 约束 + 验收」，因为 WorkSkillPrompt 会整段拼进执行器提示词。
func builtinWorkSkills(now time.Time) []WorkSkill {
	// Space 留空 = 对所有空间可见（内置示例的通用口径）。
	owner, space := "平台预置", ""
	make_ := func(id, name, description, content string, tags []string) WorkSkill {
		return WorkSkill{
			ID: id, Name: name, Description: description, Content: content,
			Tags: tags, Owner: owner, Space: space, Created: now, Updated: now,
		}
	}
	skills := []WorkSkill{
		make_("skill-example-bugfix", "缺陷定位四步法",
			"线上问题先缩小范围再改代码，避免盲改",
			`## 适用场景
生产环境报错、用户反馈功能异常、监控告警。

## 步骤
1. **确认现象**：从日志/告警/用户描述中提取「谁、在什么操作下、报什么错」，不要急着看代码。
2. **定位入口**：按错误堆栈或接口路径找到第一个我方代码帧，标记为嫌疑入口。
3. **验证假设**：读代码时只关注「数据如何流动」，写下你认为的根因，再用一个最小复现确认。
4. **最小修复**：只改与根因相关的代码，不要顺手重构；补一条能复现该问题的测试。

## 约束
- 不要在没确认根因前改动代码。
- 不要声称测试通过；测试由平台运行，失败输出会交还给你。
- 涉及数据迁移或权限变更时，先在回复里说明影响面。

## 验收
- 有能复现原问题的测试用例，且修复后通过。
- 回复中列出：根因、改动文件、测试结果、未解决风险。`,
			[]string{"codebuddy", "opencode", "bugfix"}),

		make_("skill-example-requirement", "需求交付检查清单",
			"接需求时先对齐边界，避免做完才发现理解偏了",
			`## 适用场景
新功能开发、需求变更、外部渠道建单。

## 步骤
1. **复述需求**：用一句话说清「谁在什么场景下要做什么」，请用户确认。
2. **列边界**：明确「做什么」和「不做什么」，把模糊点整理成问题清单。
3. **拆验收**：每条验收标准写成 Given/When/Then，必须可被自动化验证。
4. **实现**：先骨架后细节，每完成一块就自查是否满足对应验收项。

## 约束
- 需求里没提到的能力不要顺手加。
- 不确定的业务规则必须提问，不要自己假设。

## 验收
- 每条验收标准都有对应的测试或可验证步骤。
- 改动范围与需求描述一致，无夹带。`,
			[]string{"analyst", "requirement"}),

		make_("skill-example-review", "评审看这三件事",
			"评审别只看代码风格，重点看行为变更与回归风险",
			`## 适用场景
任务进入待评审、PR 评审、方案对比选型。

## 评审顺序
1. **行为是否变了**：这次改动对用户可见的行为有什么变化？有没有未说明的变化？
2. **边界是否覆盖**：空值、超长、并发、权限不足这些边界有没有处理？
3. **回归风险**：改动是否触碰了共享代码？有没有可能影响其他调用方？

## 结论口径
- 通过：满足验收标准，且上述三项都无问题。
- 驳回：必须给出**具体可执行**的修改意见（指出文件、位置、期望行为），不要说「再优化一下」。

## 约束
- 不评价代码风格（格式化交给工具）。
- 不确定时倾向于驳回并说明原因，而不是放过。`,
			[]string{"review", "quality"}),

		make_("skill-example-release", "发布前自查",
			"发布前把回滚路径想清楚，比发布本身更重要",
			`## 适用场景
准备发布到测试/预发/生产环境。

## 自查项
1. **变更清单**：本次发布包含哪些改动？有没有和预期不一致的？
2. **回滚方案**：出问题时回滚到哪个版本？回滚命令是什么？谁来执行？
3. **观测点**：发布后 5 分钟内看哪些指标？错误率、延迟、关键业务量。
4. **通知**：需要告知谁？出现异常时找谁？

## 约束
- 生产环境发布必须有独立审批人，发起人不能自审。
- 没有明确回滚方案的发布不允许执行。

## 验收
- 发布后有明确的观测数据支撑「是否成功」的结论。`,
			[]string{"release", "ops"}),

		make_("skill-example-workboard-api", "工作台接口加字段",
			"给 Issue/Playbook/定时任务加字段时，model→store→service→handler→前端五处一起改",
			`## 适用场景
给工作台资源（Issue、Playbook、Autopilot、小队、Worktree）新增或修改字段。

## 步骤
1. **结构体**：在 server/internal/model/workboard.go 对应类型上加字段，带 json tag 与 omitempty。
2. **可见性**：检查 service 里该资源的列表/读取方法（WorkSkills、WorkIssues）是否需要透出。
3. **写入**：保存方法（如 SaveWorkSkill）逐字段赋值；新建路径要带 Owner/Space/OrgID/Created。
4. **兼容**：历史数据该字段为零值，读取端先兜底再展示；切片字段注意「空切片不清空」语义（见 WorkIssue.BlockedBy）。
5. **前端**：web/work.js 的 bootstrap 赋值、表单、列表渲染同步改，web/style.css 补样式。
6. **测试**：在 server/internal/service/*_test.go 或 handler 测试里补一条读写往返断言。

## 约束
- 不要只改结构体就结束：json 里有、service 写入丢失字段是最常见的返工原因。
- 给内置示例加字段时同步更新 builtinWork*，否则示例与真实表单对不上。

## 验收
- make test 覆盖新增字段的写入与读取；make web-build 通过。
- 老状态文件（无该字段）启动后界面正常，不报错。`,
			[]string{"openiter", "workboard", "go"}),

		make_("skill-example-workboard-seed", "工作台示例种子维护",
			"加示例先过三条硬约束：幂等、不覆盖用户数据、可直接跑",
			`## 适用场景
修改 server/internal/model/workboard_seed.go 中的 Playbook / 定时任务 / 小队示例。

## 步骤
1. **看版本号**：只想给老库补示例就递增 workboardSeedVersionCurrent；否则保持不动。
2. **独立判空**：三个集合各自判断为空才注入，新增集合时照抄这个结构。
3. **定时任务**：cron 必须是 5 段，Enabled 保持 false，示例不默认烧执行器额度。
4. **Playbook**：Content 不能为空，写「适用场景 / 步骤 / 约束 / 验收」四段。
5. **小队**：Leader 与 Members 只能填执行器 ID（codex/claude/opencode/codebuddy/gemini/copilot），人不能执行。
6. **可见性**：示例的 Space 留空表示全局可见，不要写死空间名。

## 约束
- 递增版本号等于给「删光示例」的用户重新注入，必须确认这是预期行为再改。
- 不要在 Normalize 里注入（每次写入都跑），只在启动迁移里调用。

## 验收
- server/internal/store/workboard_seed_test.go 四条用例全部通过。
- server/internal/handler/work_seed_visible_test.go 通过（任意空间可见、默认暂停）。`,
			[]string{"openiter", "seed", "workboard"}),

		make_("skill-example-web-build", "前端改动与产物校验",
			"改 web/*.js|css 后必须语法检查 + 构建，后端托管的是 dist 产物",
			`## 适用场景
修改 web/work.js、web/app.js、web/style.css 等前端源文件。

## 步骤
1. **定位**：先用 Grep 找到渲染函数与事件分发（如 work.js 里按 data-action 分发），不要全局搜字符就改。
2. **改源文件**：只改 web/ 下的源码，**不要手改 web/dist/**，它是构建产物。
3. **语法检查**：cd web && node --check work.js（或对应文件）。
4. **构建**：cd web && npm run build，确认 dist 里包含新逻辑。
5. **样式**：新增 class 在 style.css 对应区块补样式，注意折叠块、列表项的现有间距约定。

## 约束
- 后端托管 dist，只改源码不构建，界面上看不到变化。
- 不要顺手重排无关代码，避免和别人的改动冲突。

## 验收
- node --check 与 npm run build 均通过。
- 界面上能实际看到改动效果（必要时本地 make dev 起服务确认）。`,
			[]string{"openiter", "web", "vite"}),

		make_("skill-example-executor-integration", "接入新执行器",
			"新增 Agent 执行器要同时改目录映射、小队可选成员与示例数据",
			`## 适用场景
接入新的 Agent 执行器（如新增一种 CLI 编码 Agent），或调整已有执行器的能力声明。

## 步骤
1. **目录**：在 server/internal/model/executor_catalog.go 的 cliExecutors() 里加一条（ID、名称、安装命令、提示）。
2. **命令**：server/internal/service/executors.go 的 chatExecutorCommand 增加该 ID 的非交互参数分支。
3. **小队**：确认新执行器能作为 squad Leader/Members 被路由（按负载与成功率）。
4. **文档与示例**：Playbook 示例、定时任务里的 prompt 里引用的执行器名保持一致。
5. **测试**：跑 make test，重点看 workboard / mcp 相关用例。

## 约束
- cliExecutors() 是唯一目录：聊天下拉、能力中心卡片、可读名都从这里派生，不要另加映射。
- 执行器认证信息走环境变量引用，不要写进状态文件。

## 验收
- 工作台里能看到新执行器可被指派；建任务指派后能正常领取执行。`,
			[]string{"openiter", "executor", "agent"}),
	}
	return append(skills, builtinWorkSkillsV2(now)...)
}

// builtinWorkSkillsV2 是 v2 新增的 8 条「大厂工程实践」Playbook，覆盖需求、
// 根因、复盘、测试、发布、评审、设计、事故八个环节。老库升级时按 ID 增量注入，
// 不覆盖用户已有内容，也不复活用户删掉的 v1 旧示例。
//
// 内容统一按「适用场景 / 步骤 / 约束 / 验收」组织，因为 WorkSkillPrompt 会整段
// 拼进执行器提示词；tags 用真实执行器 ID 或能力域，便于界面按标签定位。
func builtinWorkSkillsV2(now time.Time) []WorkSkill {
	owner, space := "平台预置", ""
	make_ := func(id, name, description, content string, tags []string) WorkSkill {
		return WorkSkill{
			ID: id, Name: name, Description: description, Content: content,
			Tags: tags, Owner: owner, Space: space, Created: now, Updated: now,
		}
	}
	return []WorkSkill{
		make_("skill-bigtech-working-backwards", "逆向工作法（Working Backwards）",
			"先写用户视角的发布新闻稿再动手，避免做出没人要的功能（Amazon）",
			`## 适用场景
新功能立项、需求模糊、团队对「要做什么」争论不休。

## 步骤
1. **写新闻稿**：假设功能已上线，写一段给用户看的新闻稿——标题、一句话价值、用户怎么用、能带来什么改变。
2. **写 FAQ**：列出用户、销售、客服最可能问的 10 个问题并给出答案，暴露没想清楚的地方。
3. **倒推最小集**：从新闻稿里出现的承诺倒推必须实现的能力，砍掉支撑不了承诺的功能。
4. **再写技术方案**：用户价值清晰后才进入设计，方案要能逐条对回新闻稿里的承诺。

## 约束
- 不从「技术上能不能做」出发，先从「用户要不要」出发。
- 新闻稿里写不出来的价值，就不要建任务。

## 验收
- 不懂技术的人读完新闻稿能说清这个功能解决什么问题。
- 验收标准能逐条追溯到新闻稿里的承诺。`,
			[]string{"analyst", "requirement", "product"}),

		make_("skill-bigtech-five-whys", "5 Whys 根因分析",
			"连续追问五层为什么，把「人为失误」挖成「机制缺失」（Toyota / 大厂通用）",
			`## 适用场景
问题原因不明显、看起来是「某人手滑」、同类问题反复出现。

## 步骤
1. **量化问题**：用数据描述发生了什么、何时、影响多大，不写「好像」「大概」。
2. **逐层追问**：针对每层原因问「为什么会发生」，每次基于事实和证据，直到触及流程或机制层。
3. **识别系统根因**：根因应是「缺少校验 / 没有门禁 / 监控盲区」这类可被系统性修复的点，而不是「某人疏忽」。
4. **设计防呆**：让同类问题在机制上无法再次发生（自动化校验、默认安全、门禁），而不是靠人更小心。

## 约束
- 停在「人为失误」不算找到根因，继续问「为什么流程允许这种失误」。
- 每一层「为什么」都要有日志、数据或代码作为依据，不靠猜测。

## 验收
- 根因是系统性的，且修复方案不依赖「下次注意」。
- 有防呆措施，并说明它如何阻断同类问题复发。`,
			[]string{"codebuddy", "opencode", "bugfix"}),

		make_("skill-bigtech-blameless-postmortem", "无责故障复盘",
			"对事不对人，把事故变成系统改进（Google SRE）",
			`## 适用场景
线上故障、严重缺陷处理完毕后，需要产出复盘报告。

## 步骤
1. **还原时间线**：从第一个异常信号到完全恢复，按时间顺序列出关键事件与决策。
2. **列促成因素**：把所有促成因素列出来（监控缺失、文档过时、权限过宽等），不写「某某的责任」。
3. **区分触发与根因**：触发条件是导火索，根因是「为什么防线没拦住」，重点在后者。
4. **生成改进行动项**：每个改进项写清做什么、谁负责、截止日期，优先级按「防止复发」排序。

## 约束
- 复盘文档不出现个人指责，聚焦系统与流程。
- 时间线基于事实（日志、监控、工单），不靠回忆。
- 行动项必须有人跟进，否则复盘等于没做。

## 验收
- 复盘包含时间线、促成因素、根因、行动项四部分。
- 每个行动项有明确责任人和完成标准。`,
			[]string{"ops", "release", "review"}),

		make_("skill-bigtech-testing-pyramid", "测试金字塔策略",
			"底层多单元测试、顶层少端到端，既快又稳（Google / 行业通行）",
			`## 适用场景
为新功能设计测试方案、测试覆盖不足、端到端测试又慢又脆。

## 步骤
1. **底层 · 单元测试**：覆盖核心业务逻辑与边界条件，数量最多、跑得最快、最稳定。
2. **中层 · 集成测试**：覆盖模块协作（数据库、HTTP、消息队列），验证契约是否正确。
3. **顶层 · 端到端测试**：只覆盖关键用户路径，数量最少，接受它慢且偶发不稳定。
4. **校准比例**：单元 > 集成 > E2E；如果 E2E 占比过高（「冰淇淋锥」），把边界校验下沉到单元测试。

## 约束
- 不用端到端测试去覆盖所有边界条件，慢且不稳定会拖垮流水线。
- 每个端到端测试必须能稳定重跑，flaky 的要么修要么删。

## 验收
- 核心逻辑有单元测试，关键路径有端到端测试。
- 测试分层清晰，CI 能在合理时间内给出反馈。`,
			[]string{"opencode", "codebuddy", "test"}),

		make_("skill-bigtech-canary-release", "灰度发布与回滚",
			"小流量验证、可观测、可秒级回滚，再逐步放量（Google / Amazon）",
			`## 适用场景
发布有风险的功能、数据库变更、影响面大的配置调整。

## 步骤
1. **定义观测指标**：选定能代表健康度的指标（错误率、延迟、核心业务转化率）和回滚阈值。
2. **小流量验证**：先放 1% → 5% → 25% → 100%，每档观察足够时间，确认指标正常再放量。
3. **准备回滚**：发布前写好一键回滚步骤并验证可行；明确谁有权触发回滚。
4. **放量决策**：每档都对照阈值判断，指标异常立即回滚，不抱侥幸心理继续放量。

## 约束
- 没有回滚方案不允许发布。
- 观测窗口要覆盖足够的样本量，不能只看几分钟的曲线。

## 验收
- 发布记录包含各档流量、观测指标与放量/回滚决策。
- 回滚步骤经过验证，能在预期时间内恢复。`,
			[]string{"release", "ops", "codebuddy"}),

		make_("skill-bigtech-code-review", "代码评审清单",
			"评审看设计、功能、测试、可读性四件事，给出可执行意见（Google / Meta）",
			`## 适用场景
任务进入待评审、PR 评审、方案对比。

## 评审顺序
1. **设计**：改动是否符合系统架构？有没有更简单的做法？是否引入了不必要的复杂度？
2. **功能**：是否完整实现需求？边界条件（空值、并发、权限）是否处理？
3. **测试**：测试是否覆盖主要路径与关键边界？断言是否验证行为而非实现细节？
4. **可读性**：命名是否表达意图？复杂逻辑是否有必要注释？

## 结论口径
- 通过：满足验收标准且四项无阻断问题。
- 需修改：给出具体意见——指出文件、位置、期望行为，不说「再优化一下」。

## 约束
- 单次评审聚焦 400 行以内改动，过大要求拆分。
- 24 小时内首次响应，不让人卡在评审环节。

## 验收
- 每条意见具体可执行，作者无需追问就知道怎么改。
- 评审结论与验收标准逐条对应。`,
			[]string{"review", "opencode", "quality"}),

		make_("skill-bigtech-design-doc", "设计文档（Design Doc）",
			"写代码前先写清背景、目标、方案与取舍（Amazon 六页纸 / RFC）",
			`## 适用场景
跨团队方案、影响面大的改动、需要多人对齐的技术决策。

## 步骤
1. **背景与问题**：为什么要做？不做会怎样？用数据和事实说明。
2. **目标与非目标**：明确要达成什么、明确不做什么，防止范围蔓延。
3. **方案设计**：描述核心思路、关键决策、替代方案及取舍理由。
4. **风险与回滚**：列出可能出问题的地方及应对策略。
5. **征求意见**：发给相关方评审，收集反馈后修订再动手。

## 约束
- 先把设计写清楚再写代码，边写边想等于没有设计。
- 文档控制篇幅，重点写清决策与取舍，不堆砌细节。

## 验收
- 相关方评审通过，关键决策有书面理由。
- 实现能逐条对应文档里的设计。`,
			[]string{"analyst", "review", "product"}),

		make_("skill-bigtech-incident-response", "事故响应流程",
			"先止血再查因，全程可追踪（Google SRE / 大厂 On-call）",
			`## 适用场景
线上告警触发、服务不可用、数据异常等需要紧急处理的事故。

## 步骤
1. **确认影响**：判断用户是否受影响、影响范围多大，确定事故等级。
2. **止血优先**：先恢复服务（回滚 / 降级 / 切流），不在故障中做根因分析。
3. **建立沟通**：拉群同步进展，指定指挥人，每 15 分钟更新一次状态。
4. **记录时间线**：边处理边记录关键操作与决策，供后续复盘使用。
5. **事后复盘**：服务恢复后 48 小时内按「无责故障复盘」完成复盘。

## 约束
- 止血阶段不做根因分析、不做长期修复，先恢复再优化。
- 不在生产环境做未经验证的实验性修复。

## 验收
- 服务恢复时间有记录，用户影响有说明。
- 复盘文档已完成，改进行动项有人跟进。`,
			[]string{"ops", "release", "codebuddy"}),
	}
}

// builtinWorkAutopilots 示例定时任务：默认全部暂停，用户改好再启用。
func builtinWorkAutopilots(now time.Time) []WorkAutopilot {
	// Space 留空 = 对所有空间可见（内置示例的通用口径）。
	owner, space := "平台预置", ""
	make_ := func(id, name, schedule, prompt string) WorkAutopilot {
		return WorkAutopilot{
			ID: id, Name: name, Schedule: schedule, Prompt: prompt,
			Enabled: false, Owner: owner, Space: space, Created: now, Updated: now,
		}
	}
	autopilots := []WorkAutopilot{
		make_("auto-example-standup", "每日站会汇总",
			"0 9 * * 1-5",
			`汇总昨天到现在的看板进展，输出一段可直接发到群里的站会简报：
1. 昨天完成的任务（标题 + 一句话结论）
2. 今天在做的任务（标题 + 当前卡在哪个环节）
3. 被阻塞的任务（阻塞原因 + 需要谁协助）
4. 待评审任务数量
控制在 300 字以内，不要罗列无关细节。`),

		make_("auto-example-triage", "每周缺陷分诊",
			"0 10 * * 1",
			`扫描过去 7 天通过渠道接入创建的缺陷任务，按以下规则分诊：
1. 缺少复现步骤的，在任务下评论请补充信息
2. 同一模块超过 3 个未关闭缺陷的，标记为「模块风险」并汇总
3. 优先级为空或为 P2 但涉及支付/登录/权限的，建议提升为 P0/P1
输出一份分诊清单：任务 ID、问题、建议动作。`),

		make_("auto-example-flaky", "每周失败任务复盘",
			"0 11 * * 5",
			`统计过去 7 天执行失败或重试过的任务：
1. 按失败原因归类（环境问题 / 代码问题 / 测试不稳定 / 超时）
2. 找出重复失败 2 次以上的任务，判断是任务本身有问题还是执行器不稳定
3. 给出 3 条最值得优先处理的改进建议
输出结论要能直接转成看板任务。`),

		make_("auto-example-deps", "每夜依赖体检",
			"0 2 * * *",
			`检查项目依赖的健康状况：
1. 是否有已知高危漏洞（重点看直接依赖）
2. 是否有已废弃（deprecated）的包
3. 是否有大版本落后超过 2 个版本的直接依赖
输出清单：包名、当前版本、建议版本、风险等级。不要自动升级，只出报告。`),

		make_("auto-example-regression", "每日回归守卫",
			"0 8 * * 1-5",
			`对 OpenIter 仓库做一次每日健康检查：
1. 在 server/ 下执行单测，列出失败用例与失败原因（归到「环境 / 代码 / 测试不稳定」）
2. 在 web/ 下执行 node --check 与构建，报告是否有语法或构建错误
3. 检查 web/dist 与 web/ 源码是否一致（源码改了但没重新构建的要标出来）
输出：失败项清单 + 每条的一句话定位，不要自动改代码。`),

		make_("auto-example-playbook-usage", "每周 Playbook 复用复盘",
			"0 18 * * 5",
			`统计本周 Playbook 的使用情况：
1. 按 uses 从高到低列出被复用的 Playbook
2. 找出长期未复用（uses 为 0 且创建超过 30 天）的条目，建议合并或删除
3. 结合本周已完成的任务，判断哪些任务值得沉淀为新的 Playbook，给出建议的标题与要点
输出一份清单，可直接转成看板任务。`),
	}
	return append(autopilots, builtinWorkAutopilotsV3(now)...)
}

// builtinWorkAutopilotsV3 是 v3 新增的 8 条「大厂工程节奏」调度：把成熟团队日常
// 固定要做的巡检 / 复盘 / 简报固化成 cron，用户照着改好再启用。
// 全部 Enabled=false —— 示例不该默认烧执行器额度；cron 均为合法 5 段。
func builtinWorkAutopilotsV3(now time.Time) []WorkAutopilot {
	owner, space := "平台预置", ""
	make_ := func(id, name, schedule, prompt string) WorkAutopilot {
		return WorkAutopilot{
			ID: id, Name: name, Schedule: schedule, Prompt: prompt,
			Enabled: false, Owner: owner, Space: space, Created: now, Updated: now,
		}
	}
	return []WorkAutopilot{
		make_("auto-bigtech-ci-health", "每日 CI 健康巡检",
			"0 9 * * 1-5",
			`每个工作日早上检查持续集成健康度，输出一份可直接发群里的简报：
1. 过去 24 小时失败/超时的流水线数量与最频繁的错误原因
2. 构建时长明显变长的任务（超过基线 50% 的）
3. 连续失败 2 次以上的任务，判断是代码问题还是环境不稳定
4. 给出 3 条最值得优先处理的改进建议
只出报告不改代码，结论要能直接转成看板任务。`),

		make_("auto-bigtech-error-budget", "每周错误预算复盘（SRE）",
			"0 10 * * 1",
			`按 SRE 错误预算思路复盘上周稳定性：
1. 统计上周执行失败任务占比，对照既定错误预算阈值
2. 预算是否超额：超额则暂停非关键需求派发，优先稳定性
3. 列出消耗预算最多的 3 个任务与根因分类
4. 给出本周稳定性改进项与负责人建议
输出一份复盘简报，标注是否触发「冻结发布」条件。`),

		make_("auto-bigtech-review-sla", "评审 SLA 周报",
			"0 11 * * 1",
			`统计上周代码评审（review 状态任务）的响应情况：
1. 待评审任务平均等待时长，超过 24 小时的列出清单
2. 被驳回任务的比例与最常见驳回原因
3. 哪些执行器/成员产出一次通过率最高，哪些需要加强自测
4. 给出缩短评审周期的建议（拆分改动、明确验收标准等）
输出一份周报，清单要能直接转成看板任务。`),

		make_("auto-bigtech-dora", "每周研发效能指标（DORA）",
			"0 14 * * 5",
			`按 DORA 四项核心指标汇总本周研发效能：
1. 交付吞吐：本周完成任务数、各状态流转数量
2. 交付速度：从派发到完成的平均耗时
3. 稳定性：失败率、重试率、被驳回率
4. 效率：各执行器的完成量与平均耗时
每项标注环比趋势（上升/下降/持平），输出一份可直接发管理会的简报。`),

		make_("auto-bigtech-oncall-handoff", "值班交接简报",
			"0 9,18 * * 1-5",
			`生成一份值班交接简报，让接手人 5 分钟内掌握现状：
1. 当前 running / review / 被阻塞的任务及各自卡点
2. 过去 12 小时新出现的高优先级缺陷与告警
3. 进行中的发布/变更及回滚方案
4. 需要接手人重点跟进的 3 件事
按「当前状态 / 风险 / 待办」三段组织，控制在 400 字以内。`),

		make_("auto-bigtech-tech-debt", "技术债雷达",
			"0 15 * * 5",
			`扫描看板与近期任务，梳理技术债清单：
1. 反复失败或多次重试的任务，标记可能的脆弱模块
2. 被驳回时反复提到「缺测试」「耦合重」的任务，汇总共性
3. 长期停留在 backlog 的改进类任务（超过 30 天未处理）
4. 按「影响面 × 修复成本」给技术债排序，给出 3 条最值得还的债
输出清单要能直接转成看板任务，只报告不自动修改。`),

		make_("auto-bigtech-squad-load", "小队负载均衡周报",
			"0 16 * * 5",
			`统计各小队本周的负载与产出：
1. 每个小队的任务数、完成数、失败数、平均耗时
2. 识别过载小队（任务数明显高于均值）与闲置小队
3. leader 路由是否均衡：是否存在某执行器长期空闲或长期满载
4. 给出跨小队调配与成员调整建议
输出一份周报，建议要能直接转成看板任务。`),

		make_("auto-bigtech-alert-noise", "告警降噪分析（On-call）",
			"0 17 * * 5",
			`分析收件箱与告警通知，推动降噪：
1. 统计本周各类提醒（review / blocked / failed / mention）数量
2. 找出重复出现、可从规则上消除的提醒（如同一任务反复失败提醒）
3. 区分「需要人决策」与「可自动处理」的通知，后者建议改成自动化
4. 给出 3 条降噪建议，目标是减少无效打扰
输出一份分析报告，只建议不自动改规则。`),
	}
}

// builtinWorkSquads 示例小队：演示「人 + Agent 混编，leader 按负载与成功率路由」。
func builtinWorkSquads(now time.Time) []WorkSquad {
	// Space 留空 = 对所有空间可见（内置示例的通用口径）。
	owner, space := "平台预置", ""
	squads := []WorkSquad{
		{
			ID: "squad-example-delivery", Name: "交付小队",
			Purpose: "承接常规功能开发与缺陷修复，leader 按负载自动选执行器",
			Leader:  "codebuddy",
			Members: []string{"codebuddy", "opencode"},
			Owner:   owner, Space: space, Created: now, Updated: now,
		},
		{
			ID: "squad-example-quality", Name: "质量小队",
			Purpose: "专注回归验证与测试补全，任务派给最擅长测试的执行器",
			Leader:  "opencode",
			Members: []string{"opencode", "codebuddy"},
			Owner:   owner, Space: space, Created: now, Updated: now,
		},
		{
			ID: "squad-example-workboard", Name: "工作台迭代小队",
			Purpose: "承接 OpenIter 工作台前后端联调，后端主写、前端执行器交叉验证",
			Leader:  "codebuddy",
			Members: []string{"codebuddy", "opencode", "claude"},
			Owner:   owner, Space: space, Created: now, Updated: now,
		},
	}
	return append(squads, builtinWorkSquadsV4(now)...)
}

// builtinWorkSquadsV4 是 v4 新增的 6 支「大厂工程小队」，对齐 Google / Amazon / Meta 等
// 成熟团队的分工方式：需求与交付、测试与质量、SRE 稳定性、安全、数据、平台工程。
// 每支小队的 Purpose 写清「负责什么 + leader 怎么路由」，用户照着改成员即可上手。
//
// 约束：Leader 必须是 Members 之一（SaveWorkSquad 的校验），且两者都只能用执行器 ID——
// 小队是给任务路由派发用的，人不能执行任务。执行器 ID 见 executor_catalog.go。
func builtinWorkSquadsV4(now time.Time) []WorkSquad {
	owner, space := "平台预置", ""
	return []WorkSquad{
		{
			ID: "squad-bigtech-discovery", Name: "需求与交付小队",
			Purpose: "逆向工作法： analyst 澄清需求与验收，codebuddy / opencode 按验收实现，leader 按负载派发（Amazon Working Backwards）",
			Leader:  "codebuddy",
			Members: []string{"codebuddy", "opencode", "gemini"},
			Owner:   owner, Space: space, Created: now, Updated: now,
		},
		{
			ID: "squad-bigtech-quality", Name: "测试与质量小队",
			Purpose: "测试金字塔：先补单元与集成测试，再做关键路径端到端，leader 优先派给擅长测试的执行器（Google Testing）",
			Leader:  "opencode",
			Members: []string{"opencode", "codex", "claude"},
			Owner:   owner, Space: space, Created: now, Updated: now,
		},
		{
			ID: "squad-bigtech-sre", Name: "SRE 稳定性小队",
			Purpose: "错误预算与事故响应：止血优先、事后无责复盘，leader 派发巡检与故障任务（Google SRE）",
			Leader:  "codebuddy",
			Members: []string{"codebuddy", "goose", "opencode"},
			Owner:   owner, Space: space, Created: now, Updated: now,
		},
		{
			ID: "squad-bigtech-security", Name: "安全与合规小队",
			Purpose: "左移安全：依赖漏洞、密钥硬编码、权限边界审查，发现问题建任务并给出修复建议（大厂 AppSec）",
			Leader:  "claude",
			Members: []string{"claude", "codebuddy", "gemini"},
			Owner:   owner, Space: space, Created: now, Updated: now,
		},
		{
			ID: "squad-bigtech-data", Name: "数据与效能小队",
			Purpose: "用数据说话：DORA 指标、失败率与成本归因，输出周报并沉淀优化任务（Meta 数据驱动）",
			Leader:  "gemini",
			Members: []string{"gemini", "copilot", "opencode"},
			Owner:   owner, Space: space, Created: now, Updated: now,
		},
		{
			ID: "squad-bigtech-platform", Name: "平台工程小队",
			Purpose: "开发者体验：工具链、脚手架与 CI/CD 改进，把重复劳动固化成自动化（Platform Engineering）",
			Leader:  "opencode",
			Members: []string{"opencode", "codex", "aider"},
			Owner:   owner, Space: space, Created: now, Updated: now,
		},
	}
}

// builtinWorkAutomations 示例自动化：覆盖 Orca Automations 的四种触发方式，
// 每条都对应一种大厂工程节奏，用户改好触发条件/密钥再启用即可。
//
// 硬约束与定时任务一致：
//   - Enabled=false：示例不默认烧执行器额度；
//   - Space 留空 = 全局可见（service 层已按「空 = 不限定」放行）；
//   - schedule 的 cron 必须是合法 5 段，event 必须是 source:event，webhook 带示例密钥，
//     once 的 OnceBy 留空表示由用户填写（SaveWorkAutomation 会按 7 天兜底）。
func builtinWorkAutomations(now time.Time) []WorkAutomation {
	owner, space := "平台预置", ""
	makeBase := func(id, name, prompt, trigger string) WorkAutomation {
		return WorkAutomation{
			ID: id, Name: name, Prompt: prompt, Trigger: trigger,
			Enabled: false, Owner: owner, Space: space, Created: now, Updated: now,
		}
	}
	items := []WorkAutomation{
		func() WorkAutomation {
			item := makeBase("automation-bigtech-ci-health", "每日 CI 健康巡检（schedule）",
				`按大厂 CI 健康巡检的口径，检查过去 24 小时的流水线状况，输出一份可直接发群的简报：
1. 失败/超时的流水线数量与最频繁的错误原因
2. 构建时长明显变长的任务（超过基线 50% 的）
3. 连续失败 2 次以上的任务，区分代码问题还是环境不稳定
4. 给出 3 条最值得优先处理的改进建议
只出报告不改代码，结论要能直接转成看板任务。`, "schedule")
			item.RRule, item.Precheck, item.Executor = "0 9 * * 1-5", "git status --porcelain", "codebuddy"
			return item
		}(),
		func() WorkAutomation {
			item := makeBase("automation-bigtech-weekly-dora", "每周 DORA 效能简报（schedule）",
				`按 DORA 四项核心指标汇总本周研发效能，输出一份可直接发管理会的简报：
1. 交付吞吐：完成任务数、各状态流转数量
2. 交付速度：从派发到完成的平均耗时
3. 稳定性：失败率、重试率、被驳回率
4. 效率：各执行器的完成量与平均耗时
每项标注环比趋势（上升/下降/持平）。`, "schedule")
			item.RRule, item.Precheck, item.Executor = "0 14 * * 5", "git status --porcelain", "gemini"
			return item
		}(),
		func() WorkAutomation {
			item := makeBase("automation-bigtech-pr-opened", "PR 打开自动初筛（event）",
				`事件触发后对新开的 PR 做一次初筛评审（对齐 Google/Meta 代码评审清单）：
1. 设计：改动是否符合架构、有没有不必要的复杂度
2. 功能：需求是否完整实现，边界条件（空值、并发、权限）是否处理
3. 测试：是否覆盖主要路径与关键边界
4. 给出结论与具体可执行的修改意见，不说「再优化一下」
把结论写成任务评论，不要自动合并。`, "event")
			item.Events, item.Precheck, item.Executor = []string{"github:pr_opened", "gitlab:merge_request_opened"}, "git status --porcelain", "opencode"
			return item
		}(),
		func() WorkAutomation {
			item := makeBase("automation-bigtech-run-failed", "运行失败自动分诊（event）",
				`执行失败事件触发后做一次快速分诊（对齐 SRE 错误预算）：
1. 按失败原因归类（环境 / 代码 / 测试不稳定 / 超时）
2. 判断是偶发还是重复失败 2 次以上，标记可能的脆弱模块
3. 为需要人处理的失败建任务并给出优先级建议
只分诊不自动改代码，输出一份清单。`, "event")
			item.Events, item.Executor = []string{"openiter:run_failed"}, "codebuddy"
			return item
		}(),
		func() WorkAutomation {
			item := makeBase("automation-bigtech-release-hook", "发布完成自动归档（webhook）",
				`外部发布系统通过 webhook 触发后，整理一份发布归档简报（对齐灰度发布与回滚）：
1. 本次发布包含哪些改动、影响哪些用户
2. 观测指标（错误率 / 延迟 / 关键业务量）与放量决策
3. 回滚方案是否就绪、谁有权触发
4. 生成一份 Markdown 产物归档，便于事后追溯`, "webhook")
			item.WebhookKey, item.Executor = "sample-release-hook-change-me", "codebuddy"
			return item
		}(),
		func() WorkAutomation {
			item := makeBase("automation-bigtech-once-review", "一次性评审提醒（once）",
				`一次性等待到点后，生成一份待评审提醒：
1. 列出当前停留在 review 状态的任务与已等待时长
2. 超过 24 小时未响应的，按等待时长倒序列出
3. 给出「哪些需要先拆分、哪些可以并行评审」的建议
输出后把提醒写进对应任务评论，不要把任务自动标记为通过。`, "once")
			item.Executor = "codebuddy"
			return item
		}(),
	}
	return items
}
