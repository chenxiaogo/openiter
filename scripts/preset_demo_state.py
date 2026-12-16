#!/usr/bin/env python3
"""一次性把演示预设灌进 OpenIter 状态文件，用于把工作台流程跑通。

用法（进程需先停掉，避免内存里的 state 覆盖落盘）：
    python3 scripts/preset_demo_state.py [--state server/data/state.json] [--keep-user]

预设的都是可识别、可重跑的条目：
  - Playbook(skill-example-*) / 定时任务(auto-example-*) / 小队(squad-example-*)
  - 看板任务(issue-sample-*) + 对应收件箱通知(inbox-sample-*)
重复执行会按 ID 覆盖，不会重复堆积；--keep-user 保留用户自建的同名空间数据。
"""

import argparse
import json
import os
import sys
from datetime import datetime, timedelta, timezone

SPACE = "研发体验空间"
OWNER = "admin"
NOW = datetime.now(timezone.utc)


def iso(dt):
    return dt.isoformat().replace("+00:00", "Z")


def ts(days=0, hours=0):
    return iso(NOW - timedelta(days=days, hours=hours))


SKILLS = [
    ("skill-example-bugfix", "缺陷定位四步法", "先缩小范围再改代码，避免盲改",
     "## 适用场景\n生产报错、用户反馈异常、监控告警。\n\n## 步骤\n1. 确认现象：谁、什么操作、报什么错。\n2. 定位入口：按堆栈找到第一个我方代码帧。\n3. 验证假设：只关注数据流，写下一个根因。\n4. 最小修复：只改根因相关代码，补复现测试。\n\n## 约束\n- 没确认根因前不改代码。\n- 不声称测试通过，测试由平台运行。\n\n## 验收\n- 有复现用例且修复后通过；回复列根因、改动、风险。",
     ["bugfix", "codebuddy"], 62),
    ("skill-example-requirement", "需求交付检查清单", "接需求先对齐边界，避免做完才发现理解偏了",
     "## 适用场景\n新功能、需求变更、外部渠道建单。\n\n## 步骤\n1. 复述需求：一句话说清谁在什么场景做什么。\n2. 列边界：明确做与不做，模糊点整理成问题。\n3. 拆验收：每条写成 Given/When/Then。\n4. 实现：先骨架后细节，逐项自查。\n\n## 约束\n- 需求没提的能力不顺手加。\n- 不确定的业务规则必须提问。\n\n## 验收\n- 每条验收都有测试或可验证步骤；改动无夹带。",
     ["requirement", "analyst"], 41),
    ("skill-example-review", "评审看这三件事", "评审重点看行为变更与回归风险，而不是代码风格",
     "## 适用场景\n任务进入待评审、PR 评审、方案对比。\n\n## 评审顺序\n1. 行为是否变了：对用户可见的行为有何变化。\n2. 边界是否覆盖：空值、超长、并发、权限不足。\n3. 回归风险：是否触碰共享代码，影响其他调用方。\n\n## 结论口径\n- 通过：满足验收且三项无问题。\n- 驳回：给出具体可执行的修改意见（文件/位置/期望）。\n\n## 约束\n- 不评风格；不确定时倾向驳回并说明原因。",
     ["review", "quality"], 55),
    ("skill-example-release", "发布前自查", "发布前把回滚路径想清楚，比发布本身更重要",
     "## 适用场景\n准备发布到测试/预发/生产。\n\n## 自查项\n1. 变更清单：本次包含哪些改动。\n2. 回滚方案：回滚到哪个版本、命令、执行人。\n3. 观测点：发布后 5 分钟看哪些指标。\n4. 通知：告知谁，异常找谁。\n\n## 约束\n- 生产发布需独立审批人，发起人不能自审。\n- 没有回滚方案不允许执行。\n\n## 验收\n- 发布后有观测数据支撑结论。",
     ["release", "ops"], 23),
    ("skill-example-workboard-api", "工作台接口加字段", "model→store→service→handler→前端五处一起改",
     "## 适用场景\n给 Issue/Playbook/定时任务/小队/Worktree 加字段。\n\n## 步骤\n1. 结构体：在 model/workboard.go 加字段，带 json tag 与 omitempty。\n2. 可见性：检查 service 列表/读取方法是否透出。\n3. 写入：保存方法逐字段赋值；新建带 Owner/Space/OrgID/Created。\n4. 兼容：历史数据零值读取端兜底；切片注意空切片不清空。\n5. 前端：web/work.js 的 bootstrap、表单、列表同步改，补样式。\n6. 测试：补读写往返断言。\n\n## 约束\n- 只改结构体会导致 service 写入丢字段。\n- 内置示例字段要同步 builtinWork*。\n\n## 验收\n- make test 覆盖新字段读写；make web-build 通过；老状态文件启动正常。",
     ["openiter", "workboard", "go"], 18),
    ("skill-example-workboard-seed", "工作台示例种子维护", "加示例先过三条硬约束：幂等、不覆盖、可直接跑",
     "## 适用场景\n修改 workboard_seed.go 中的 Playbook / 定时任务 / 小队示例。\n\n## 步骤\n1. 看版本号：只给老库补示例才递增 workboardSeedVersionCurrent。\n2. 独立判空：三个集合各自判断为空才注入。\n3. 定时任务：cron 5 段，Enabled 默认 false。\n4. Playbook：Content 写「适用场景/步骤/约束/验收」。\n5. 小队：Leader/Members 只填执行器 ID。\n6. 可见性：Space 留空表示全局可见。\n\n## 约束\n- 递增版本号等于给删光示例的用户重新注入。\n- 不在 Normalize 里注入，只在启动迁移里调用。\n\n## 验收\n- store 与 handler 的种子可见性用例全部通过。",
     ["openiter", "seed", "workboard"], 9),
    ("skill-example-web-build", "前端改动与产物校验", "改 web/*.js|css 后必须语法检查 + 构建，后端托管的是 dist",
     "## 适用场景\n修改 web/work.js、web/app.js、web/style.css。\n\n## 步骤\n1. 定位：先 Grep 渲染函数与 data-action 分发。\n2. 改源文件：只改 web/ 源码，不手改 dist。\n3. 语法检查：cd web && node --check 对应文件。\n4. 构建：cd web && npm run build。\n5. 样式：新增 class 在 style.css 对应区块补样式。\n\n## 约束\n- 只改源码不构建，界面上看不到变化。\n- 不顺手重排无关代码。\n\n## 验收\n- node --check 与 npm run build 均通过，界面可见改动。",
     ["openiter", "web", "vite"], 34),
    ("skill-example-executor-integration", "接入新执行器", "新增执行器要同步目录映射、小队可选成员与示例数据",
     "## 适用场景\n接入新 Agent 执行器，或调整已有执行器能力声明。\n\n## 步骤\n1. 目录：在 ChatExecutors 登记 ID、名称、启动方式。\n2. 可读名：executorNames 同步加映射。\n3. 小队：确认可作为 squad Leader/Members 被路由。\n4. 文档与示例：示例 prompt 里的执行器名保持一致。\n5. 测试：跑 workboard / mcp 相关用例。\n\n## 约束\n- 两处映射必须同步；认证信息走环境变量引用。\n\n## 验收\n- 工作台可指派新执行器，建任务后能领取执行。",
     ["openiter", "executor", "agent"], 7),
    ("skill-bigtech-working-backwards", "逆向工作法（Working Backwards）", "先写用户视角的发布新闻稿再动手，避免做出没人要的功能（Amazon）",
     "## 适用场景\n新功能立项、需求模糊、团队对做什么争论不休。\n\n## 步骤\n1. 写新闻稿：假设功能已上线，写给用户的标题、价值、用法、改变。\n2. 写 FAQ：列出用户/销售/客服最可能问的 10 个问题并回答。\n3. 倒推最小集：从新闻稿的承诺倒推必须实现的能力，砍掉支撑不了的。\n4. 再写技术方案：用户价值清晰后才进入设计。\n\n## 约束\n- 不从技术能不能出发，先从用户要不要出发。\n- 新闻稿写不出来的价值就不要建任务。\n\n## 验收\n- 不懂技术的人读完能说清解决什么问题；验收能追溯到新闻稿承诺。",
     ["analyst", "requirement", "product"], 26),
    ("skill-bigtech-five-whys", "5 Whys 根因分析", "连续追问五层为什么，把人为失误挖成机制缺失（Toyota / 大厂通用）",
     "## 适用场景\n原因不明显、看起来是某人手滑、同类问题反复出现。\n\n## 步骤\n1. 量化问题：用数据描述发生了什么、何时、影响多大。\n2. 逐层追问：对每层原因问为什么，基于事实和证据。\n3. 识别系统根因：根因应是缺校验/没有门禁/监控盲区，不是某人疏忽。\n4. 设计防呆：让同类问题在机制上无法再发生，而不是靠人更小心。\n\n## 约束\n- 停在人为失误不算找到根因。\n- 每层为什么都要有依据，不靠猜测。\n\n## 验收\n- 根因是系统性的，修复不依赖下次注意。",
     ["codebuddy", "opencode", "bugfix"], 33),
    ("skill-bigtech-blameless-postmortem", "无责故障复盘", "对事不对人，把事故变成系统改进（Google SRE）",
     "## 适用场景\n线上故障、严重缺陷处理完毕后产出复盘。\n\n## 步骤\n1. 还原时间线：从第一个异常到完全恢复，列关键事件与决策。\n2. 列促成因素：监控缺失/文档过时/权限过宽，不写谁的责任。\n3. 区分触发与根因：重点是为什么防线没拦住。\n4. 生成行动项：做什么、谁负责、截止日期，按防止复发排序。\n\n## 约束\n- 不出现个人指责，聚焦系统与流程。\n- 时间线基于事实；行动项必须有人跟进。\n\n## 验收\n- 含时间线、促成因素、根因、行动项四部分，每项有责任人与完成标准。",
     ["ops", "release", "review"], 19),
    ("skill-bigtech-testing-pyramid", "测试金字塔策略", "底层多单元测试、顶层少端到端，既快又稳（Google / 行业通行）",
     "## 适用场景\n设计测试方案、覆盖不足、端到端又慢又脆。\n\n## 步骤\n1. 底层单元测试：覆盖核心逻辑与边界，最多最快最稳。\n2. 中层集成测试：覆盖模块协作（数据库/HTTP/队列）。\n3. 顶层端到端：只覆盖关键用户路径，数量最少。\n4. 校准比例：单元>集成>E2E，E2E 过多就把边界下沉到单元。\n\n## 约束\n- 不用 E2E 覆盖所有边界。\n- flaky 的要么修要么删。\n\n## 验收\n- 核心逻辑有单测、关键路径有 E2E；CI 反馈及时。",
     ["opencode", "codebuddy", "test"], 44),
    ("skill-bigtech-canary-release", "灰度发布与回滚", "小流量验证、可观测、可秒级回滚再逐步放量（Google / Amazon）",
     "## 适用场景\n发布有风险的功能、数据库变更、影响面大的配置调整。\n\n## 步骤\n1. 定义观测指标：错误率/延迟/转化率与回滚阈值。\n2. 小流量验证：1%→5%→25%→100%，每档观察足够时间。\n3. 准备回滚：发布前写好一键回滚并验证，明确谁有权触发。\n4. 放量决策：对照阈值，异常立即回滚不侥幸。\n\n## 约束\n- 没有回滚方案不允许发布。\n- 观测窗口要覆盖足够样本。\n\n## 验收\n- 发布记录含各档流量、指标与决策；回滚经过验证。",
     ["release", "ops", "codebuddy"], 21),
    ("skill-bigtech-code-review", "代码评审清单", "评审看设计、功能、测试、可读性四件事，给可执行意见（Google / Meta）",
     "## 适用场景\n任务待评审、PR 评审、方案对比。\n\n## 评审顺序\n1. 设计：符合架构？有更简做法？引入不必要复杂度？\n2. 功能：完整实现需求？边界（空值/并发/权限）处理了？\n3. 测试：覆盖主要路径？断言验证行为而非实现？\n4. 可读性：命名表达意图？复杂逻辑有必要注释？\n\n## 结论口径\n- 通过：满足验收且四项无阻断问题。\n- 需修改：指出文件/位置/期望行为，不说再优化一下。\n\n## 约束\n- 单次聚焦 400 行内改动；24 小时内首次响应。\n\n## 验收\n- 意见具体可执行；结论与验收逐条对应。",
     ["review", "opencode", "quality"], 38),
    ("skill-bigtech-design-doc", "设计文档（Design Doc）", "写代码前先写清背景、目标、方案与取舍（Amazon 六页纸 / RFC）",
     "## 适用场景\n跨团队方案、影响面大的改动、需多人对齐的技术决策。\n\n## 步骤\n1. 背景与问题：为什么做？不做会怎样？用数据说明。\n2. 目标与非目标：明确做什么、不做什么，防范围蔓延。\n3. 方案设计：核心思路、关键决策、替代方案及取舍理由。\n4. 风险与回滚：可能出问题的地方及应对。\n5. 征求意见：发给相关方评审，修订后再动手。\n\n## 约束\n- 先写清楚再写代码；控制篇幅，重点写决策与取舍。\n\n## 验收\n- 相关方评审通过，关键决策有书面理由；实现逐条对应设计。",
     ["analyst", "review", "product"], 15),
    ("skill-bigtech-incident-response", "事故响应流程", "先止血再查因，全程可追踪（Google SRE / 大厂 On-call）",
     "## 适用场景\n线上告警、服务不可用、数据异常等紧急事故。\n\n## 步骤\n1. 确认影响：判断用户是否受影响、范围多大，定事故等级。\n2. 止血优先：先恢复（回滚/降级/切流），不在故障中查根因。\n3. 建立沟通：拉群同步、指定指挥人，每 15 分钟更新。\n4. 记录时间线：边处理边记录关键操作与决策。\n5. 事后复盘：恢复后 48 小时内按无责复盘完成。\n\n## 约束\n- 止血阶段不做根因分析和长期修复。\n- 不在生产做未经验证的实验性修复。\n\n## 验收\n- 恢复时间与用户影响有记录；复盘完成且行动项有人跟进。",
     ["ops", "release", "codebuddy"], 12),
]

