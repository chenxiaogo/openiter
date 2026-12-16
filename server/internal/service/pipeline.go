package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openiter/internal/model"
)

const (
	// pipelineHeartbeat 是「模型迟迟不出字」时给前端的心跳间隔。
	pipelineHeartbeat = 5 * time.Second
	// pipelineDeltaInterval 是增量文本推送给前端的最小间隔，避免逐字刷屏。
	pipelineDeltaInterval = 120 * time.Millisecond
)

// 阶段化交付流水线：把「群聊自由讨论」升级成「按业务线子能力顺序产出结构化文档」。
//
// 设计参考 GitHub Copilot Workspace / Kiro / MetaGPT 的 spec-driven 做法：
//   - 阶段顺序 = 业务线配置的子能力顺序（不同业务线阶段不同，不写死）
//   - 每阶段产出一份 Markdown 文档，落库到阶段 Output
//   - 上游阶段的文档作为下游阶段的输入，保证前后承接
//   - 每阶段跑完可暂停等人工确认，确认后才推进下一阶段
//
// 与群聊（ChatGroup）的区别：群聊要求「简短、口语化、不重复」，流水线要求
// 「结构化、完整、可直接交付」，两者提示词完全不同，不能复用。

// PipelineStageArtifact 按子能力 ID 给出该阶段应产出的文档名。
// 未列出的能力用 <id>.md 兜底，避免新增能力时漏配。
var pipelineStageArtifact = map[string]string{
	"requirement": "requirements.md",
	"coding":      "implementation.md",
	"testing":     "test-report.md",
	"release":     "release-notes.md",
	"defect":      "defect-analysis.md",
	"retrieval":   "retrieval-notes.md",
	"insight":     "insight-report.md",
	"summary":     "summary.md",
	"report":      "report.md",
	"script":      "script.md",
	"storyboard":  "storyboard.md",
	"character":   "character-profile.md",
}

// pipelineStageInstruction 给每个阶段一句明确的产出要求，让文档结构稳定可比。
var pipelineStageInstruction = map[string]string{
	"requirement": "梳理需求边界、验收标准与未知信息。必须包含：背景、目标、功能点清单、验收标准（Given/When/Then）、待确认问题。",
	"coding":      "基于上游需求给出实现方案。必须包含：改动范围（文件级）、关键设计取舍、风险点、实施步骤。",
	"testing":     "基于上游需求与方案给出测试计划。必须包含：测试范围、用例清单（含边界与异常）、验证口径、回归影响面。",
	"release":     "给出发布与回滚方案。必须包含：发布前置检查、灰度策略、回滚触发条件与步骤、上线后健康检查项。",
	"defect":      "分析缺陷根因与修复建议。必须包含：现象、复现步骤、根因定位、影响范围、修复方案、回归验证点。",
	"retrieval":   "整理检索结果与引用来源。必须包含：查询意图、命中片段、来源引用、结论。",
	"insight":     "输出数据分析结论。必须包含：指标口径、数据观察、趋势判断、行动建议。",
	"summary":     "输出结构化摘要。必须包含：核心结论、关键信息点、待跟进事项。",
	"report":      "输出分析报告。必须包含：结论摘要、分析过程、数据支撑、建议。",
	"script":      "输出剧本内容。必须包含：人物、场景、对白、节奏说明。",
	"storyboard":  "输出分镜设计。必须包含：镜头编号、画面描述、转场方式。",
	"character":   "输出角色设定。必须包含：外貌、性格、动机、视觉一致性要求。",
}

// PipelineRequest 一次流水线推进请求。
type PipelineRequest struct {
	SessionID      string
	ConversationID string
	InConversation bool
	User           User
	Question       string // 初始需求描述（首轮必填）
	Group          string // 业务线
	Model          string
	// Advance 为 true 时表示「确认当前阶段，继续下一阶段」。
	Advance bool
	// Skills 是本次执行额外启用的技能 ID；为空时沿用助手默认启用的技能。
	Skills []string
	// Images 是首轮随需求一起提交的图片（dataURL）。推进阶段时不重复带图，
	// 图片内容已经作为需求的一部分进入了首阶段产出文档。
	Images []string
	// WorkspaceID 是会话选中的分组（本地项目），用于收敛读写目录。
	WorkspaceID string
	// Permission 是权限档位：sandbox（默认，越界需确认）/ full（允许完整访问）。
	Permission string
}

