package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"openiter/internal/model"
)

// 群聊编排：把平台里配置的 Agent 作为群成员，用户发一条消息后每个成员依次回应，
// 上下文里带上前面成员的发言，形成截图里那种「七对一」接龙效果。
// 不引入新的存储结构，复用现有 ChatSession / ChatMessage，仅增加 kind 与 agent 字段。

type GroupEmit func(event string, data any)

type GroupChatRequest struct {
	SessionID    string
	User         User
	Question     string
	Model        string
	Scope        string
	ApprovalMode string
	Group        string // 业务线 ID；空串或 all 表示全部业务线
	// Skills 是本次提问额外启用的技能 ID；为空时沿用助手默认启用的技能。
	Skills []string
	// Images 是随消息发送的图片（dataURL）。模型支持视觉时直接进上下文，
	// 纯文本模型则先转成文字再喂给模型。
	Images []string
}

type GroupAgent struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Avatar     string `json:"avatar"`
	Group      string `json:"group,omitempty"`
	Capability string `json:"capability,omitempty"`
	Prompt     string `json:"-"`
}

// agentVisibleTo：C 端只看已发布公开 Agent，企业内按组织可见性收敛，平台管理者看全域。
func agentVisibleTo(config Config, user User) bool {
	if user.IsConsumer() {
		return model.CanSeeConsumerResource(config)
	}
	if user.IsPlatformAdmin() {
		return true
	}
	return user.CanSeeResource(config.OrgID)
}

// groupLabel 返回业务线展示名，供提示词、报错和群聊事件使用。
func groupLabel(data Data, group string) string {
	if group == "" || group == "all" {
		return "全部业务线"
	}
	if team := data.Configs[group]; strings.TrimSpace(team.Name) != "" {
		return team.Name
	}
	return model.AgentLineName(group)
}

// GroupAgents 返回指定业务线下当前用户可见的 Agent，作为群成员。
// 顺序即发言顺序：先按业务线子能力目录排序，再优先已发布 Agent，最后按 ID 稳定排序。
func (a *Service) GroupAgents(data Data, group string, user User) []GroupAgent {
	group = strings.TrimSpace(group)
	rankOf := map[string]int{}
	if team := data.Configs[group]; team.Kind == "agent-line" || team.Kind == "agent-team" {
		for index, capability := range team.Capabilities {
			rankOf[capability.ID] = index
		}
	}
	type candidate struct {
		agent     GroupAgent
		group     string
		rank      int
		published bool
	}
	items := make([]candidate, 0, len(data.Configs))
	for id, config := range data.Configs {
		if config.Kind != "agent" {
			continue
		}
		line := model.AgentGroup(config)
		if group != "" && group != "all" && line != group {
			continue
		}
		if !agentVisibleTo(config, user) {
			continue
		}
		capability := model.AgentCategory(config)
		rank, known := rankOf[capability]
		if !known {
			rank = len(rankOf) + 1
		}
		name := strings.TrimSpace(config.Name)
		if name == "" {
			name = id
		}
		items = append(items, candidate{
			agent:     GroupAgent{ID: id, Name: name, Avatar: config.Avatar, Group: line, Capability: capability, Prompt: config.Prompt},
			group:     line,
			rank:      rank,
			published: config.Version > 0,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].group != items[j].group {
			return items[i].group < items[j].group
		}
		if items[i].rank != items[j].rank {
			return items[i].rank < items[j].rank
		}
		if items[i].published != items[j].published {
			return items[i].published
		}
		return items[i].agent.ID < items[j].agent.ID
	})
	out := make([]GroupAgent, 0, len(items))
	for _, item := range items {
		out = append(out, item.agent)
	}
	return out
}