AUTOPILOTS = [
    ("auto-example-standup", "每日站会汇总", "0 9 * * 1-5",
     "汇总昨天到现在的看板进展，输出一段可直接发到群里的站会简报：\n1. 昨天完成的任务（标题 + 一句话结论）\n2. 今天在做的任务（标题 + 当前卡在哪）\n3. 被阻塞的任务（原因 + 需要谁协助）\n4. 待评审任务数量\n控制在 300 字以内。", "codebuddy"),
    ("auto-example-triage", "每周缺陷分诊", "0 10 * * 1",
     "扫描过去 7 天通过渠道创建的缺陷任务：\n1. 缺复现步骤的评论请补充\n2. 同模块超 3 个未关闭缺陷标「模块风险」\n3. 优先级为空或 P2 但涉及支付/登录/权限的建议提升\n输出分诊清单。", "opencode"),
    ("auto-example-flaky", "每周失败任务复盘", "0 11 * * 5",
     "统计过去 7 天失败或重试过的任务：\n1. 按原因归类（环境/代码/测试不稳定/超时）\n2. 找出重复失败 2 次以上的任务\n3. 给出 3 条优先改进建议\n结论要能直接转成看板任务。", "codebuddy"),
    ("auto-example-deps", "每夜依赖体检", "0 2 * * *",
     "检查项目依赖健康状况：\n1. 高危漏洞（直接依赖优先）\n2. 已废弃（deprecated）的包\n3. 大版本落后超 2 个的直接依赖\n输出清单：包名、当前版本、建议版本、风险等级。不自动升级。", "opencode"),
    ("auto-example-regression", "每日回归守卫", "0 8 * * 1-5",
     "对 OpenIter 仓库做每日健康检查：\n1. server/ 下单测，列失败用例并归类\n2. web/ 下 node --check 与构建，报告语法/构建错误\n3. 检查 web/dist 与源码是否一致\n输出失败项清单 + 一句话定位，不自动改代码。", "codebuddy"),
    ("auto-example-playbook-usage", "每周 Playbook 复用复盘", "0 18 * * 5",
     "统计本周 Playbook 使用情况：\n1. 按 uses 从高到低列出\n2. 找出长期未复用（uses=0 且超 30 天）的建议合并或删除\n3. 结合已完成任务判断哪些值得沉淀为新 Playbook\n输出清单，可直接转成看板任务。", "opencode"),
    ("auto-bigtech-ci-health", "每日 CI 健康巡检", "0 9 * * 1-5",
     "每工作日检查 CI 健康度：\n1. 过去 24h 失败/超时流水线数量与最常见错误\n2. 构建时长超基线 50% 的任务\n3. 连续失败 2 次以上的任务，判断代码或环境问题\n4. 给出 3 条优先改进建议\n只出报告不改代码。", "opencode"),
    ("auto-bigtech-error-budget", "每周错误预算复盘（SRE）", "0 10 * * 1",
     "按 SRE 错误预算复盘上周稳定性：\n1. 统计失败任务占比，对照错误预算阈值\n2. 超额则建议暂停非关键需求、优先稳定性\n3. 列消耗预算最多的 3 个任务与根因\n4. 给出本周改进项，标注是否触发冻结发布。", "codebuddy"),
    ("auto-bigtech-review-sla", "评审 SLA 周报", "0 11 * * 1",
     "统计上周评审响应情况：\n1. 待评审平均等待时长，超 24h 列清单\n2. 驳回比例与最常见原因\n3. 哪些执行器/成员一次通过率最高\n4. 给出缩短评审周期的建议。", "opencode"),
    ("auto-bigtech-dora", "每周研发效能指标（DORA）", "0 14 * * 5",
     "按 DORA 四指标汇总本周效能：\n1. 交付吞吐：完成数与状态流转\n2. 交付速度：派发到完成平均耗时\n3. 稳定性：失败率/重试率/驳回率\n4. 效率：各执行器完成量与耗时\n每项标注环比趋势。", "codebuddy"),
    ("auto-bigtech-oncall-handoff", "值班交接简报", "0 9,18 * * 1-5",
     "生成值班交接简报（5 分钟掌握现状）：\n1. 当前 running/review/被阻塞任务及卡点\n2. 过去 12h 新增高优先级缺陷与告警\n3. 进行中的发布/变更及回滚方案\n4. 需重点跟进的 3 件事\n按当前状态/风险/待办三段，400 字内。", "opencode"),
    ("auto-bigtech-tech-debt", "技术债雷达", "0 15 * * 5",
     "梳理技术债清单：\n1. 反复失败或多次重试的任务，标记脆弱模块\n2. 驳回反复提到缺测试/耦合重的，汇总共性\n3. 长期停留 backlog 超 30 天的改进任务\n4. 按影响面×修复成本排序，给 3 条最值得还的债\n只报告不改代码。", "codebuddy"),
    ("auto-bigtech-squad-load", "小队负载均衡周报", "0 16 * * 5",
     "统计各小队负载与产出：\n1. 每队任务/完成/失败/平均耗时\n2. 识别过载与闲置小队\n3. leader 路由是否均衡\n4. 给出跨队调配与成员调整建议\n建议要能直接转成看板任务。", "opencode"),
    ("auto-bigtech-alert-noise", "告警降噪分析（On-call）", "0 17 * * 5",
     "分析收件箱与告警推动降噪：\n1. 统计各类提醒数量\n2. 找出可规则消除的重复提醒\n3. 区分需人决策与可自动处理的通知\n4. 给出 3 条降噪建议，减少无效打扰\n只建议不自动改规则。", "codebuddy"),
]

