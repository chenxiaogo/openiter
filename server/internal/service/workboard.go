package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"openiter/internal/model"
)

// 工作看板服务：Issue 指派给 Agent 后自动领取、执行、评论，产出进评审门禁。
// 复用 ChatSession 承载对话与执行记录，因此看板与「AI 助手」看到的是同一份上下文。

var ErrWorkIssueNotFound = errors.New("任务不存在")

// WorkIssueInput 是新建 / 编辑 Issue 的入参。
// defaultWorkGroup 是任务的默认业务线，与前端 agentTeams 中研发交付的 id 一致。
const defaultWorkGroup = "delivery"

type WorkIssueInput struct {
	Title         string   `json:"title"`
	Body          string   `json:"body"`
	Acceptance    *string  `json:"acceptance"`
	State         string   `json:"state"`
	Priority      string   `json:"priority"`
	Assignee      string   `json:"assignee"`
	AgentIDs      []string `json:"agentIds"`
	ExecutionMode string   `json:"executionMode"`
	ProfileID     string   `json:"profileId"`
	WorkflowID    string   `json:"workflowId"`
	Environment   string   `json:"environment"`
	WorkspaceID   string   `json:"workspaceId"`
	ProjectID     string   `json:"projectId"`
	SessionID     string   `json:"sessionId"`
	Labels        []string `json:"labels"`
	// ExecutorID 是本机 CLI 选择，与工作流顺序无关。
	ExecutorID     string            `json:"executorId"`
	PrimaryAgentID string            `json:"primaryAgentId"`
	AgentBindings  map[string]string `json:"agentBindings"`
	// Group 归属业务线：与 Agent.Config.Group 同口径。新建时为空则默认 delivery，
	// 编辑时传空表示保留原值（避免改其它字段误清空业务线）。
	Group string `json:"group"`
	// SquadID 关联小队：建 Issue 时即可指派给某支小队，后续由 leader 路由到具体 Agent。
	// 非空才覆盖；显式清空时传 clearSquad=true，避免编辑其它字段误清绑定。
	SquadID    string `json:"squadId"`
	ClearSquad bool   `json:"clearSquad,omitempty"`
	// BlockedBy 阻塞关系：这些前置任务全部完成后本任务才允许派发。
	// 空切片不清空已有阻塞（与 SquadID 同语义），显式管理走编辑接口。
	BlockedBy []string `json:"blockedBy"`
}

// bumpWorkSkillUses 累计 Playbook 复用次数，让高频经验在注入时优先排前。
func (a *Service) bumpWorkSkillUses(ids []string) {
	if len(ids) == 0 {
		return
	}
	_ = a.Update(func(data *Data) error {
		for _, key := range ids {
			skill, exists := data.WorkSkills[key]
			if !exists {
				continue
			}
			skill.Uses++
			data.WorkSkills[key] = skill
		}
		return nil
	})
}

func workIssueVisible(issue model.WorkIssue, user model.User) bool {
	if issue.Space != user.Space || issue.OrgID != user.OrgID {
		return false
	}
	// C 端用户只能看到自己创建的任务。
	return !user.IsConsumer() || issue.Owner == user.Name
}

type WorkReviewHistoryItem struct {
	ID         string    `json:"id"`
	IssueID    string    `json:"issueId"`
	IssueTitle string    `json:"issueTitle"`
	Decision   string    `json:"decision"`
	Reviewer   string    `json:"reviewer"`
	Note       string    `json:"note,omitempty"`
	At         time.Time `json:"at"`
}

// WorkReviewHistory 返回当前用户可见任务的评审历史，并兼容迁移前的评审评论。
func (a *Service) WorkReviewHistory(user model.User) ([]WorkReviewHistoryItem, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	items := make([]WorkReviewHistoryItem, 0, len(data.WorkReviewEvents))
	for _, event := range data.WorkReviewEvents {
		issue, exists := data.WorkIssues[event.IssueID]
		if !exists || !workIssueVisible(issue, user) {
			continue
		}
		items = append(items, WorkReviewHistoryItem{ID: event.ID, IssueID: issue.ID, IssueTitle: issue.Title, Decision: event.Decision, Reviewer: event.Reviewer, Note: event.Note, At: event.At})
	}
	for _, comment := range data.WorkComments {
		issue, exists := data.WorkIssues[comment.IssueID]
		if !exists || !workIssueVisible(issue, user) || comment.Role != "human" {
			continue
		}
		content := strings.TrimSpace(comment.Content)
		decision := ""
		for _, prefix := range []struct{ text, value string }{{"评审通过", "approved"}, {"评审未通过", "rejected"}, {"需求澄清", "clarified"}} {
			if strings.HasPrefix(content, prefix.text) {
				decision = prefix.value
				break
			}
		}
		if decision == "" {
			continue
		}
		duplicate := false
		for _, item := range items {
			if item.IssueID == issue.ID && item.At.Equal(comment.At) {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		note := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(content, "评审通过"), "评审未通过"), "需求澄清"))
		note = strings.TrimSpace(strings.TrimPrefix(note, "："))
		items = append(items, WorkReviewHistoryItem{ID: comment.ID, IssueID: issue.ID, IssueTitle: issue.Title, Decision: decision, Reviewer: comment.Author, Note: note, At: comment.At})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].At.After(items[j].At) })
	return items, nil
}

// WorkIssues 返回当前用户可见的 Issue，按更新时间倒序。
func (a *Service) WorkIssues(user model.User) ([]model.WorkIssue, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]model.WorkIssue, 0, len(data.WorkIssues))
	for _, issue := range data.WorkIssues {
		if workIssueVisible(issue, user) {
			list = append(list, issue)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Updated.After(list[j].Updated) })
	return list, nil
}

// WorkIssue 读取单个 Issue，并附带评论时间线。
func (a *Service) WorkIssue(user model.User, key string) (model.WorkIssue, []model.WorkComment, error) {
	data, err := a.Data()
	if err != nil {
		return model.WorkIssue{}, nil, err
	}
	issue, exists := data.WorkIssues[key]
	if !exists || !workIssueVisible(issue, user) {
		return model.WorkIssue{}, nil, ErrWorkIssueNotFound
	}
	comments := make([]model.WorkComment, 0, 8)
	for _, comment := range data.WorkComments {
		if comment.IssueID == key {
			comments = append(comments, comment)
		}
	}
	sort.Slice(comments, func(i, j int) bool { return comments[i].At.Before(comments[j].At) })
	return issue, comments, nil
}

// SaveWorkIssue 新建或更新 Issue。状态变更会同步维护评审与收件箱。
func (a *Service) SaveWorkIssue(user model.User, key string, in WorkIssueInput) (model.WorkIssue, error) {
	return a.saveWorkIssue(user, key, in, false)
}

// SaveWorkIssueExecution 更新派发设置，任务内容与当前状态由原记录保留。
func (a *Service) SaveWorkIssueExecution(user model.User, key string, in WorkIssueInput) (model.WorkIssue, error) {
	if strings.TrimSpace(in.ExecutionMode) == "" {
		return model.WorkIssue{}, errors.New("请选择任务执行方式")
	}
	return a.saveWorkIssue(user, key, in, true)
}