// pipelineNonDeliverableCapabilities 是不产出交付文档的能力：
// general 是群聊的通用协作兜底，放进流水线只会产出无意义的 general.md。
var pipelineNonDeliverableCapabilities = map[string]bool{"general": true}

// BuildPipelineStages 按业务线的子能力目录派生阶段。
// 业务线未配置能力时，回落到一个「需求理解」单阶段，保证流水线可用。
func BuildPipelineStages(data Data, group string, agents []GroupAgent) []model.PipelineStage {
	team := data.Configs[group]
	capabilities := team.Capabilities
	if len(capabilities) == 0 {
		// 兜底：没有显式配置子能力时，用「需求理解」单阶段。
		capabilities = []model.AgentCapability{{ID: "requirement", Name: "需求理解"}}
	}
	// 每个能力归集负责的 Agent（同能力多个时按已有顺序取全部，主笔取第一个）。
	byCapability := map[string][]string{}
	for _, agent := range agents {
		if agent.Capability == "" {
			continue
		}
		byCapability[agent.Capability] = append(byCapability[agent.Capability], agent.ID)
	}
	stages := make([]model.PipelineStage, 0, len(capabilities))
	for _, capability := range capabilities {
		if pipelineNonDeliverableCapabilities[capability.ID] {
			continue
		}
		artifact := pipelineStageArtifact[capability.ID]
		if artifact == "" {
			artifact = capability.ID + ".md"
		}
		stages = append(stages, model.PipelineStage{
			ID:          capability.ID,
			Name:        capability.Name,
			Description: capability.Description,
			Artifact:    artifact,
			Agents:      byCapability[capability.ID],
			Status:      "pending",
		})
	}
	// 全被过滤掉时仍要给一条可用阶段，避免流水线无阶段可跑。
	if len(stages) == 0 {
		stages = append(stages, model.PipelineStage{
			ID: "requirement", Name: "需求理解", Artifact: "requirements.md",
			Agents: byCapability["requirement"], Status: "pending",
		})
	}
	return stages
}

// pipelineStageLead 返回阶段主笔 Agent；没有对应 Agent 时返回空串。
// 阶段没有 Agent 仍然可以跑（流水线本身只依赖模型），但不能用 Agents[0] 直接取，
// 否则「发布与交付」这类无人负责的阶段会越界 panic 并把 SSE 流打断。
func pipelineStageLead(stage model.PipelineStage) string {
	if len(stage.Agents) == 0 {
		return ""
	}
	return stage.Agents[0]
}

// pipelineStagePrompt 组装某个阶段的提示词。
// 关键点：上游阶段的产出文档全文放进上下文，保证「需求 → 方案 → 测试」逐层承接。
func pipelineStagePrompt(stage model.PipelineStage, requirement string, prior []model.PipelineStage) string {
	var b strings.Builder
	b.WriteString("你是「")
	b.WriteString(stage.Name)
	b.WriteString("」阶段的负责人。")
	if stage.Description != "" {
		b.WriteString("职责：")
		b.WriteString(stage.Description)
		b.WriteString("。")
	}
	b.WriteString("\n\n请直接输出 Markdown 文档，不要寒暄、不要问用户问题、不要输出与文档无关的内容。\n")

	if instruction := pipelineStageInstruction[stage.ID]; instruction != "" {
		b.WriteString("\n【产出要求】\n")
		b.WriteString(instruction)
		b.WriteString("\n")
	}
	b.WriteString("\n【原始需求】\n")
	b.WriteString(requirement)
	b.WriteString("\n")

	// 上游文档：只带已完成且有内容的阶段，避免把空阶段塞进上下文。
	var upstream []string
	for _, item := range prior {
		if item.Status != "completed" || strings.TrimSpace(item.Output) == "" {
			continue
		}
		upstream = append(upstream, "## "+item.Name+"（"+item.Artifact+"）\n"+strings.TrimSpace(item.Output))
	}
	if len(upstream) > 0 {
		b.WriteString("\n【上游阶段产出，必须以此为基础继续，不要重复或推翻已确认结论】\n")
		b.WriteString(strings.Join(upstream, "\n\n"))
		b.WriteString("\n")
	}
	b.WriteString("\n请输出完整的「")
	b.WriteString(stage.Artifact)
	b.WriteString("」内容：")
	return b.String()
}