SQUADS = [
    ("squad-example-delivery", "交付小队", "承接常规功能开发与缺陷修复，leader 按负载自动选执行器",
     "codebuddy", ["codebuddy", "opencode"]),
    ("squad-example-quality", "质量小队", "专注回归验证与测试补全，任务派给最擅长测试的执行器",
     "opencode", ["opencode", "codebuddy"]),
    ("squad-example-workboard", "工作台迭代小队", "承接 OpenIter 工作台前后端联调，后端主写、前端交叉验证",
     "codebuddy", ["codebuddy", "opencode", "claude"]),
]

# (id, title, state, assignee, priority, labels, squad, group, days_ago, acceptance, body)
ISSUES = [
    ("issue-sample-1", "登录页验证码在 Safari 下不刷新", "backlog", "", "P1",
     ["缺陷", "前端"], "squad-example-quality", "delivery", 4,
     "- Safari 下点击刷新能拿到新验证码\n- Chrome/Firefox 行为不变",
     "用户反馈 Safari 点击「换一张」后验证码图片不更新，怀疑是缓存头没设置。"),
    ("issue-sample-2", "工作台看板支持按小队筛选", "todo", "codebuddy", "P2",
     ["需求", "工作台"], "squad-example-workboard", "delivery", 3,
     "- 看板顶部可按小队过滤\n- 刷新后筛选状态保留",
     "任务多了以后很难按小队查看，希望看板顶部加小队筛选。"),
    ("issue-sample-3", "chat 执行 diff 把未跟踪文件标为 new file", "running", "codebuddy", "P2",
     ["缺陷", "执行器"], "squad-example-delivery", "delivery", 1,
     "- 新增文件在 diff 里显示 new file\n- 删除文件显示 deleted file",
     "当前 git diff 只显示修改内容，新增/删除文件没有标识。"),
    ("issue-sample-4", "把「理解与取证」沉淀为可复用的 Playbook", "review", "codebuddy", "P2",
     ["经验沉淀"], "squad-example-quality", "delivery", 2,
     "- Content 包含适用场景/步骤/约束/验收四段\n- 任意 Agent 可复用",
     "把之前的排查经验整理成 Playbook，供其他 Agent 复用。"),
    ("issue-sample-5", "修正 API 鉴权中间件对 OPTIONS 的拦截", "done", "opencode", "P0",
     ["缺陷", "后端"], "squad-example-delivery", "delivery", 6,
     "- OPTIONS 预检请求返回 204\n- 不触发鉴权失败",
     "前端跨域预检被鉴权中间件拦截，导致部分接口 401。"),
    ("issue-sample-6", "Playbook 增加标签筛选", "todo", "opencode", "P3",
     ["需求", "工作台"], "squad-example-workboard", "delivery", 2,
     "- Playbook 列表支持按标签过滤\n- 空标签不显示筛选项",
     "Playbook 变多后需要按标签快速定位。"),
]