func (a *Service) saveWorkIssue(user model.User, key string, in WorkIssueInput, executionOnly bool) (model.WorkIssue, error) {
	in.Title = strings.TrimSpace(in.Title)
	if !executionOnly && (in.Title == "" || len([]rune(in.Title)) > 120) {
		return model.WorkIssue{}, errors.New("请填写 1-120 字的任务标题")
	}
	if !executionOnly && in.State != "" && !slices.Contains(model.WorkIssueStates, in.State) {
		return model.WorkIssue{}, errors.New("任务状态无效")
	}
	var result model.WorkIssue
	err := a.Update(func(data *Data) error {
		now := time.Now().UTC()
		executionMode := strings.TrimSpace(in.ExecutionMode)
		assignee := strings.TrimSpace(in.Assignee)
		profileID := strings.TrimSpace(in.ProfileID)
		workflowID := strings.TrimSpace(in.WorkflowID)
		environment := strings.TrimSpace(in.Environment)
		selectedAgentIDs := make([]string, 0, len(in.AgentIDs))
		if in.AgentIDs != nil {
			seen := make(map[string]bool, len(in.AgentIDs))
			for _, rawID := range in.AgentIDs {
				agentID := strings.TrimSpace(rawID)
				if agentID == "" || seen[agentID] {
					continue
				}
				agent, ok := data.Configs[agentID]
				if !ok || agent.Kind != "agent" {
					return fmt.Errorf("Agent「%s」不存在", agentID)
				}
				if agent.OrgID != "" && agent.OrgID != user.OrgID {
					return errors.New("无权使用其他组织的 Agent")
				}
				seen[agentID] = true
				selectedAgentIDs = append(selectedAgentIDs, agentID)
			}
		}
		if executionMode == "" {
			assigned := data.Configs[assignee]
			if len(selectedAgentIDs) > 0 || (in.AgentIDs == nil && assigned.Kind == "agent") {
				executionMode = "agent"
			} else {
				executionMode = "custom"
			}
		}
		if executionMode != "agent" && len(selectedAgentIDs) > 0 {
			return errors.New("当前执行方式不能指定主执行 Agent")
		}
		if !slices.Contains([]string{"agent", "custom", "workflow"}, executionMode) {
			return errors.New("任务执行方式无效")
		}
		switch executionMode {
		case "agent":
			if len(selectedAgentIDs) == 0 {
				agent, ok := data.Configs[assignee]
				if !ok || agent.Kind != "agent" {
					return errors.New("请选择有效 Agent")
				}
				if agent.OrgID != "" && agent.OrgID != user.OrgID {
					return errors.New("无权使用其他组织的 Agent")
				}
				selectedAgentIDs = append(selectedAgentIDs, assignee)
			}
			assignee = selectedAgentIDs[0]
			profileID = ""
		case "custom":
			if config, ok := data.Configs[assignee]; ok && config.Kind == "agent" {
				return errors.New("自定义执行器不能填写 Agent ID")
			}
			if profileID != "" {
				profile, ok := data.Configs[profileID]
				if !ok || profile.Kind != "framework" || !profile.CLIProfile {
					return errors.New("CLI 能力模板不存在")
				}
				if profile.OrgID != "" && profile.OrgID != user.OrgID {
					return errors.New("无权使用其他组织的 CLI 能力模板")
				}
			}
		case "workflow":
			assignee, profileID = "", ""
			selectedAgentIDs = nil
		}
		if workflowID == "" {
			if executionMode == "workflow" {
				return errors.New("工作流模式需要选择工作流和运行环境")
			}
			environment = ""
		} else {
			flow, ok := data.Workflows[workflowID]
			if !ok || data.Configs[environment].Kind != "environment" {
				return errors.New("请选择有效的工作流和运行环境")
			}
			if err := model.ValidateNodes(flow.Nodes, data.Configs); err != nil {
				return err
			}
		}
		issue, exists := data.WorkIssues[key]
		if key != "" && (!exists || !workIssueVisible(issue, user)) {
			return ErrWorkIssueNotFound
		}
		if !exists {
			issue = model.WorkIssue{ID: "issue-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, State: model.IssueBacklog, Group: defaultWorkGroup, Created: now}
		}
		if executionOnly {
			if !exists || issue.Triage || issue.State == model.IssueRunning || issue.State == model.IssueDone {
				return errors.New("当前任务不可更改执行设置")
			}
			for _, run := range data.Runs {
				if run.WorkIssueID == key && (run.Status == "running" || run.Status == "waiting" || run.Status == model.RunWaitingForIssueReview) {
					return errors.New("任务已有未结束的关联工作流")
				}
			}
			issue.Assignee, issue.AgentIDs = assignee, selectedAgentIDs
			issue.ExecutionMode, issue.ProfileID = executionMode, profileID
			issue.WorkflowID, issue.Environment, issue.WorkspaceID = workflowID, environment, in.WorkspaceID
			issue.ExecutorID, issue.PrimaryAgentID, issue.AgentBindings = strings.TrimSpace(in.ExecutorID), strings.TrimSpace(in.PrimaryAgentID), in.AgentBindings
			issue.Updated = now
			data.WorkIssues[key] = issue
			result = issue
			return nil
		}
		if in.SessionID != "" {
			session, sessionExists := data.Sessions[in.SessionID]
			if !sessionExists || session.Owner != user.Name || session.Space != user.Space || session.OrgID != user.OrgID || session.ConversationID != "" {
				return errors.New("只能将自己的主会话关联到看板任务")
			}
			if session.WorkIssueID != "" && session.WorkIssueID != issue.ID {
				return errors.New("该会话已关联其他看板任务")
			}
			issue.SessionID = session.ID
			session.WorkIssueID = issue.ID
			session.Updated = now
			data.Sessions[session.ID] = session
		}
		issue.Title, issue.Body = in.Title, strings.TrimSpace(in.Body)
		if in.Acceptance != nil {
			issue.Acceptance = strings.TrimSpace(*in.Acceptance)
		}
		issue.Priority, issue.Assignee = in.Priority, assignee
		issue.AgentIDs = selectedAgentIDs
		issue.ExecutionMode, issue.ProfileID = executionMode, profileID
		issue.WorkflowID, issue.Environment = workflowID, environment
		issue.WorkspaceID, issue.ProjectID = in.WorkspaceID, in.ProjectID
		// 建单时就保存 CLI 与 Agent 分工，详情里再次执行可直接沿用，不必重新配置。
		issue.ExecutorID = strings.TrimSpace(in.ExecutorID)
		issue.PrimaryAgentID = strings.TrimSpace(in.PrimaryAgentID)
		issue.AgentBindings = in.AgentBindings
		issue.Labels = in.Labels
		// 业务线：新建已带默认值；编辑时非空才覆盖，防止改其它字段误清空归属。
		if strings.TrimSpace(in.Group) != "" {
			issue.Group = strings.TrimSpace(in.Group)
		}
		if issue.Group == "" {
			issue.Group = defaultWorkGroup
		}
		// 阻塞关系：仅在传入非空时覆盖（防误清）；引用自身或不存在的自旋链在派发闸门处兜底。
		if len(in.BlockedBy) > 0 {
			issue.BlockedBy = in.BlockedBy
		}
		// 关联小队：非空覆盖；只有显式 clearSquad 才清空，避免编辑其它字段误清绑定。
		if in.ClearSquad {
			issue.SquadID = ""
		} else if in.SquadID != "" {
			issue.SquadID = in.SquadID
		}
		if in.State != "" {
			issue.State = in.State
		}
		// 指派了执行器但还停在待规划，自动进入待领取。
		if issue.Assignee != "" && issue.State == model.IssueBacklog {
			issue.State = model.IssueTodo
		}
		issue.Updated = now
		data.WorkIssues[issue.ID] = issue
		result = issue
		return nil
	})
	return result, err
}

// MoveWorkIssue 在看板上拖动 / 点选改变状态；进入评审时给负责人发一条收件箱通知。
func (a *Service) MoveWorkIssue(user model.User, key, state string) (model.WorkIssue, error) {
	if !slices.Contains(model.WorkIssueStates, state) {
		return model.WorkIssue{}, errors.New("任务状态无效")
	}
	var result model.WorkIssue
	err := a.Update(func(data *Data) error {
		issue, exists := data.WorkIssues[key]
		if !exists || !workIssueVisible(issue, user) {
			return ErrWorkIssueNotFound
		}
		issue.State, issue.Updated = state, time.Now().UTC()
		if state != model.IssueReview {
			issue.Review, issue.ReviewBy = "", ""
		}
		data.WorkIssues[key] = issue
		if state == model.IssueReview {
			a.pushWorkInbox(data, issue, "review", "等待评审："+issue.Title, "Agent 已产出结果，确认后即可关闭任务。")
		}
		result = issue
		return nil
	})
	if err == nil && result.State == model.IssueReview {
		go a.NotifyWorkEvent(result, "review", result.Title, "任务已进入评审，请确认结果。")
	}
	return result, err
}

// WorkReviewChanges 描述评审的驳回方式：reject=按原需求重做，clarify=修正需求后重做。
// 需求字段用指针语义：nil 表示不改，空串表示清空。
type WorkReviewChanges struct {
	Kind       string // reject（默认） / clarify
	Title      *string
	Body       *string
	Acceptance *string
}

// ReviewWorkIssue 是评审门禁：通过则关闭；驳回（reject）退回待领取按原需求重做；
// 需求澄清（clarify）则在修正需求后退回待领取，Agent 按新规格重做。
// 通过时同步解除阻塞关系：依赖本任务的后继任务自动唤醒并派发。
func (a *Service) ReviewWorkIssue(user model.User, key string, approved bool, note string, changes ...WorkReviewChanges) (model.WorkIssue, error) {
	var result model.WorkIssue
	var woken, readyRuns []string
	err := a.Update(func(data *Data) error {
		issue, exists := data.WorkIssues[key]
		if !exists || !workIssueVisible(issue, user) {
			return ErrWorkIssueNotFound
		}
		if approved && issue.State != model.IssueReview {
			for _, run := range data.Runs {
				if run.WorkIssueID == key && run.Status == model.RunWaitingForIssueReview {
					return errors.New("任务必须先进入待评审，才能通过评审并启动关联工作流")
				}
			}
		}
		now := time.Now().UTC()
		issue.ReviewBy, issue.Updated = user.Name, now
		update := WorkReviewChanges{}
		if len(changes) > 0 {
			update = changes[0]
		}
		clarify := !approved && update.Kind == "clarify"
		changed := []string{}
		if !approved {
			if update.Title != nil && strings.TrimSpace(*update.Title) != "" && strings.TrimSpace(*update.Title) != issue.Title {
				issue.Title = strings.TrimSpace(*update.Title)
				changed = append(changed, "标题")
			}
			if update.Body != nil && *update.Body != issue.Body {
				issue.Body = *update.Body
				changed = append(changed, "需求描述")
			}
			if update.Acceptance != nil && *update.Acceptance != issue.Acceptance {
				issue.Acceptance = *update.Acceptance
				changed = append(changed, "验收标准")
			}
		}
		if approved {
			issue.Review, issue.State = "approved", model.IssueDone
		} else if clarify {
			issue.Review, issue.State = "clarified", model.IssueTodo
		} else {
			// 驳回 = 需求不做了：任务关闭，并关闭等它评审的工作流运行。
			issue.Review, issue.State = "rejected", model.IssueCancelled
			cancelIssueWorkflowRuns(data, issue)
		}
		data.WorkIssues[key] = issue
		eventNote := strings.TrimSpace(note)
		if len(changed) > 0 {
			eventNote = strings.TrimSpace(eventNote + " · 需求已修改：" + strings.Join(changed, "、"))
		}
		eventID := "review-" + id()
		data.WorkReviewEvents[eventID] = model.WorkReviewEvent{ID: eventID, IssueID: key, Decision: issue.Review, Reviewer: user.Name, Note: eventNote, At: now}
		if approved {
			woken = a.wakeUnblockedIssues(data, key)
			readyRuns = releaseIssueWorkflowRuns(data, issue)
			if len(readyRuns) > 0 {
				issue.State = model.IssueRunning
				issue.Updated = now
				data.WorkIssues[key] = issue
			}
		}
		content := reviewNote(approved, eventNote)
		if clarify {
			content = "需求澄清"
			if strings.TrimSpace(note) != "" {
				content += "：" + strings.TrimSpace(note)
			}
			if len(changed) > 0 {
				content += "；需求已修改：" + strings.Join(changed, "、")
			}
		}
		if approved && len(readyRuns) > 0 {
			content = "评审通过，关联工作流已启动；工作流完成后将再次进入评审。"
			if strings.TrimSpace(note) != "" {
				content += " 评审意见：" + strings.TrimSpace(note)
			}
		}
		commentID := "comment-" + id()
		data.WorkComments[commentID] = model.WorkComment{ID: commentID, IssueID: key, Author: user.Name, Role: "human", Content: content, At: now}
		result = issue
		return nil
	})
	if err == nil {
		for _, runID := range readyRuns {
			go a.Advance(runID)
		}
	}
	if err == nil && approved && len(woken) > 0 {
		// 事务外自动派发被解除阻塞的任务；失败只留收件箱提醒，不影响评审结果。
		go func(user model.User, ids []string) {
			ctx, cancel := context.WithTimeout(a.Shutdown, 30*time.Second)
			defer cancel()
			for _, id := range ids {
				if _, dispatchErr := a.DispatchWorkIssue(ctx, user, id); dispatchErr != nil {
					_ = a.Update(func(data *Data) error {
						a.pushWorkInbox(data, data.WorkIssues[id], "failed", "自动派发失败："+data.WorkIssues[id].Title, dispatchErr.Error())
						return nil
					})
				}
			}
		}(user, woken)
	}
	return result, err
}

func reviewNote(approved bool, note string) string {
	note = strings.TrimSpace(note)
	if approved {
		if note == "" {
			return "评审通过，任务关闭。"
		}
		return "评审通过：" + note
	}
	if note == "" {
		return "评审未通过，需求不再执行，任务已关闭。"
	}
	return "评审未通过，需求不再执行：" + note
}

// AddWorkComment 追加评论：人类与 Agent 共用一条时间线。
// 评论唤醒（对齐 Multica comment-steering）：任务已完成/已关闭时，
// 新的人类评论自动把任务带回待领取并重新派发执行，无需手动重开。
func (a *Service) AddWorkComment(user model.User, key, author, role, content string) (model.WorkComment, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return model.WorkComment{}, errors.New("评论内容不能为空")
	}
	var result model.WorkComment
	err := a.Update(func(data *Data) error {
		issue, exists := data.WorkIssues[key]
		if !exists || !workIssueVisible(issue, user) {
			return ErrWorkIssueNotFound
		}
		now := time.Now().UTC()
		result = model.WorkComment{ID: "comment-" + id(), IssueID: key, Author: author, Role: role, Content: content, At: now}
		data.WorkComments[result.ID] = result
		issue.Updated = now
		// 评论唤醒：仅人类评论触发，done 状态的任务重新打开并清掉评审结论。
		if role == "human" && issue.State == model.IssueDone {
			issue.State, issue.Review, issue.ReviewBy = model.IssueTodo, "", ""
		}
		data.WorkIssues[key] = issue
		return nil
	})
	if err != nil {
		return result, err
	}
	// 事务外检查：done 任务被评论唤醒后自动重新派发给原执行器。
	if issue, _, lookErr := a.WorkIssue(user, key); lookErr == nil && issue.State == model.IssueTodo && issue.Assignee != "" {
		go func() {
			ctx, cancel := context.WithTimeout(a.Shutdown, 10*time.Second)
			defer cancel()
			if _, dispatchErr := a.DispatchWorkIssue(ctx, user, key); dispatchErr == nil {
				_, _ = a.AddWorkComment(user, key, "系统", "system", "收到新评论，已自动唤醒任务并重新派发执行。")
			}
		}()
	}
	return result, nil
}