// PipelineActive 返回该任务是否正在当前服务进程执行。
func (a *Service) PipelineActive(sessionID string) bool {
	_, active := a.activePipelines.Load(sessionID)
	return active
}

func (a *Service) RunPipeline(ctx context.Context, req PipelineRequest, emit GroupEmit) error {
	if emit == nil {
		emit = func(string, any) {}
	}
	data, err := a.Data()
	if err != nil {
		return err
	}
	group := strings.TrimSpace(req.Group)
	agents := a.GroupAgents(data, group, req.User)
	if len(agents) == 0 {
		return fmt.Errorf("业务线「%s」下还没有可用的 Agent，请先在「智能体」中创建", groupLabel(data, group))
	}

	modelName, available := a.ChatModelTarget(req.Model, data)
	if !available {
		return errors.New("没有可用的模型账号，请先在「AI 管理」配置账号接入")
	}
	project, err := a.SelectedChatProject(req.User, req.WorkspaceID)
	if err != nil {
		return err
	}
	if !req.Advance {
		// 每条新需求有自己的执行记录；只有继续处理才复用已有步骤。
		req.SessionID = ""
	}
	session, err := a.ensurePipelineSession(data, req, group, agents)
	if err != nil {
		return err
	}
	if session.ConversationID != "" {
		emit("conversation", a.reloadSession(session.ConversationID))
	}
	if _, running := a.activePipelines.LoadOrStore(session.ID, struct{}{}); running {
		return errors.New("此团队任务正在执行")
	}
	defer a.activePipelines.Delete(session.ID)
	if req.Advance {
		session = a.reloadSession(session.ID)
	}
	emit("session", session)
	emit("group", map[string]string{"id": group, "name": groupLabel(data, group)})
	if session.Pipeline == nil || len(session.Pipeline.Stages) == 0 {
		return errors.New("这个会话还没有可执行的步骤，请新建一个对话")
	}

	emit("model", map[string]string{"name": modelName})

	// 执行范围由服务端收敛后下发，前端传的档位只能收紧不能放宽。
	scope := ResolvePipelineScope(req, data, []model.LocalProject{project})
	emit("scope", map[string]any{
		"approvalMode": scope.ApprovalMode,
		"workspaceId":  scope.WorkspaceID,
		"writeRoot":    scope.WriteRoot,
		// requested 用于前端判断是否被降级，从而给出明确提示。
		"requested": normalizePermissionLabel(req.Permission),
	})

	requirement := strings.TrimSpace(req.Question)
	if requirement == "" {
		requirement = a.firstUserMessage(session.ID)
	}
	images := SanitizeImages(req.Images)
	// 只带图片不发文字也允许（截图需求：让模型自己从图里读出要做什么）。
	if requirement == "" && len(images) == 0 {
		return errors.New("请先描述你想完成什么")
	}

	// 图片上下文：视觉模型直接看图，纯文本模型先转文字。
	// 只在首轮准备：推进阶段时图片内容已经进入上游产出文档，不需要重复带图。
	var imageCtx ImageContext
	if len(images) > 0 {
		imageCtx = a.PrepareImages(ctx, data, modelName, images)
		if imageCtx.Bridged {
			emit("image_bridged", map[string]any{"count": len(images), "reason": imageCtx.Text})
		}
		if requirement == "" {
			requirement = "请根据用户提供的图片完成本次交付。"
		}
	}

	// 用户在输入框勾选的 Skills：每个阶段都带上，保证产出格式一致。
	skillPrompt := data.Assistant.SkillsTextByID(req.Skills)

	// 心跳协程与流式回调会并发写响应，emit 必须串行化。
	var emitMu sync.Mutex
	safeEmit := func(event string, value any) {
		emitMu.Lock()
		defer emitMu.Unlock()
		emit(event, value)
	}

	// 自主连续执行：一口气跑完全部待办环节，不再每一步都停下来等用户点确认。
	// 用户只关心「结果做完没有」，不该被中间环节打断。
	for {
		index := -1
		for i := range session.Pipeline.Stages {
			if session.Pipeline.Stages[i].Status == "pending" {
				index = i
				break
			}
		}
		if index < 0 {
			break
		}
		stage := session.Pipeline.Stages[index]

		if err := a.updatePipelineStage(session.ID, index, func(item *model.PipelineStage) {
			item.Status = "running"
			item.Error = ""
			item.Updated = time.Now().UTC()
		}, "running"); err != nil {
			return err
		}
		session = a.reloadSession(session.ID)
		safeEmit("pipeline", session.Pipeline)
		lead := pipelineStageLead(stage)
		safeEmit("agent_start", map[string]any{"id": lead, "name": stage.Name, "capability": stage.ID, "stage": stage.ID})

		prompt := pipelineStagePrompt(stage, requirement, session.Pipeline.Stages[:index])
		if skillPrompt != "" {
			prompt += "\n\n" + skillPrompt
		}
		// 把收敛后的执行边界写进提示词：模型知道能改哪里、哪些操作需要先确认。
		if boundary := scope.Prompt(); boundary != "" {
			prompt += "\n\n" + boundary
		}
		// 图片只挂在第一个阶段的用户消息上：后续阶段靠上游产出文档承接，
		// 重复带图会让每个阶段都重新「看」一遍，既慢又浪费上下文。
		userContent := any("请开始产出 " + stage.Artifact)
		if index == 0 && (len(imageCtx.Images) > 0 || imageCtx.Text != "") {
			userContent = imageCtx.UserContent("请开始产出 " + stage.Artifact)
		}
		messages := []map[string]any{
			{"role": "system", "content": prompt},
			{"role": "user", "content": userContent},
		}

		// 流式产出：模型边生成边把增量推给前端，长文档阶段也不会「一动不动」。
		// 还没出字时用 stage_wait 心跳告知「已等待 N 秒」，让用户知道没死。
		var live strings.Builder
		var liveBytes atomic.Int64
		stageStarted := time.Now()
		lastDelta := time.Time{}
		stopHeartbeat := make(chan struct{})
		var heartbeat sync.WaitGroup
		heartbeat.Add(1)
		go func() {
			defer heartbeat.Done()
			ticker := time.NewTicker(pipelineHeartbeat)
			defer ticker.Stop()
			for {
				select {
				case <-stopHeartbeat:
					return
				case <-ticker.C:
					// 已经出字就不再提示等待，交给增量渲染。
					if liveBytes.Load() > 0 {
						continue
					}
					safeEmit("stage_wait", map[string]any{
						"id": stage.ID, "name": stage.Name, "seconds": int(time.Since(stageStarted).Seconds()),
					})
				}
			}
		}()
		sentBytes := 0
		flushDelta := func() {
			if sentBytes == live.Len() {
				return
			}
			safeEmit("stage_delta", map[string]any{
				"id": stage.ID, "name": stage.Name, "delta": live.String()[sentBytes:], "size": live.Len(),
			})
			sentBytes = live.Len()
			lastDelta = time.Now()
		}
		output, callErr := a.groupModelReplyStream(ctx, modelName, messages, func(delta string) {
			live.WriteString(delta)
			liveBytes.Store(int64(live.Len()))
			if time.Since(lastDelta) >= pipelineDeltaInterval {
				flushDelta()
			}
		})
		close(stopHeartbeat)
		heartbeat.Wait()
		if ctx.Err() == nil {
			flushDelta()
		}
		if callErr != nil {
			// 用户停止 / 连接断开不该报成「模型调用失败」，单独标成「已中止」。
			status, message := "failed", callErr.Error()
			if errors.Is(callErr, ErrAICancelled) {
				status, message = "cancelled", ErrAICancelled.Error()
			}
			partial := strings.TrimSpace(live.String())
			_ = a.updatePipelineStage(session.ID, index, func(item *model.PipelineStage) {
				item.Status = status
				item.Error = message
				// 已经产出的部分保留下来，避免用户白等一场。
				if partial != "" {
					item.Output = partial
				}
				item.Updated = time.Now().UTC()
			}, status)
			session = a.reloadSession(session.ID)
			safeEmit("pipeline", session.Pipeline)
			safeEmit("agent_error", map[string]any{"id": lead, "name": stage.Name, "detail": message})
			safeEmit("done", map[string]any{"sessionId": session.ID, "error": true})
			return nil
		}
		output = strings.TrimSpace(output)
		if output == "" {
			output = "（模型未返回内容）"
		}

		// 单个环节完成，继续下一环节（循环开头会取下一个 pending）。
		if err := a.updatePipelineStage(session.ID, index, func(item *model.PipelineStage) {
			item.Status = "completed"
			item.Output = output
			item.Error = ""
			item.Updated = time.Now().UTC()
		}, "running"); err != nil {
			return err
		}
		session = a.reloadSession(session.ID)
		safeEmit("stage_done", map[string]any{
			"id": stage.ID, "name": stage.Name, "artifact": stage.Artifact, "size": len(output),
		})
		safeEmit("pipeline", session.Pipeline)

		// 上下文超时或客户端断开时停止，避免后台空转继续烧模型。
		if ctx.Err() != nil {
			return nil
		}
	}

	// 全部环节完成：状态收尾为 completed。
	_ = a.updatePipelineStage(session.ID, len(session.Pipeline.Stages)-1, func(*model.PipelineStage) {}, "completed")
	session = a.reloadSession(session.ID)
	safeEmit("pipeline", session.Pipeline)
	safeEmit("done", map[string]any{"sessionId": session.ID, "error": false})
	return nil
}