def build_skills(existing):
    out = {}
    for sid, name, desc, content, tags, uses in SKILLS:
        prev = existing.get(sid) or {}
        out[sid] = {
            "id": sid, "name": name, "description": desc, "content": content,
            "tags": tags, "uses": uses, "owner": "平台预置", "space": "",
            "created": prev.get("created", ts(20)), "updated": ts(1),
        }
    return out


def build_autopilots(existing):
    out = {}
    for aid, name, cron, prompt, assignee in AUTOPILOTS:
        prev = existing.get(aid) or {}
        out[aid] = {
            "id": aid, "name": name, "schedule": cron, "prompt": prompt,
            "assignee": assignee, "enabled": False,
            "lastRun": prev.get("lastRun", ""), "nextRun": "",
            "runs": prev.get("runs", 0),
            "owner": "平台预置", "space": "",
            "created": prev.get("created", ts(20)), "updated": ts(1),
        }
    return out


def build_squads(existing):
    out = {}
    for sid, name, purpose, leader, members in SQUADS:
        prev = existing.get(sid) or {}
        out[sid] = {
            "id": sid, "name": name, "purpose": purpose,
            "leader": leader, "members": members,
            "owner": "平台预置", "space": "",
            "created": prev.get("created", ts(20)), "updated": ts(1),
        }
    return out