// cancelIssueWorkflowRuns 关闭因该任务而停在评审门禁的工作流运行，避免任务已不做、运行却一直挂着等审批。
func cancelIssueWorkflowRuns(data *Data, issue model.WorkIssue) {
	for id, run := range data.Runs {
		if run.Status != model.RunWaitingForIssueReview || run.WorkIssueID != issue.ID || run.Space != issue.Space || run.OrgID != issue.OrgID {
			continue
		}
		run.Status = "rejected"
		run.Record("", "关联看板任务评审驳回，需求不再执行，运行已关闭")
		data.Runs[id] = run
	}
}

func releaseIssueWorkflowRuns(data *Data, issue model.WorkIssue) []string {
	var ready []string
	for id, run := range data.Runs {
		if run.Status != model.RunWaitingForIssueReview || run.WorkIssueID != issue.ID || run.Space != issue.Space || run.OrgID != issue.OrgID {
			continue
		}
		run.Status = "running"
		run.Record("", "关联看板任务评审通过，开始执行工作流")
		data.Runs[id] = run
		ready = append(ready, id)
	}
	return ready
}

func workflowRunArtifactContent(run model.Run) string {
	var content strings.Builder
	fmt.Fprintf(&content, "# %s\n\n- 运行：%s\n- 环境：%s\n- 状态：%s\n", run.Intent.Title, run.ID, run.Environment, run.Status)
	for _, step := range run.Steps {
		if step.Output == "" && step.Error == "" && len(step.Files) == 0 {
			continue
		}
		fmt.Fprintf(&content, "\n## %s · %s\n", step.Name, step.Status)
		if step.Output != "" {
			content.WriteString(step.Output)
			content.WriteByte('\n')
		}
		if step.Error != "" {
			content.WriteString("错误：")
			content.WriteString(step.Error)
			content.WriteByte('\n')
		}
		if len(step.Files) > 0 {
			content.WriteString("产物文件：")
			content.WriteString(strings.Join(step.Files, ", "))
			content.WriteByte('\n')
		}
	}
	return truncate(content.String(), 120000)
}