// ensurePipelineSession 首轮建会话（含阶段定义），后续复用并校验归属。
func (a *Service) ensurePipelineSession(data Data, req PipelineRequest, group string, agents []GroupAgent) (ChatSession, error) {
	if req.SessionID != "" {
		session := data.Sessions[req.SessionID]
		if session.ID == "" || session.Space != req.User.Space || session.OrgID != req.User.OrgID || (req.User.IsConsumer() && session.Owner != req.User.Name) {
			return ChatSession{}, errors.New("会话不存在或无权访问")
		}
		return session, nil
	}
	question := strings.TrimSpace(req.Question)
	images := SanitizeImages(req.Images)
	// 只带图片不发文字也允许：截图里就是要做的需求时，让模型自己读图。
	if question == "" && len(images) == 0 {
		return ChatSession{}, errors.New("请输入要交付的内容")
	}
	members := make([]string, 0, len(agents))
	for _, agent := range agents {
		members = append(members, agent.ID)
	}
	stages := BuildPipelineStages(data, group, agents)
	title := []rune(question)
	if len(title) == 0 {
		// 纯图片需求没有文字，用固定标题避免会话列表出现空标题。
		title = []rune("图片需求 · " + time.Now().Format("01-02 15:04"))
	}
	if len(title) > 24 {
		title = title[:24]
	}
	var result ChatSession
	err := a.Update(func(d *Data) error {
		now := time.Now().UTC()
		session := ChatSession{
			ID: "chat-" + id(), Owner: req.User.Name, Space: req.User.Space, OrgID: req.User.OrgID,
			Title: string(title), Kind: "group", Group: group, Members: members,
			Mode:     model.ChatModePipeline,
			Pipeline: &model.PipelineState{Stages: stages, Status: "running"},
			Created:  now, Updated: now,
		}
		if req.InConversation {
			conversation := d.Sessions[req.ConversationID]
			if req.ConversationID == "" {
				conversation = ChatSession{ID: "chat-" + id(), Owner: req.User.Name, Space: req.User.Space, OrgID: req.User.OrgID, Title: string(title), Group: group, Created: now}
			} else if conversation.ID == "" || conversation.ConversationID != "" || conversation.Space != req.User.Space || conversation.OrgID != req.User.OrgID || (req.User.IsConsumer() && conversation.Owner != req.User.Name) {
				return errors.New("会话不存在或无权访问")
			}
			conversation.Updated = now
			d.Sessions[conversation.ID] = conversation
			session.ConversationID = conversation.ID
		}
		d.Sessions[session.ID] = session
		d.Messages[session.ID] = []ChatMessage{{
			ID: id(), SessionID: session.ID, Role: "user", Content: question,
			Images: MarshalImages(images), At: time.Now().UTC(),
		}}
		result = session
		return nil
	})
	return result, err
}