def build_issues_and_inbox(existing_issues, existing_inbox, project_id):
    issues, inbox = {}, {}
    for iid, title, state, assignee, prio, labels, squad, group, ago, acceptance, body in ISSUES:
        prev = existing_issues.get(iid) or {}
        created = prev.get("created", ts(ago))
        item = {
            "id": iid, "title": title, "body": body, "acceptance": acceptance,
            "state": state, "priority": prio, "labels": labels, "group": group,
            "owner": OWNER, "space": SPACE,
            "created": created, "updated": ts(0, ago),
        }
        if assignee:
            item["assignee"] = assignee
        if project_id:
            item["workspaceId"] = project_id
        if squad:
            item["squadId"] = squad
        if state == "review":
            item["review"] = prev.get("review", "")
            item["attempts"] = 1
        if state == "done":
            item["review"] = "approved"
            item["reviewBy"] = OWNER
            item["attempts"] = 1
        if state == "backlog":
            item["triage"] = True
        issues[iid] = item

        if state == "review":
            iid_inbox = "inbox-sample-" + iid.replace("issue-", "")
            inbox[iid_inbox] = {
                "id": iid_inbox, "kind": "review", "issueId": iid,
                "title": "等待评审：" + title,
                "detail": "Agent 已完成执行，确认结果后关闭任务。",
                "read": False, "owner": OWNER, "space": SPACE, "at": ts(0, ago),
            }
        if state == "running":
            iid_inbox = "inbox-sample-" + iid.replace("issue-", "")
            inbox[iid_inbox] = {
                "id": iid_inbox, "kind": "blocked", "issueId": iid,
                "title": "执行中：" + title,
                "detail": "CodeBuddy 正在执行，稍后查看结果。",
                "read": False, "owner": OWNER, "space": SPACE, "at": ts(0, 1),
            }
    return issues, inbox


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--state", default="server/data/state.json")
    ap.add_argument("--keep-user", action="store_true",
                    help="保留用户自建的看板任务与收件箱（默认不动它们，只覆盖 seed 前缀的条目）")
    args = ap.parse_args()

    if not os.path.exists(args.state):
        sys.exit(f"状态文件不存在：{args.state}")

    with open(args.state, encoding="utf-8") as f:
        data = json.load(f)

    for key, builder in (("workSkills", build_skills),
                         ("workAutopilots", build_autopilots),
                         ("workSquads", build_squads)):
        existing = data.get(key) or {}
        seeded = builder(existing)
        existing.update(seeded)
        data[key] = existing
        print(f"{key}: +{len(seeded)} 预设")

    proj = data.get("localProjects") or {}
    project_id = next((k for k, v in proj.items() if v.get("name") == "openiter"), "")
    issues, inbox = build_issues_and_inbox(
        data.get("workIssues") or {}, data.get("workInbox") or {}, project_id)
    data.setdefault("workIssues", {}).update(issues)
    data.setdefault("workInbox", {}).update(inbox)
    print(f"workIssues: +{len(issues)} 预设, workInbox: +{len(inbox)} 预设, project={project_id or '(none)'}")

    tmp = args.state + ".tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, separators=(",", ":"))
    os.replace(tmp, args.state)
    print(f"已写入 {args.state}")


if __name__ == "__main__":
    main()