// SyncWorkIssueWorkflowRun 把关联工作流的终态、步骤输出和产物回写到看板任务与 Orca。
func (a *Service) SyncWorkIssueWorkflowRun(run model.Run) {
	if run.WorkIssueID == "" || !slices.Contains([]string{"completed", "failed", "rejected"}, run.Status) {
		return
	}
	_ = a.Update(func(data *Data) error {
		a.syncWorkIssueWorkflowRun(data, run)
		return nil
	})
}

func (a *Service) syncWorkIssueWorkflowRun(data *Data, run model.Run) {
	if run.WorkIssueID == "" || !slices.Contains([]string{"completed", "failed", "rejected"}, run.Status) {
		return
	}
	issue, exists := data.WorkIssues[run.WorkIssueID]
	if !exists || issue.Space != run.Space || issue.OrgID != run.OrgID {
		return
	}
	artifactContent := workflowRunArtifactContent(run)
	now := time.Now().UTC()
	alreadySynced := false
	for _, log := range data.WorkRunLog {
		if log.WorkflowRunID == run.ID && slices.Contains([]string{"completed", "failed", "rejected"}, log.Status) {
			alreadySynced = true
			break
		}
	}
	if !alreadySynced {
		content := "关联工作流「" + run.Workflow + "」运行 " + run.Status + "。"
		if run.Status == "completed" {
			issue.State, issue.Review, issue.ReviewBy, issue.Error = model.IssueReview, "", "", ""
			content += "工作流产出已进入任务评审。"
			a.pushWorkInbox(data, issue, "review", "工作流待评审："+issue.Title, "关联工作流已完成，请查看步骤输出与 Orca 产物后评审任务。")
		} else {
			issue.State, issue.Review, issue.ReviewBy, issue.Error = model.IssueTodo, "", "", ""
			for _, step := range run.Steps {
				if step.Status == "failed" || step.Status == "rejected" {
					issue.Error = step.Error
					break
				}
			}
			if issue.Error == "" {
				issue.Error = "关联工作流运行状态：" + run.Status
			}
			content += "任务已退回待领取：" + issue.Error
			a.pushWorkInbox(data, issue, "failed", "工作流失败："+issue.Title, issue.Error)
		}
		issue.Updated = now
		data.WorkIssues[issue.ID] = issue
		commentID := "comment-" + id()
		data.WorkComments[commentID] = model.WorkComment{ID: commentID, IssueID: issue.ID, WorkflowRunID: run.ID, Author: run.Workflow, Role: "agent", Content: content, At: now}
		logID := "log-" + id()
		data.WorkRunLog[logID] = model.WorkRunLog{ID: logID, IssueID: issue.ID, WorkflowRunID: run.ID, Executor: run.Workflow, Kind: "workflow", Name: run.Status, Detail: issue.Error, Status: run.Status, At: now}
	}
	if artifactContent != "" {
		if data.WorkArtifacts == nil {
			data.WorkArtifacts = map[string]model.WorkArtifact{}
		}
		key := "artifact-workflow-" + run.ID
		created := now
		if old, ok := data.WorkArtifacts[key]; ok {
			created = old.Created
		}
		data.WorkArtifacts[key] = model.WorkArtifact{ID: key, IssueID: issue.ID, WorkflowRunID: run.ID, Name: "工作流产物：" + run.Intent.Title, ContentType: "text/markdown", Content: artifactContent, Size: len(artifactContent), Owner: run.Owner, Space: run.Space, OrgID: run.OrgID, Created: created, Updated: now}
	}
}

// resolveIssueAssignment 解析任务执行器；Agent 只提供执行器配置和能力来源，不注入 Prompt / Model。
const defaultIssueRoleInstruction = "请按任务描述和验收标准完成交付。若任务涉及缺陷修复，先确认复现条件、根因和影响范围。涉及代码或运行配置的改动按本轮设置验证；仅修改文档时，核对文档与项目实际配置即可，无需运行项目自动化测试。最终回复请列出交付内容、已验证的结果和剩余问题。"

func issueAgentIDs(issue model.WorkIssue, data *Data) []string {
	if len(issue.AgentIDs) > 0 {
		return issue.AgentIDs
	}
	if config, ok := data.Configs[issue.Assignee]; ok && config.Kind == "agent" {
		return []string{issue.Assignee}
	}
	return nil
}

func resolveIssueAssignment(data *Data, assignee string, selected ...[]string) (executor, modelName, instruction string) {
	executor, instruction = assignee, defaultIssueRoleInstruction
	agentIDs := []string(nil)
	if len(selected) > 0 {
		agentIDs = selected[0]
	}
	if len(agentIDs) == 0 {
		if config, ok := data.Configs[assignee]; ok && config.Kind == "agent" {
			agentIDs = []string{assignee}
		}
	}
	if len(agentIDs) == 0 {
		return
	}
	if config, ok := data.Configs[agentIDs[0]]; ok && config.Kind == "agent" {
		executor = config.Executor
	}
	return
}

// DispatchWorkIssue 把 Issue 交给指派执行器：建会话、起执行、把状态推进到运行中。
// 没有指派执行器时退回平台助手，由前端走普通对话。
// 可选传入本次执行用的 CLI：Agent 仍提供 Skills 与 MCP，实际执行换成本机 CLI。
func (a *Service) DispatchWorkIssue(ctx context.Context, user model.User, key string, executorOverride ...string) (model.WorkIssue, error) {
	issue, _, err := a.WorkIssue(user, key)
	if err != nil {
		return model.WorkIssue{}, err
	}
	if issue.State == model.IssueReview {
		return model.WorkIssue{}, errors.New("任务待评审，请先处理评审")
	}
	if issue.State == model.IssueDone || issue.State == model.IssueCancelled {
		return model.WorkIssue{}, errors.New("任务已关闭，请先重新打开")
	}
	if issue.Assignee == "" {
		return model.WorkIssue{}, errors.New("请先给任务指派执行器")
	}
	// 阻塞关系强制检查：依赖未完成时不允许派发，防止上下游乱序执行。
	// 手动派发、评论唤醒、调度器与子任务批量派发共用这一道闸。
	if len(issue.BlockedBy) > 0 {
		data, dataErr := a.Data()
		if dataErr != nil {
			return model.WorkIssue{}, dataErr
		}
		var blockers []string
		for _, blockerID := range issue.BlockedBy {
			blocker, exists := data.WorkIssues[blockerID]
			if !exists || blocker.State != model.IssueDone {
				blockers = append(blockers, blocker.Title)
			}
		}
		if len(blockers) > 0 {
			return model.WorkIssue{}, fmt.Errorf("任务被 %d 个未完成的前置任务阻塞：%s", len(blockers), strings.Join(blockers, "、"))
		}
	}
	// Agent 只提供 Skills/MCP 能力；本次选定的 CLI 优先，否则用首个 Agent 的执行器。
	executor, modelName, roleInstruction := issue.Assignee, "", defaultIssueRoleInstruction
	if data, dataErr := a.Data(); dataErr == nil {
		executor, modelName, roleInstruction = resolveIssueAssignment(&data, issue.Assignee, issueAgentIDs(issue, &data))
		if len(executorOverride) > 0 {
			if chosen := strings.TrimSpace(executorOverride[0]); chosen != "" {
				if !ValidCLISelection(&data, chosen) {
					return model.WorkIssue{}, errors.New("所选 CLI 不可用，请重新选择")
				}
				executor, modelName = normalizeChatExecutorID(chosen), ""
			}
		}
	}
	question := roleInstruction + "\n\n任务：" + issue.Title
	if body := strings.TrimSpace(issue.Body); body != "" {
		question += "\n\n" + body
	}
	if acceptance := strings.TrimSpace(issue.Acceptance); acceptance != "" {
		question += "\n\n【验收标准】\n" + acceptance
	}
	if data, dataErr := a.Data(); dataErr == nil {
		comments := make([]model.WorkComment, 0, 12)
		for _, comment := range data.WorkComments {
			if comment.IssueID == issue.ID && comment.Role == "human" {
				comments = append(comments, comment)
			}
		}
		sort.Slice(comments, func(i, j int) bool { return comments[i].At.Before(comments[j].At) })
		if len(comments) > 20 {
			comments = comments[len(comments)-20:]
		}
		if len(comments) > 0 {
			question += "\n\n【用户补充与 Orca 评审批注】以下意见需纳入本次修复："
			for _, comment := range comments {
				question += "\n- " + comment.Content
			}
		}
	}
	// Design Mode 上下文：任务下抓取过的页面元素随任务注入，执行器能直接对着选择器与样式改。
	elements, _ := a.WorkElements(user, key)
	if elementPrompt := ElementPrompt(elements); elementPrompt != "" {
		question += "\n\n" + elementPrompt
	}
	_, err = a.startChatExecution(ctx, user, ChatExecutionRequest{
		SessionID: issue.SessionID, Executor: executor, Model: modelName,
		WorkspaceID: issue.WorkspaceID, Question: question,
	}, key)
	if err != nil {
		return model.WorkIssue{}, err
	}
	result, _, err := a.WorkIssue(user, key)
	return result, err
}