// SavePipelineStageOutput 保存用户手工编辑后的阶段文档。
// 已完成的阶段允许改文档（改完作为下游输入），未开始的阶段不允许直接写。
func (a *Service) SavePipelineStageOutput(user User, sessionID, stageID, output string) (model.PipelineState, error) {
	output = strings.TrimSpace(output)
	if output == "" {
		return model.PipelineState{}, errors.New("文档内容不能为空")
	}
	var result model.PipelineState
	err := a.Update(func(d *Data) error {
		session, exists := d.Sessions[sessionID]
		if !exists || session.Pipeline == nil {
			return errors.New("会话不存在或已失效")
		}
		// 归属校验：只能改自己的会话，避免跨租户篡改。
		if session.Space != user.Space || session.OrgID != user.OrgID || session.Owner != user.Name {
			return errors.New("无权修改该会话")
		}
		index := -1
		for i := range session.Pipeline.Stages {
			if session.Pipeline.Stages[i].ID == stageID {
				index = i
				break
			}
		}
		if index < 0 {
			return errors.New("找不到这一步")
		}
		stage := &session.Pipeline.Stages[index]
		// 只有已完成的阶段可以改文档；未完成说明还没产出，编辑没有意义。
		if stage.Status != "completed" {
			return errors.New("这一步还没有结果，暂时不能修改")
		}
		stage.Output = output
		stage.Updated = time.Now().UTC()
		session.Pipeline.Updated = time.Now().UTC()
		session.Updated = time.Now().UTC()
		d.Sessions[sessionID] = session
		result = *session.Pipeline
		return nil
	})
	if err != nil {
		return model.PipelineState{}, err
	}
	return result, nil
}

