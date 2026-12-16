package handler

import (
	"log"
	"net/http"
	"os"
)

// noCache 禁止浏览器缓存静态资源，避免前端改版后仍显示旧页面。
func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// Routes 注册全部 HTTP 路由，并统一挂载鉴权中间件。
func (a *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/session", a.sessionInfo)
	mux.HandleFunc("POST /api/login", a.login)
	mux.HandleFunc("POST /api/logout", a.logout)
	// 个人设置：登录账号自助修改密码（校验旧密码，不走管理员改密接口）。
	mux.HandleFunc("POST /api/profile/password", a.changePassword)
	mux.HandleFunc("GET /api/bootstrap", a.bootstrap)
	// 审计日志：仅 audit:view 可见，按当前空间隔离。
	mux.HandleFunc("GET /api/audits", a.audits)
	mux.HandleFunc("POST /api/intent", a.parseIntent)
	mux.HandleFunc("PUT /api/configs/{id}", a.saveConfig)
	mux.HandleFunc("POST /api/configs/{id}/check", a.checkConfig)
	mux.HandleFunc("PUT /api/workflows/{id}", a.saveWorkflow)
	mux.HandleFunc("DELETE /api/workflows/{id}", a.deleteWorkflow)
	mux.HandleFunc("POST /api/workflow-preview", a.previewWorkflow)
	mux.HandleFunc("POST /api/workflow-generate", a.generateWorkflow)
	// 画布试运行：只跑 Agent 节点，不产生正式运行记录与外部副作用。
	mux.HandleFunc("POST /api/workflow-trial", a.trialRun)
	mux.HandleFunc("GET /api/workflow-trial-sets", a.trialSets)
	mux.HandleFunc("POST /api/workflow-trial-sets", a.saveTrialSet)
	mux.HandleFunc("DELETE /api/workflow-trial-sets/{id}", a.deleteTrialSet)
	// 框架注册 → 工作流同步：按框架阶段重新生成需求/缺陷工作流。
	mux.HandleFunc("POST /api/frameworks/{id}/workflows", a.rebuildFrameworkWorkflows)
	mux.HandleFunc("GET /api/templates", a.listTemplates)
	mux.HandleFunc("POST /api/templates", a.saveTemplate)
	mux.HandleFunc("DELETE /api/templates/{id}", a.deleteTemplate)
	mux.HandleFunc("POST /api/draft-prs/{id}", a.manageDraft)
	mux.HandleFunc("PUT /api/gate-policies/{id}", a.saveGatePolicy)
	mux.HandleFunc("POST /api/templates/{id}/apply", a.applyTemplate)
	mux.HandleFunc("POST /api/runs", a.startRun)
	mux.HandleFunc("POST /api/events/work-items", a.startRun)
	mux.HandleFunc("POST /api/runs/{id}/{action}", a.runAction)
	mux.HandleFunc("GET /api/runs/{id}", a.getWorkflowRun)
	mux.HandleFunc("GET /api/runs/{id}/events", a.runEvents)
	mux.HandleFunc("GET /api/runs/{id}/report", a.report)
	mux.HandleFunc("GET /api/runs/{id}/nodes/{node}/artifacts/{file}", a.pluginArtifact)
	mux.HandleFunc("GET /api/chat/bootstrap", a.chatBootstrap)
	// 执行器目录：系统自带 + 本机已安装的编码 Agent CLI（codex / opencode / codebuddy / claude）。
	mux.HandleFunc("GET /api/chat/executors", a.chatExecutors)
	// 一键安装缺失的执行器：只执行内置白名单命令，供输入框下拉里的「安装」按钮使用。
	mux.HandleFunc("POST /api/chat/executors/{id}/install", a.installChatExecutor)
	mux.HandleFunc("GET /api/chat/sessions/{id}/messages", a.chatMessages)
	mux.HandleFunc("DELETE /api/chat/sessions/{id}/messages", a.deleteChatMessage)
	mux.HandleFunc("POST /api/chat/sessions/{id}/messages/feedback", a.saveChatMessageFeedback)
	mux.HandleFunc("GET /api/chat/sessions/{id}/team", a.chatTeam)
	mux.HandleFunc("POST /api/chat/sessions/{id}/team", a.updateChatTeam)
	mux.HandleFunc("DELETE /api/chat/sessions/{id}", a.deleteChatSession)
	mux.HandleFunc("POST /api/chat/stream", a.chatStream)
	mux.HandleFunc("POST /api/chat/executions", a.startChatExecution)
	mux.HandleFunc("GET /api/chat/executions/{id}", a.getChatExecution)
	mux.HandleFunc("GET /api/chat/executions/{id}/events", a.chatExecutionEvents)
	mux.HandleFunc("GET /api/chat/executions/{id}/diff", a.chatExecutionDiff)
	mux.HandleFunc("POST /api/chat/executions/{id}/stop", a.stopChatExecution)
	mux.HandleFunc("POST /api/chat/group-stream", a.groupChatStream)
	// 阶段化交付流水线：按业务线子能力顺序产出结构化文档，可逐阶段推进。
	mux.HandleFunc("POST /api/chat/pipeline-stream", a.pipelineStream)
	// 编辑已产出的阶段文档：改完作为下游阶段的输入。
	mux.HandleFunc("PUT /api/chat/pipeline/stage", a.savePipelineStage)
	mux.HandleFunc("POST /api/chat/approvals/{id}/resolve", a.resolveApproval)
	// 工作看板：Issue 指派给 Agent → 自动执行 → 评审门禁，外加 Playbook / 定时任务 / 收件箱 / 用量。
	mux.HandleFunc("GET /api/work/bootstrap", a.workBoardBootstrap)
	// 工作区级实时摘要与事件流：驱动侧栏角标、收件箱与指标条，
	// 不绑定单次运行，关掉详情页也持续推送。
	mux.HandleFunc("GET /api/work/pulse", a.workPulse)
	mux.HandleFunc("GET /api/work/events", a.workEvents)
	mux.HandleFunc("POST /api/work/issues", a.saveWorkIssue)
	mux.HandleFunc("PUT /api/work/issues/{id}", a.saveWorkIssue)
	mux.HandleFunc("PATCH /api/work/issues/{id}/execution", a.saveWorkIssueExecution)
	mux.HandleFunc("GET /api/work/issues/{id}", a.getWorkIssue)
	mux.HandleFunc("DELETE /api/work/issues/{id}", a.deleteWorkIssue)
	mux.HandleFunc("POST /api/work/issues/{id}/move", a.moveWorkIssue)
	mux.HandleFunc("POST /api/work/issues/{id}/review", a.reviewWorkIssue)
	mux.HandleFunc("POST /api/work/issues/{id}/dispatch", a.dispatchWorkIssue)
	mux.HandleFunc("POST /api/work/issues/{id}/runs", a.startWorkIssueWorkflow)
	mux.HandleFunc("POST /api/work/issues/{id}/comments", a.addWorkComment)
	mux.HandleFunc("POST /api/work/skills", a.saveWorkSkill)
	mux.HandleFunc("PUT /api/work/skills/{id}", a.saveWorkSkill)
	mux.HandleFunc("DELETE /api/work/skills/{id}", a.deleteWorkSkill)
	mux.HandleFunc("POST /api/work/autopilots", a.saveWorkAutopilot)
	mux.HandleFunc("PUT /api/work/autopilots/{id}", a.saveWorkAutopilot)
	mux.HandleFunc("DELETE /api/work/autopilots/{id}", a.deleteWorkAutopilot)
	mux.HandleFunc("POST /api/work/inbox/read", a.readWorkInbox)
	// 并行工作树（对齐 Orca）：同一任务派生多个 worker，各自独立分支，diff 回传评审。
	mux.HandleFunc("GET /api/work/issues/{id}/worktrees", a.workWorktrees)
	mux.HandleFunc("POST /api/work/issues/{id}/worktrees", a.createWorkWorktree)
	// 多方案对比：同一任务派生多个 worker，横向比较改动量后挑一个合并。
	mux.HandleFunc("GET /api/work/issues/{id}/compare", a.compareWorkWorktrees)
	mux.HandleFunc("GET /api/work/worktrees/{id}/diff", a.workWorktreeDiff)
	mux.HandleFunc("POST /api/work/worktrees/{id}/merge", a.mergeWorkWorktree)
	mux.HandleFunc("POST /api/work/worktrees/{id}/discard", a.discardWorkWorktree)
	// 小队、运行中插话、手动重试、可回放日志与按任务成本。
	mux.HandleFunc("POST /api/work/squads", a.saveWorkSquad)
	mux.HandleFunc("PUT /api/work/squads/{id}", a.saveWorkSquad)
	mux.HandleFunc("DELETE /api/work/squads/{id}", a.deleteWorkSquad)
	mux.HandleFunc("POST /api/work/issues/{id}/steer", a.steerWorkIssue)
	mux.HandleFunc("POST /api/work/issues/{id}/retry", a.retryWorkIssue)
	mux.HandleFunc("GET /api/work/issues/{id}/logs", a.workRunLogs)
	mux.HandleFunc("GET /api/work/issues/{id}/usage", a.workIssueUsage)
	// 融合层：分诊、子任务屏障、方案级评审、线程并发。
	mux.HandleFunc("POST /api/work/issues/{id}/accept", a.acceptWorkIssue)
	mux.HandleFunc("POST /api/work/issues/{id}/split", a.splitWorkIssue)
	mux.HandleFunc("GET /api/work/issues/{id}/children", a.workIssueChildren)
	mux.HandleFunc("POST /api/work/issues/{id}/children/dispatch", a.dispatchWorkChildren)
	mux.HandleFunc("POST /api/work/issues/{id}/select-worktree", a.selectWorkWorktree)
	mux.HandleFunc("POST /api/work/issues/{id}/merge-selected", a.mergeSelectedWorktree)
	mux.HandleFunc("GET /api/work/issues/{id}/threads", a.workIssueThreads)
	// 产品化：leader 自动路由、合并后沉淀 Playbook、真实 token 成本。
	mux.HandleFunc("POST /api/work/issues/{id}/route", a.routeWorkIssue)
	mux.HandleFunc("POST /api/work/issues/{id}/distill", a.distillWorkIssue)
	mux.HandleFunc("GET /api/work/issues/{id}/cost", a.workIssueCost)
	// Orca 工具直调：本地 opencode 小操作，不建任务直接出结果。
	mux.HandleFunc("GET /api/orca/tools", a.orcaTools)
	mux.HandleFunc("POST /api/orca/tools/run", a.runOrcaTool)
	mux.HandleFunc("GET /api/orca/project-status", a.orcaProjectStatus)
	mux.HandleFunc("POST /api/orca/tools/promote", a.promoteOrcaTool)
	// Orca 能力：Automations（定时/事件/webhook/一次性）、Artifacts（产物分享）、
	// Design Mode（元素抓取）、Split Anything（分屏布局）、diff 行内批注。
	mux.HandleFunc("GET /api/work/automations", a.workAutomations)
	mux.HandleFunc("POST /api/work/automations", a.saveWorkAutomation)
	mux.HandleFunc("PUT /api/work/automations/{id}", a.saveWorkAutomation)
	mux.HandleFunc("DELETE /api/work/automations/{id}", a.deleteWorkAutomation)
	mux.HandleFunc("GET /api/work/automations/{id}/runs", a.workAutomationRuns)
	mux.HandleFunc("POST /api/work/automations/{id}/trigger", a.triggerWorkAutomation)
	mux.HandleFunc("POST /public/work/automations/{id}/webhook/{key}", a.publicAutomationWebhook)
	// 渠道建单：外部 IM / CI / 监控通过带密钥 webhook 直接建看板 Issue（对齐 Multica channel triggers）。
	mux.HandleFunc("GET /api/work/triggers", a.workChannelTriggers)
	mux.HandleFunc("POST /api/work/triggers", a.saveWorkChannelTrigger)
	mux.HandleFunc("PUT /api/work/triggers/{id}", a.saveWorkChannelTrigger)
	mux.HandleFunc("DELETE /api/work/triggers/{id}", a.deleteWorkChannelTrigger)
	mux.HandleFunc("POST /api/work/triggers/{id}/rotate", a.rotateWorkChannelTriggerKey)
	mux.HandleFunc("POST /public/work/triggers/{id}/issue/{key}", a.publicWorkTriggerWebhook)
	mux.HandleFunc("GET /api/work/artifacts", a.workArtifacts)
	mux.HandleFunc("POST /api/work/artifacts", a.saveWorkArtifact)
	mux.HandleFunc("PUT /api/work/artifacts/{id}", a.saveWorkArtifact)
	mux.HandleFunc("POST /api/work/artifacts/{id}/share", a.shareWorkArtifact)
	mux.HandleFunc("GET /public/artifacts/{token}", a.publicWorkArtifact)
	mux.HandleFunc("GET /api/work/elements", a.workElements)
	mux.HandleFunc("POST /api/work/elements", a.saveWorkElement)
	mux.HandleFunc("PUT /api/work/elements/{id}", a.saveWorkElement)
	mux.HandleFunc("GET /api/work/layouts", a.workLayouts)
	mux.HandleFunc("POST /api/work/layouts", a.saveWorkLayout)
	mux.HandleFunc("PUT /api/work/layouts/{id}", a.saveWorkLayout)
	mux.HandleFunc("DELETE /api/work/layouts/{id}", a.deleteWorkLayout)
	mux.HandleFunc("GET /api/work/review-comments", a.workReviewComments)
	mux.HandleFunc("POST /api/work/issues/{id}/review-comments", a.addWorkReviewComment)
	mux.HandleFunc("POST /api/work/review-comments/{id}/resolve", a.resolveWorkReviewComment)
	mux.HandleFunc("POST /api/work/issues/{id}/review-comments/send", a.sendReviewComments)
	mux.HandleFunc("GET /api/ai/catalog", a.aiCatalog)
	mux.HandleFunc("POST /api/ai/providers", a.aiSaveProvider)
	mux.HandleFunc("POST /api/ai/providers/delete", a.aiDeleteProvider)
	mux.HandleFunc("POST /api/ai/providers/test", a.aiTestProvider)
	mux.HandleFunc("POST /api/ai/models", a.aiSaveModel)
	mux.HandleFunc("POST /api/ai/models/delete", a.aiDeleteModel)
	mux.HandleFunc("POST /api/ai/models/test", a.aiTestModel)
	mux.HandleFunc("PUT /api/ai/assistant", a.aiSaveAssistant)
	// 账号体系（调用令牌）与用量统计
	mux.HandleFunc("GET /api/ai/tokens", a.aiTokens)
	mux.HandleFunc("POST /api/ai/tokens", a.aiSaveToken)
	mux.HandleFunc("POST /api/ai/tokens/delete", a.aiDeleteToken)
	mux.HandleFunc("GET /api/ai/usage", a.aiUsage)
	// 路由组：模板 / 组配置 / 全局设置
	mux.HandleFunc("POST /api/ai/route-groups", a.aiSaveRouteGroup)
	mux.HandleFunc("POST /api/ai/route-groups/delete", a.aiDeleteRouteGroup)
	mux.HandleFunc("PUT /api/ai/route-settings", a.aiSaveRouteSettings)
	// 对外 OpenAI 兼容网关：用调用令牌鉴权，不走会话。
	mux.HandleFunc("POST /v1/chat/completions", a.aiGatewayChat)
	mux.HandleFunc("GET /v1/models", a.aiGatewayModels)
	mux.HandleFunc("PUT /api/channels/{id}", a.saveChannel)
	mux.HandleFunc("PUT /api/event-rules/{id}", a.saveEventRule)
	mux.HandleFunc("POST /api/events/{id}/ingest", a.publicEvent)
	mux.HandleFunc("GET /api/mcp/info", a.mcpServerInfo)
	mux.HandleFunc("POST /api/mcp", a.mcpHandle)
	mux.HandleFunc("POST /api/mcp/test", a.mcpTest)
	mux.HandleFunc("GET /public/callbacks/decision", a.publicCallback)
	mux.HandleFunc("POST /public/callbacks/decision", a.publicCallback)
	mux.HandleFunc("POST /public/feishu/callback", a.feishuCallback)
	mux.HandleFunc("GET /api/mcp/sse", a.mcpSSE)
	mux.HandleFunc("POST /api/mcp/messages", a.mcpMessages)
	mux.HandleFunc("POST /api/mcp/stream", a.mcpStream)
	mux.HandleFunc("PUT /api/mcp-servers/{id}", a.saveMCPServer)
	mux.HandleFunc("GET /api/export/targets", a.exportTargets)
	mux.HandleFunc("GET /api/export/preview/{target}", a.exportPreview)
	mux.HandleFunc("GET /api/export/download/{target}", a.exportDownload)
	mux.HandleFunc("POST /api/export/install/{target}", a.installExport)
	mux.HandleFunc("POST /api/export/dispatch/{target}", a.exportDispatch)
	mux.HandleFunc("GET /api/export/queue", a.exportQueue)
	mux.HandleFunc("DELETE /api/export/queue/{id}", a.cancelExport)
	mux.HandleFunc("GET /api/agent/connect", a.agentConnect)
	mux.HandleFunc("GET /api/agent/devices", a.agentDevices)
	mux.HandleFunc("POST /api/agent/exec", a.agentExec)
	// 本机研发：项目登记 + 工具链探测/安装，支撑「自然语言 → 本机执行 → 测试」链路。
	mux.HandleFunc("GET /api/local/projects", a.localProjects)
	mux.HandleFunc("POST /api/local/projects", a.saveLocalProject)
	mux.HandleFunc("DELETE /api/local/projects/{id}", a.deleteLocalProject)
	// 目录浏览：让「选择项目路径」像 WorkBuddy 一样逐层点选，而不是手打绝对路径。
	mux.HandleFunc("GET /api/local/browse", a.browseLocalDir)
	mux.HandleFunc("GET /api/local/tools", a.localTools)
	mux.HandleFunc("POST /api/local/tools/install", a.installLocalTool)
	mux.HandleFunc("GET /api/runs/{id}/logs", a.listLogs)
	mux.HandleFunc("GET /api/runs/{id}/tool-calls", a.listToolCalls)
	mux.HandleFunc("GET /api/runs/{id}/evidences", a.evidenceList)
	mux.HandleFunc("POST /api/runs/{id}/rerun", a.rerunFromNode)
	mux.HandleFunc("POST /api/runs/batch", a.batchApprove)
	mux.HandleFunc("GET /api/roles", a.listRoles)
	mux.HandleFunc("POST /api/roles", a.createRole)
	mux.HandleFunc("PUT /api/roles/{id}", a.updateRole)
	mux.HandleFunc("DELETE /api/roles/{id}", a.deleteRole)
	mux.HandleFunc("GET /api/permissions", a.listPermissions)
	mux.HandleFunc("PUT /api/permissions/{role}", a.saveRolePermissions)
	mux.HandleFunc("GET /api/permissions/effective", a.effectivePermissions)
	mux.HandleFunc("GET /api/policies", a.listPolicies)
	mux.HandleFunc("PUT /api/policies/{id}", a.savePolicy)
	mux.HandleFunc("DELETE /api/policies/{id}", a.deletePolicy)
	mux.HandleFunc("GET /api/users", a.listUsers)
	// 组织（租户）与成员：平台管理者跨组织管理，企业管理员只管本组织。
	mux.HandleFunc("GET /api/tenants/overview", a.tenantOverview)
	mux.HandleFunc("GET /api/organizations", a.listOrganizations)
	mux.HandleFunc("POST /api/organizations", a.createOrganization)
	mux.HandleFunc("PUT /api/organizations/{id}", a.updateOrganization)
	mux.HandleFunc("DELETE /api/organizations/{id}", a.deleteOrganization)
	mux.HandleFunc("GET /api/organizations/{id}/members", a.listOrgMembers)
	mux.HandleFunc("POST /api/organizations/{id}/members/batch", a.batchMembers)
	mux.HandleFunc("GET /api/organizations/{id}/invites", a.listInvites)
	mux.HandleFunc("POST /api/organizations/{id}/invites", a.createInvite)
	mux.HandleFunc("GET /api/invites/{token}", a.publicInvite)
	mux.HandleFunc("POST /api/invites/{token}/accept", a.acceptInvite)
	mux.HandleFunc("DELETE /api/invites/{token}", a.revokeInvite)
	mux.HandleFunc("PUT /api/organizations/{id}/members/{name}", a.saveOrgMember)
	mux.HandleFunc("DELETE /api/organizations/{id}/members/{name}", a.deleteOrgMember)
	mux.HandleFunc("PUT /api/users/{name}", a.saveUser)
	mux.HandleFunc("POST /api/users", a.createUser)
	mux.HandleFunc("DELETE /api/users/{name}", a.deleteUser)
	mux.HandleFunc("POST /local-runner/execute", a.localRunnerHandler)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	// 健康检查：容器编排（docker healthcheck / K8s probe）探活用，不依赖登录会话。
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	// 生产优先托管 Vite 构建产物；未构建时回退到源码目录，方便本地调试。
	webDir := Env("OPENITER_WEB", "../web/dist")
	if _, err := os.Stat(webDir); err != nil {
		webDir = "../web"
	}
	mux.Handle("GET /", noCache(http.FileServer(http.Dir(webDir))))
	return recoverPanic(a.auditRequestTrace(a.authorize(mux)))
}

// recoverPanic 兜底恢复处理器 panic：SSE 流一旦 panic 会直接断开连接，
// 前端只看到「点了没反应」，因此这里记录堆栈并尽量回一条 error 事件。
func recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if value := recover(); value != nil {
				log.Printf("panic %s %s: %v", r.Method, r.URL.Path, value)
				if w.Header().Get("Content-Type") == "" {
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(`{"error":"服务内部错误，请查看后端日志"}`))
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}