// SyncConversationalWorkIssueExecution 是「让助手接手」这类对话式执行结束后的看板联动。
//
// 这类执行没有正式派发的 ExecutionID 锚点（startChatExecution 只设置 session.WorkIssueID），
// 所以 SyncWorkIssueExecution 按 ExecutionID 匹配不到它，任务状态会一直停在原处。
// 这里按会话绑定的 Issue 回写状态，并把最新状态回传到本次执行的回复消息上，
// 让用户在对话里就能看到任务到了哪一步，不用切回看板确认。
//
// 返回新状态；未处理时返回空串。
func (a *Service) SyncConversationalWorkIssueExecution(execution model.ChatExecution, output, issueID string) string {
	if strings.TrimSpace(issueID) == "" {
		return ""
	}
	var state string
	_ = a.Update(func(data *Data) error {
		issue, exists := data.WorkIssues[issueID]
		if !exists {
			return nil
		}
		// 正式派发由 SyncWorkIssueExecution 处理，这里跳过避免重复流转。
		if issue.ExecutionID == execution.ID {
			return nil
		}
		// 只处理确实是对话式绑定到本会话的任务，且未关闭。
		session, hasSession := data.Sessions[execution.SessionID]
		if !hasSession || session.WorkIssueID != issueID || issue.State == model.IssueDone {
			return nil
		}
		now := time.Now().UTC()
		switch execution.Status {
		case "completed":
			// 已是待评审就不再重复发通知/评论，只回传状态。
			if issue.State != model.IssueReview {
				issue.State = model.IssueReview
				issue.Updated = now
				data.WorkIssues[issueID] = issue
				a.pushWorkInbox(data, issue, "review", "等待评审："+issue.Title, "助手已完成执行，确认结果后关闭任务。")
				comment := strings.TrimSpace(output)
				if comment != "" {
					data.WorkComments["comment-"+id()] = model.WorkComment{ID: "comment-" + id(), IssueID: issueID, Author: execution.Executor, Role: "agent", Content: comment, At: now}
				}
				go a.NotifyWorkEvent(issue, "review", issue.Title, "助手已完成执行，等待人工评审。")
			}
			state = model.IssueReview
		case "failed", "cancelled":
			issue.Error = execution.Error
			issue.State = model.IssueTodo
			issue.Updated = now
			data.WorkIssues[issueID] = issue
			a.pushWorkInbox(data, issue, "failed", "执行失败："+issue.Title, issue.Error)
			state = model.IssueTodo
			go a.NotifyWorkEvent(issue, "failed", issue.Title, issue.Error)
		default:
			return nil
		}
		data.WorkRunLog["log-"+id()] = model.WorkRunLog{ID: "log-" + id(), IssueID: issueID, ExecutionID: execution.ID, Executor: execution.Executor, Kind: "status", Name: execution.Status, Detail: execution.Error, At: now}
		// 回传最新状态到对话：贴在本次执行的 assistant 回复消息上（消息已由 finishChatExecution
		// 落库），用户不用切回看板就能看到任务到了哪一步。
		replyID := model.ChatExecutionReplyID(execution.ID)
		for i := range data.Messages[session.ID] {
			if data.Messages[session.ID][i].ID == replyID {
				data.Messages[session.ID][i].WorkIssueID = issueID
				data.Messages[session.ID][i].WorkIssueState = state
				break
			}
		}
		// 任务进入待评审后检查屏障：同 stage 全部完成才唤醒父任务。
		if state == model.IssueReview {
			a.WakeParentIfReady(data, issue)
		}
		return nil
	})
	return state
}