// updatePipelineStage 更新指定阶段与整体状态（整体状态为空时不改）。
func (a *Service) updatePipelineStage(sessionID string, index int, mutate func(*model.PipelineStage), pipelineStatus string) error {
	return a.Update(func(d *Data) error {
		session, exists := d.Sessions[sessionID]
		if !exists || session.Pipeline == nil || index < 0 || index >= len(session.Pipeline.Stages) {
			return errors.New("找不到这一步")
		}
		stage := &session.Pipeline.Stages[index]
		previousStatus := stage.Status
		mutate(stage)
		if stage.Status != previousStatus {
			target := "tasks"
			if stage.ID == "requirement" && stage.Status == "completed" {
				target = "brief"
			}
			session.Pipeline.RecordTeamEvent(model.TeamEvent{
				At: stage.Updated, Actor: pipelineStageLead(*stage), Target: target,
				Action: stage.Status, Subject: stage.Name,
			})
		}
		if pipelineStatus != "" {
			session.Pipeline.Status = pipelineStatus
		}
		session.Pipeline.Updated = time.Now().UTC()
		session.Updated = time.Now().UTC()
		d.Sessions[sessionID] = session
		return nil
	})
}

// reloadSession 读取最新会话快照（用于把阶段状态推给前端）。
func (a *Service) reloadSession(sessionID string) ChatSession {
	data, err := a.Data()
	if err != nil {
		return ChatSession{}
	}
	return data.Sessions[sessionID]
}

// firstUserMessage 取会话里第一条用户消息，作为推进阶段的原始需求。
func (a *Service) firstUserMessage(sessionID string) string {
	data, err := a.Data()
	if err != nil {
		return ""
	}
	for _, message := range data.Messages[sessionID] {
		if message.Role == "user" && strings.TrimSpace(message.Content) != "" {
			return strings.TrimSpace(message.Content)
		}
	}
	return ""
}