// EnsureGroupSession 复用已有群会话或新建；会话记住所属业务线与成员，避免切换业务线后串台。
func (a *Service) EnsureGroupSession(sessionID string, user User, title, group string, members []string) (ChatSession, error) {
	var result ChatSession
	err := a.Update(func(d *Data) error {
		if sessionID != "" {
			session := d.Sessions[sessionID]
			if session.ID != "" && session.Space == user.Space && session.OrgID == user.OrgID {
				if session.Group == "" {
					session.Group = group
				}
				if len(members) > 0 {
					session.Members = members
				}
				session.Updated = time.Now().UTC()
				d.Sessions[sessionID] = session
				result = session
				return nil
			}
		}
		chars := []rune(title)
		if len(chars) > 24 {
			title = string(chars[:24])
		}
		result = ChatSession{ID: "chat-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Title: title, Kind: "group", Group: group, Members: members, Created: time.Now().UTC(), Updated: time.Now().UTC()}
		d.Sessions[result.ID] = result
		return nil
	})
	return result, err
}

// groupModelReply 调用一次模型，取回纯文本回复。
func (a *Service) groupModelReply(ctx context.Context, model string, messages []map[string]any) (string, error) {
	payload := map[string]any{"model": model, "temperature": 0.7, "messages": messages}
	content, err := a.CallChatCompletions(ctx, model, payload)
	if err != nil {
		return "", err
	}
	return aiCompletionText(content)
}

// groupModelReplyStream 流式调用一次模型：边生成边回调增量文本，返回完整正文。
// 流水线用它把阶段文档的生成过程实时推给前端。
func (a *Service) groupModelReplyStream(ctx context.Context, model string, messages []map[string]any, onDelta func(string)) (string, error) {
	payload := map[string]any{"model": model, "temperature": 0.7, "messages": messages}
	return a.CallChatCompletionsStream(ctx, model, payload, AIUsageMeta{Source: "chat"}, onDelta)
}

// ChatGroup 执行一轮群聊：用户消息落库 → 每个 Agent 依次发言 → 逐个流式下发。
func (a *Service) ChatGroup(ctx context.Context, req GroupChatRequest, emit GroupEmit) error {
	if emit == nil {
		emit = func(string, any) {}
	}
	question := strings.TrimSpace(req.Question)
	images := SanitizeImages(req.Images)
	// 只带图片不发文字也允许发送（多模态看图说话），两者都没有才是无效请求。
	if question == "" && len(images) == 0 {
		return errors.New("请输入问题")
	}
	data, err := a.Data()
	if err != nil {
		return err
	}
	group := strings.TrimSpace(req.Group)
	// 会话一旦建立就绑定业务线：带旧会话请求时必须沿用，避免同一会话里混入其它业务线的 Agent。
	if req.SessionID != "" {
		if session := data.Sessions[req.SessionID]; session.ID != "" && session.Space == req.User.Space && session.OrgID == req.User.OrgID && session.Group != "" {
			if group != "" && group != "all" && group != session.Group {
				return fmt.Errorf("该会话已绑定业务线「%s」，请新建会话后再切换业务线", groupLabel(data, session.Group))
			}
			group = session.Group
		}
	}
	agents := a.GroupAgents(data, group, req.User)
	if len(agents) == 0 {
		return fmt.Errorf("业务线「%s」下还没有可用的 Agent，请先在「智能体」中创建", groupLabel(data, group))
	}
	members := make([]string, 0, len(agents))
	for _, agent := range agents {
		members = append(members, agent.ID)
	}
	session, err := a.EnsureGroupSession(req.SessionID, req.User, question, group, members)
	if err != nil {
		return err
	}
	emit("session", session)
	emit("group", map[string]string{"id": group, "name": groupLabel(data, group)})

	modelName, available := a.ChatModelTarget(req.Model, data)
	if !available {
		return errors.New("没有可用的模型账号，请先在「AI 管理」配置账号接入")
	}

	// 图片上下文：视觉模型直接看图，纯文本模型先转文字。
	// 必须在落库前算出来，这样历史消息里能带上 imageText，重放时模型也能看到图片内容。
	imageCtx := a.PrepareImages(ctx, data, modelName, images)
	if imageCtx.Bridged {
		emit("image_bridged", map[string]any{"count": len(images), "reason": imageCtx.Text})
	}
	if err := a.AppendMessage(session.ID, ChatMessage{
		ID: id(), SessionID: session.ID, Role: "user",
		Content: question, Images: MarshalImages(imageCtx.Images), ImageText: imageCtx.Text,
		At: time.Now().UTC(),
	}); err != nil {
		return err
	}
	emit("model", map[string]string{"name": modelName})

	// 讨论范围：前端选择的「全部 / 工作流 / 环境 / 运行」作为背景写进每位成员的提示词，
	// 与单助手对话保持同一套作用域口径，避免下拉框只是装饰。
	scope, err := model.ResolveChatScope(data, req.User.Space, req.Scope)
	if err != nil {
		return err
	}
	emit("scope", scope)
	scopePrompt := strings.TrimSpace(scope.Prompt())
	// 用户在输入框里勾选的 Skills：只对本次发言生效，追加在系统提示词末尾。
	if skills := data.Assistant.SkillsTextByID(req.Skills); skills != "" {
		if scopePrompt != "" {
			scopePrompt += "\n\n"
		}
		scopePrompt += skills
	}

	replies := make([]string, 0, len(agents))
	teamName := groupLabel(data, group)
	for _, agent := range agents {
		// 群成员发言同样过 k8s 口径的审批闸门：红线拒绝、副作用工具需人工确认。
		if risk, reason := AssessToolCall("group_agent_speak", map[string]any{"agent": agent.ID}); risk == "critical" {
			emit("agent_error", map[string]any{"id": agent.ID, "name": agent.Name, "detail": reason})
			continue
		}
		emit("agent_start", map[string]any{"id": agent.ID, "name": agent.Name, "group": agent.Group, "capability": agent.Capability})
		prompt := strings.TrimSpace(agent.Prompt)
		if prompt == "" {
			role := teamName
			if agent.Capability != "" {
				role = teamName + " · " + agent.Capability
			}
			prompt = fmt.Sprintf("你是「%s」业务线的协作群成员「%s」，负责 %s。请用一句简短、口语化的中文回应，不要长篇大论，不要重复别人已说过的话。", teamName, agent.Name, role)
		}
		if scopePrompt != "" {
			prompt += "\n\n" + scopePrompt
		}
		// 用户消息用 UserContent：视觉模型走多模态数组，纯文本模型把读图结果拼进正文。
		// 图片只挂在用户消息上（不重复给每个成员），避免多张图把上下文放大 N 倍。
		userContent := imageCtx.UserContent(question)
		if strings.TrimSpace(question) == "" && imageCtx.Text == "" && len(imageCtx.Images) == 0 {
			userContent = "请看这张图片。"
		}
		messages := []map[string]any{
			{"role": "system", "content": prompt},
			{"role": "user", "content": userContent},
		}
		if len(replies) > 0 {
			messages = append(messages, map[string]any{"role": "system", "content": "群里其他成员已回复：\n" + strings.Join(replies, "\n")})
		}
		answer, err := a.groupModelReply(ctx, modelName, messages)
		if err != nil {
			emit("agent_error", map[string]any{"id": agent.ID, "name": agent.Name, "detail": err.Error()})
			continue
		}
		if answer == "" {
			answer = "收到。"
		}
		replies = append(replies, agent.Name+"："+answer)
		message := ChatMessage{ID: id(), SessionID: session.ID, Role: "assistant", Agent: agent.ID, Content: answer, At: time.Now().UTC()}
		if err := a.AppendMessage(session.ID, message); err != nil {
			return err
		}
		emit("agent_answer", map[string]any{"id": agent.ID, "name": agent.Name, "avatar": agent.Avatar, "capability": agent.Capability, "content": answer, "at": message.At})
	}
	emit("done", map[string]any{"sessionId": session.ID, "error": false})
	return nil
}