// SyncWorkIssueExecution 在执行结束时把结果回写到 Issue：成功进评审，失败带原因退回。
func (a *Service) SyncWorkIssueExecution(execution model.ChatExecution, output string) {
	_ = a.Update(func(data *Data) error {
		for key, issue := range data.WorkIssues {
			if issue.ExecutionID != execution.ID {
				continue
			}
			now := time.Now().UTC()
			issue.Updated = now
			switch execution.Status {
			case "completed":
				issue.State = model.IssueReview
				a.pushWorkInbox(data, issue, "review", "等待评审："+issue.Title, "Agent 已完成执行，确认结果后关闭任务。")
			case "failed", "cancelled":
				issue.Error = execution.Error
				// 失败自动退回待领取；超过重试上限后停在待领取并说明原因，不再无限重试。
				issue.State = model.IssueTodo
				limit := issue.MaxAttempts
				if limit <= 0 {
					limit = 2
				}
				if issue.Attempts >= limit {
					issue.Error = execution.Error + "（已达自动重试上限，请检查后手动重试）"
				}
				a.pushWorkInbox(data, issue, "failed", "执行失败："+issue.Title, issue.Error)
			}
			// 可回放执行日志：状态变化与结果都留痕。
			data.WorkRunLog["log-"+id()] = model.WorkRunLog{ID: "log-" + id(), IssueID: key, ExecutionID: execution.ID, Executor: execution.Executor, Kind: "status", Name: execution.Status, Detail: execution.Error, At: now}
			// 把这次 Agent 执行登记成一条运行记录：效能看板与报告归档都读 Runs，
			// 过去派发任务只写 ChatExecution，导致日常任务跟这两块完全无关。
			// 固定 ID 保证同一执行重复回写只留一条，重试则更新 attempts 与结果。
			if execution.Status == "completed" || execution.Status == "failed" || execution.Status == "cancelled" {
				runStatus := "completed"
				if execution.Status != "completed" {
					runStatus = "failed"
				}
				attempts := issue.Attempts
				if attempts < 1 {
					attempts = 1
				}
				agentID := issue.Assignee
				if _, ok := data.Configs[agentID]; !ok {
					agentID = execution.Executor
				}
				agentName := data.Configs[agentID].Name
				if agentName == "" {
					agentName = agentID
				}
				steps := []model.Step{{
					Node:     model.Node{ID: "agent", Name: agentName, Kind: "agent", Agent: agentID, Group: issue.Group},
					Status:   runStatus,
					Attempts: attempts,
					Started:  execution.Started,
					Finished: execution.Finished,
				}}
				if execution.TestStatus == "passed" || execution.TestStatus == "failed" {
					testStep := model.Step{
						Node:     model.Node{ID: "post-test", Name: "自动化测试", Kind: "post-test"},
						Status:   "completed",
						Attempts: 1,
						Started:  execution.Finished,
						Finished: execution.Finished,
					}
					if execution.TestStatus == "failed" {
						testStep.Status = "failed"
					}
					steps = append(steps, testStep)
				}
				if data.Runs == nil {
					data.Runs = map[string]model.Run{}
				}
				runID := "run-exec-" + execution.ID
				mode := "live"
				if a.Demo {
					mode = "demo"
				}
				run := model.Run{
					ID: runID, Workflow: "agent-execution", Owner: issue.Owner,
					Space: issue.Space, OrgID: issue.OrgID, Environment: "dev",
					WorkIssueID: key, Group: issue.Group,
					Intent:  model.Intent{Title: issue.Title, Description: issue.Body, Priority: issue.Priority, Acceptance: issue.Acceptance},
					Status:  runStatus,
					Mode:    mode,
					Steps:   steps,
					Created: execution.Started,
					Updated: now,
				}
				if existing, ok := data.Runs[runID]; ok {
					run.Created = existing.Created
					run.Decisions = existing.Decisions
				}
				data.Runs[runID] = run
				callID := runID + "|agent"
				data.AgentCalls[callID] = model.AgentCall{
					ID: callID, IssueID: key, RunID: runID, SessionID: execution.SessionID,
					StepID: "agent", Callee: agentID, CallType: "work_issue", Status: runStatus,
					Started: execution.Started, Finished: execution.Finished,
					Input: truncate(issue.Title+"\n"+issue.Body, 1200), Output: truncate(output, 1200), Error: execution.Error,
				}
			}
			data.WorkIssues[key] = issue
			// 子任务完成时检查屏障：同 stage 全部完成才唤醒父任务。
			if issue.State == model.IssueDone || issue.State == model.IssueReview {
				a.WakeParentIfReady(data, issue)
			}
			comment := strings.TrimSpace(output)
			if comment != "" {
				data.WorkComments["comment-"+id()] = model.WorkComment{ID: "comment-" + id(), IssueID: key, Author: execution.Executor, Role: "agent", Content: comment, At: now}
			}
			// 融合 Orca Artifacts：执行成功且产出足够长（>=200 字）时自动存为任务产物，
			// 评审人可在详情页直接预览/分享，不用手工复制评论正文。
			if execution.Status == "completed" && len(comment) >= 200 {
				artifact := model.WorkArtifact{
					ID: "artifact-" + id(), IssueID: key, ExecutionID: execution.ID,
					Name: "产出：" + issue.Title, ContentType: "text/markdown",
					Content: comment, Size: len(comment), Owner: issue.Owner,
					Space: issue.Space, OrgID: issue.OrgID, Created: now, Updated: now,
				}
				if data.WorkArtifacts == nil {
					data.WorkArtifacts = map[string]model.WorkArtifact{}
				}
				data.WorkArtifacts[artifact.ID] = artifact
			}
			// 事务外发 IM 通知（评审/失败）。
			go func(issue model.WorkIssue, status string) {
				if status == "completed" {
					a.NotifyWorkEvent(issue, "review", issue.Title, "Agent 已完成执行，等待人工评审。")
				} else {
					a.NotifyWorkEvent(issue, "failed", issue.Title, issue.Error)
				}
			}(issue, execution.Status)
			return nil
		}
		return nil
	})
}

// pushWorkInbox 在 Update 事务内追加一条收件箱通知，按 Issue 去重避免刷屏。
func (a *Service) pushWorkInbox(data *Data, issue model.WorkIssue, kind, title, detail string) {
	for key, item := range data.WorkInbox {
		if item.IssueID == issue.ID && item.Kind == kind && !item.Read {
			item.Title, item.Detail, item.At = title, detail, time.Now().UTC()
			data.WorkInbox[key] = item
			return
		}
	}
	item := model.WorkInboxItem{ID: "inbox-" + id(), Kind: kind, IssueID: issue.ID, Title: title, Detail: detail, Owner: issue.Owner, Space: issue.Space, OrgID: issue.OrgID, At: time.Now().UTC()}
	data.WorkInbox[item.ID] = item
}

// wakeUnblockedIssues 在事务内找出因某任务完成而被解除阻塞的待领取任务：
// 从它们的 BlockedBy 里移除已完成者；不再被任何人阻塞时推送收件箱提醒。
// 返回被解除阻塞的任务 ID 列表，供事务外自动派发。
func (a *Service) wakeUnblockedIssues(data *Data, doneID string) []string {
	woken := make([]string, 0, 2)
	for key, issue := range data.WorkIssues {
		if issue.State != model.IssueTodo || !SlicesContains(issue.BlockedBy, doneID) {
			continue
		}
		remaining := make([]string, 0, len(issue.BlockedBy))
		for _, blockerID := range issue.BlockedBy {
			blocker, exists := data.WorkIssues[blockerID]
			if exists && blocker.State != model.IssueDone {
				remaining = append(remaining, blockerID)
			}
		}
		issue.BlockedBy = remaining
		issue.Updated = time.Now().UTC()
		if len(remaining) == 0 {
			a.pushWorkInbox(data, issue, "blocked", "阻塞已解除："+issue.Title, "前置任务已完成，可以派发执行。")
			woken = append(woken, key)
		}
		data.WorkIssues[key] = issue
	}
	return woken
}

// WorkInbox 返回未读优先的收件箱列表。
func (a *Service) WorkInbox(user model.User) ([]model.WorkInboxItem, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]model.WorkInboxItem, 0, len(data.WorkInbox))
	for _, item := range data.WorkInbox {
		if item.Space == user.Space && item.OrgID == user.OrgID && (!user.IsConsumer() || item.Owner == user.Name) {
			list = append(list, item)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Read != list[j].Read {
			return !list[i].Read
		}
		return list[i].At.After(list[j].At)
	})
	if len(list) > 50 {
		list = list[:50]
	}
	return list, nil
}

// ReadWorkInbox 把通知标记为已读；传空 ID 表示全部已读。
func (a *Service) ReadWorkInbox(user model.User, key string) error {
	return a.Update(func(data *Data) error {
		for id, item := range data.WorkInbox {
			if item.Space != user.Space || item.OrgID != user.OrgID {
				continue
			}
			if key != "" && id != key {
				continue
			}
			item.Read = true
			data.WorkInbox[id] = item
		}
		return nil
	})
}

// WorkSkills 返回可见的 Playbook。
func (a *Service) WorkSkills(user model.User) ([]model.WorkSkill, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]model.WorkSkill, 0, len(data.WorkSkills))
	for _, skill := range data.WorkSkills {
		// 平台管理者创建的资源 OrgID 可能为空（全局可见），按「空 = 不限定组织」处理。
		// Space 同理：内置示例种子的 Space 为空串，表示「对所有空间可见」，
		// 否则写死某个空间名时只有那个空间的用户能看到示例。
		if (skill.Space == "" || skill.Space == user.Space) && (skill.OrgID == "" || skill.OrgID == user.OrgID) {
			list = append(list, skill)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Updated.After(list[j].Updated) })
	return list, nil
}

// SaveWorkSkill 新建或更新 Playbook；支持从 Issue 一键沉淀。
func (a *Service) SaveWorkSkill(user model.User, key string, skill model.WorkSkill) (model.WorkSkill, error) {
	skill.Name = strings.TrimSpace(skill.Name)
	if skill.Name == "" || strings.TrimSpace(skill.Content) == "" {
		return model.WorkSkill{}, errors.New("请填写 Playbook 名称与内容")
	}
	var result model.WorkSkill
	err := a.Update(func(data *Data) error {
		now := time.Now().UTC()
		current, exists := data.WorkSkills[key]
		if key != "" && !exists {
			return errors.New("Playbook 不存在")
		}
		if !exists {
			current = model.WorkSkill{ID: "skill-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Created: now}
		}
		current.Name, current.Description, current.Content = skill.Name, skill.Description, skill.Content
		current.Tags, current.SourceIssue, current.Updated = skill.Tags, skill.SourceIssue, now
		data.WorkSkills[current.ID] = current
		result = current
		return nil
	})
	return result, err
}

// DeleteWorkIssue 删除看板任务及其附属记录。正在运行的任务不允许删除，
// 避免执行链路继续写入已删除的任务；会话只解除绑定，保留用户对话历史。
func (a *Service) DeleteWorkIssue(user model.User, key string) error {
	return a.Update(func(data *Data) error {
		issue, exists := data.WorkIssues[key]
		if !exists || !workIssueVisible(issue, user) {
			return ErrWorkIssueNotFound
		}
		for _, run := range data.Runs {
			if run.WorkIssueID != key {
				continue
			}
			if run.Status == "running" || run.Status == "waiting" || run.Status == model.RunWaitingForIssueReview {
				return errors.New("任务仍有未结束的执行，请先停止后再删除")
			}
		}
		if session, ok := data.Sessions[issue.SessionID]; ok {
			for _, execution := range data.ChatExecutions {
				if execution.SessionID == session.ID && execution.Status == "running" {
					return errors.New("任务正在执行中，请先停止后再删除")
				}
			}
		}
		for id, worktree := range data.WorkWorktrees {
			if worktree.IssueID == key {
				if worktree.Status == "running" {
					return errors.New("任务仍有正在执行的并行方案")
				}
				delete(data.WorkWorktrees, id)
			}
		}
		for id, item := range data.WorkComments {
			if item.IssueID == key {
				delete(data.WorkComments, id)
			}
		}
		for id, item := range data.WorkInbox {
			if item.IssueID == key {
				delete(data.WorkInbox, id)
			}
		}
		for id, item := range data.WorkReviewEvents {
			if item.IssueID == key {
				delete(data.WorkReviewEvents, id)
			}
		}
		for id, item := range data.WorkRunLog {
			if item.IssueID == key {
				delete(data.WorkRunLog, id)
			}
		}
		for id, item := range data.AgentCalls {
			if item.IssueID == key {
				delete(data.AgentCalls, id)
			}
		}
		for id, item := range data.WorkArtifacts {
			if item.IssueID == key {
				delete(data.WorkArtifacts, id)
			}
		}
		for id, item := range data.WorkElements {
			if item.IssueID == key {
				delete(data.WorkElements, id)
			}
		}
		for id, item := range data.WorkLayouts {
			if item.IssueID == key {
				delete(data.WorkLayouts, id)
			}
		}
		for id, item := range data.WorkReviewComments {
			if item.IssueID == key {
				delete(data.WorkReviewComments, id)
			}
		}
		for id, item := range data.WorkAutomationRuns {
			if item.IssueID == key {
				delete(data.WorkAutomationRuns, id)
			}
		}
		for id, run := range data.Runs {
			if run.WorkIssueID == key {
				delete(data.Runs, id)
			}
		}
		for id, session := range data.Sessions {
			if session.WorkIssueID == key {
				session.WorkIssueID = ""
				data.Sessions[id] = session
			}
		}
		for id, messages := range data.Messages {
			for i := range messages {
				if messages[i].WorkIssueID == key {
					messages[i].WorkIssueID = ""
				}
			}
			data.Messages[id] = messages
		}
		for dedupe, issueID := range data.WorkIssueDedupe {
			if issueID == key {
				delete(data.WorkIssueDedupe, dedupe)
			}
		}
		for id, skill := range data.WorkSkills {
			if skill.SourceIssue == key {
				skill.SourceIssue = ""
				data.WorkSkills[id] = skill
			}
		}
		for otherID, other := range data.WorkIssues {
			if otherID == key {
				continue
			}
			blocked := make([]string, 0, len(other.BlockedBy))
			for _, blocker := range other.BlockedBy {
				if blocker != key {
					blocked = append(blocked, blocker)
				}
			}
			if len(blocked) != len(other.BlockedBy) {
				other.BlockedBy = blocked
				data.WorkIssues[otherID] = other
			}
		}
		delete(data.WorkIssues, key)
		return nil
	})
}

func (a *Service) DeleteWorkSkill(user model.User, key string) error {
	return a.Update(func(data *Data) error {
		skill, exists := data.WorkSkills[key]
		if !exists || skill.Space != user.Space || skill.OrgID != user.OrgID {
			return errors.New("Playbook 不存在")
		}
		delete(data.WorkSkills, key)
		return nil
	})
}

// WorkAutopilots 返回定时任务列表。
func (a *Service) WorkAutopilots(user model.User) ([]model.WorkAutopilot, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]model.WorkAutopilot, 0, len(data.WorkAutopilots))
	for _, job := range data.WorkAutopilots {
		// Space 为空表示内置示例（对所有空间可见），与 WorkSkills 同口径。
		// OrgID 也要按「空 = 不限定组织」放行，否则示例只有平台管理者的空 OrgID 能看到，
		// 客户租户登录后定时任务页依旧是空的。
		if (job.Space == "" || job.Space == user.Space) && (job.OrgID == "" || job.OrgID == user.OrgID) {
			list = append(list, job)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Updated.After(list[j].Updated) })
	return list, nil
}

// SaveWorkAutopilot 保存定时任务，并算出下一次触发时间。
func (a *Service) SaveWorkAutopilot(user model.User, key string, job model.WorkAutopilot) (model.WorkAutopilot, error) {
	job.Name, job.Prompt = strings.TrimSpace(job.Name), strings.TrimSpace(job.Prompt)
	if job.Name == "" || job.Prompt == "" {
		return model.WorkAutopilot{}, errors.New("请填写定时任务名称与指令")
	}
	if _, err := parseCron(job.Schedule); err != nil {
		return model.WorkAutopilot{}, err
	}
	var result model.WorkAutopilot
	err := a.Update(func(data *Data) error {
		now := time.Now().UTC()
		current, exists := data.WorkAutopilots[key]
		if key != "" && !exists {
			return errors.New("定时任务不存在")
		}
		if !exists {
			current = model.WorkAutopilot{ID: "auto-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Created: now}
		}
		current.Name, current.Prompt, current.Schedule = job.Name, job.Prompt, job.Schedule
		current.Assignee, current.WorkspaceID, current.ProjectID, current.Enabled = job.Assignee, job.WorkspaceID, job.ProjectID, job.Enabled
		current.NextRun, current.Updated = nextCronTime(job.Schedule, now), now
		data.WorkAutopilots[current.ID] = current
		result = current
		return nil
	})
	return result, err
}

func (a *Service) DeleteWorkAutopilot(user model.User, key string) error {
	return a.Update(func(data *Data) error {
		job, exists := data.WorkAutopilots[key]
		if !exists || job.Space != user.Space || job.OrgID != user.OrgID {
			return errors.New("定时任务不存在")
		}
		delete(data.WorkAutopilots, key)
		return nil
	})
}

// RunDueAutopilots 由后台 ticker 调用：到点的定时任务生成一个 Issue 并交给执行器。
func (a *Service) RunDueAutopilots(ctx context.Context) {
	data, err := a.Data()
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, job := range data.WorkAutopilots {
		if !job.Enabled || job.NextRun == "" {
			continue
		}
		next, err := time.Parse(time.RFC3339, job.NextRun)
		if err != nil || next.After(now) {
			continue
		}
		owner := model.User{Name: job.Owner, Space: job.Space, OrgID: job.OrgID, Role: "member"}
		issue, err := a.SaveWorkIssue(owner, "", WorkIssueInput{
			Title: job.Name, Body: job.Prompt, Assignee: job.Assignee,
			WorkspaceID: job.WorkspaceID, ProjectID: job.ProjectID, Labels: []string{"autopilot", job.ID},
		})
		if err != nil {
			continue
		}
		// 调度失败也要留痕：写进评论与收件箱，而不是静默跳过。
		if job.Assignee != "" {
			if _, err := a.DispatchWorkIssue(ctx, owner, issue.ID); err != nil {
				_, _ = a.AddWorkComment(owner, issue.ID, "调度器", "system", "派发失败："+err.Error())
				_ = a.Update(func(data *Data) error {
					a.pushWorkInbox(data, issue, "failed", "定时任务派发失败："+job.Name, err.Error())
					return nil
				})
			}
		}
		_ = a.Update(func(data *Data) error {
			current := data.WorkAutopilots[job.ID]
			current.LastRun, current.NextRun = now.Format(time.RFC3339), nextCronTime(job.Schedule, now)
			current.Runs++
			data.WorkAutopilots[job.ID] = current
			return nil
		})
	}
}

// WorkUsage 按执行器汇总运行次数、耗时与成本，用于「谁干了多少活」。
func (a *Service) WorkUsage(user model.User) ([]model.WorkUsage, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	buckets := map[string]*model.WorkUsage{}
	issues := map[string]int{}
	usageByExec := map[string]float64{}
	for _, log := range data.AIUsage {
		usageByExec[log.Detail] += log.Cost
	}
	for _, issue := range data.WorkIssues {
		if issue.Assignee != "" && workIssueVisible(issue, user) {
			issues[issue.Assignee]++
		}
	}
	for _, execution := range data.ChatExecutions {
		session, exists := data.Sessions[execution.SessionID]
		if !exists || session.Space != user.Space || session.OrgID != user.OrgID {
			continue
		}
		bucket, ok := buckets[execution.Executor]
		if !ok {
			bucket = &model.WorkUsage{Assignee: execution.Executor}
			buckets[execution.Executor] = bucket
		}
		bucket.Runs++
		switch execution.Status {
		case "completed":
			bucket.Completed++
		case "failed", "cancelled":
			bucket.Failed++
		}
		// 优先用执行结束时间算耗时；老记录没有结束时间时退回会话更新时间。
		end := execution.Finished
		if end.IsZero() {
			end = session.Updated
		}
		if !execution.Started.IsZero() && end.After(execution.Started) {
			bucket.Seconds += end.Sub(execution.Started).Seconds()
		}
		bucket.Cost += usageByExec[execution.ID]
	}
	list := make([]model.WorkUsage, 0, len(buckets))
	for name, bucket := range buckets {
		bucket.Issues = issues[name]
		if bucket.Cost == 0 {
			bucket.Cost = workCost(bucket.Seconds)
		}
		list = append(list, *bucket)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Runs > list[j].Runs })
	return list, nil
}

// WorkSquadUsage 按小队汇总任务数、运行次数与成本（对齐规格「按 Squad 统计成本」）。
func (a *Service) WorkSquadUsage(user model.User) ([]model.WorkSquadUsage, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	sessionExecs := map[string][]model.ChatExecution{}
	for _, execution := range data.ChatExecutions {
		sessionExecs[execution.SessionID] = append(sessionExecs[execution.SessionID], execution)
	}
	usageByExec := map[string]float64{}
	for _, log := range data.AIUsage {
		usageByExec[log.Detail] += log.Cost
	}
	buckets := map[string]*model.WorkSquadUsage{}
	for _, squad := range data.WorkSquads {
		if squad.Space != user.Space || (squad.OrgID != "" && squad.OrgID != user.OrgID) {
			continue
		}
		buckets[squad.ID] = &model.WorkSquadUsage{SquadID: squad.ID, SquadName: squad.Name}
	}
	for _, issue := range data.WorkIssues {
		if issue.SquadID == "" || !workIssueVisible(issue, user) {
			continue
		}
		bucket, ok := buckets[issue.SquadID]
		if !ok {
			continue
		}
		bucket.Issues++
		for _, execution := range sessionExecs[issue.SessionID] {
			bucket.Runs++
			switch execution.Status {
			case "completed":
				bucket.Completed++
			case "failed", "cancelled":
				bucket.Failed++
			}
			end := execution.Finished
			if end.IsZero() {
				end = time.Now().UTC()
			}
			if !execution.Started.IsZero() && end.After(execution.Started) {
				bucket.Seconds += end.Sub(execution.Started).Seconds()
			}
			bucket.Cost += usageByExec[execution.ID]
		}
	}
	list := make([]model.WorkSquadUsage, 0, len(buckets))
	for _, bucket := range buckets {
		if bucket.Cost == 0 {
			bucket.Cost = workCost(bucket.Seconds)
		}
		list = append(list, *bucket)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Runs > list[j].Runs })
	return list, nil
}

// WorkSkillPrompt 把当前空间里与该执行器相关的 Playbook 拼成提示词片段。
// 只带名称、场景和内容，不暴露归属人；返回用到的 ID 以便累计复用次数。
func (a *Service) WorkSkillPrompt(user model.User, assignee string) (string, []string) {
	data, err := a.Data()
	if err != nil {
		return "", nil
	}
	skills := make([]model.WorkSkill, 0, 4)
	for _, skill := range data.WorkSkills {
		if skill.Space != user.Space || (skill.OrgID != "" && skill.OrgID != user.OrgID) {
			continue
		}
		// 标签里写执行器 ID 表示只给该 Agent 用；没有标签则全体共享。
		if len(skill.Tags) != 0 && !slices.Contains(skill.Tags, assignee) && !slices.Contains(skill.Tags, "all") {
			continue
		}
		skills = append(skills, skill)
	}
	if len(skills) == 0 {
		return "", nil
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Uses > skills[j].Uses })
	if len(skills) > 5 {
		skills = skills[:5]
	}
	var b strings.Builder
	b.WriteString("【团队 Playbook】以下是团队沉淀的复用经验，执行时优先遵循：\n")
	used := make([]string, 0, len(skills))
	for index, skill := range skills {
		fmt.Fprintf(&b, "\n%d. %s", index+1, skill.Name)
		if skill.Description != "" {
			fmt.Fprintf(&b, "（%s）", skill.Description)
		}
		b.WriteString("\n")
		b.WriteString(strings.TrimSpace(skill.Content))
		b.WriteString("\n")
		used = append(used, skill.ID)
	}
	return b.String(), used
}

// parseCron 只支持标准 5 段 cron：分 时 日 月 周，字段支持 * / 数字 / 逗号列表。
func parseCron(spec string) ([5][]int, error) {
	var fields [5][]int
	parts := strings.Fields(spec)
	if len(parts) != 5 {
		return fields, fmt.Errorf("cron 需要 5 段：分 时 日 月 周")
	}
	bounds := [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}
	for index, part := range parts {
		values, err := parseCronField(part, bounds[index][0], bounds[index][1])
		if err != nil {
			return fields, fmt.Errorf("cron 第 %d 段无效：%w", index+1, err)
		}
		fields[index] = values
	}
	return fields, nil
}

func parseCronField(field string, low, high int) ([]int, error) {
	values := []int{}
	for _, piece := range strings.Split(field, ",") {
		step := 1
		if base, raw, ok := strings.Cut(piece, "/"); ok {
			parsed, err := parseInt(raw)
			if err != nil || parsed <= 0 {
				return nil, errors.New("步长无效")
			}
			step, piece = parsed, base
		}
		start, end := low, high
		if piece != "*" {
			if left, right, ok := strings.Cut(piece, "-"); ok {
				first, err := parseInt(left)
				if err != nil {
					return nil, errors.New("范围无效")
				}
				second, err := parseInt(right)
				if err != nil {
					return nil, errors.New("范围无效")
				}
				start, end = first, second
			} else {
				value, err := parseInt(piece)
				if err != nil {
					return nil, errors.New("取值无效")
				}
				start, end = value, value
			}
		}
		if start < low || end > high || start > end {
			return nil, errors.New("超出取值范围")
		}
		for value := start; value <= end; value += step {
			values = append(values, value)
		}
	}
	return values, nil
}

func parseInt(raw string) (int, error) {
	value := 0
	if raw == "" {
		return 0, errors.New("空值")
	}
	for _, char := range raw {
		if char < '0' || char > '9' {
			return 0, errors.New("非法字符")
		}
		value = value*10 + int(char-'0')
	}
	return value, nil
}

// nextCronTime 从当前时间向后逐分钟找下一次触发点，最多看 366 天。
func nextCronTime(spec string, from time.Time) string {
	fields, err := parseCron(spec)
	if err != nil {
		return ""
	}
	cursor := from.Truncate(time.Minute).Add(time.Minute)
	for i := 0; i < 366*24*60; i++ {
		if matchCron(fields, cursor) {
			return cursor.Format(time.RFC3339)
		}
		cursor = cursor.Add(time.Minute)
	}
	return ""
}

func matchCron(fields [5][]int, at time.Time) bool {
	return containsInt(fields[0], at.Minute()) && containsInt(fields[1], at.Hour()) &&
		containsInt(fields[2], at.Day()) && containsInt(fields[3], int(at.Month())) &&
		containsInt(fields[4], int(at.Weekday()))
}

func containsInt(list []int, value int) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
