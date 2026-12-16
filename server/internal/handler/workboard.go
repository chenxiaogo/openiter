package handler

import (
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"openiter/internal/model"
	"openiter/internal/service"
)

// 工作看板接口：Issue 指派给 Agent、评审门禁、Playbook、定时任务与收件箱。
// 全部走既有会话/执行链路，因此不需要额外数据库。

func (a *Handler) workBoardBootstrap(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	issues, err := a.WorkIssues(user)
	if err != nil {
		fail(w, 500, "读取任务看板失败")
		return
	}
	skills, err := a.WorkSkills(user)
	if err != nil {
		fail(w, 500, "读取 Playbook 失败")
		return
	}
	autopilots, err := a.WorkAutopilots(user)
	if err != nil {
		fail(w, 500, "读取定时任务失败")
		return
	}
	inbox, err := a.WorkInbox(user)
	if err != nil {
		fail(w, 500, "读取收件箱失败")
		return
	}
	usage, err := a.WorkUsage(user)
	if err != nil {
		fail(w, 500, "读取用量失败")
		return
	}
	squadUsage, err := a.WorkSquadUsage(user)
	if err != nil {
		squadUsage = nil
	}
	squads, err := a.WorkSquads(user)
	if err != nil {
		fail(w, 500, "读取小队失败")
		return
	}
	triggers, err := a.WorkChannelTriggers(user)
	if err != nil {
		triggers = nil
	}
	reviewHistory, err := a.WorkReviewHistory(user)
	if err != nil {
		fail(w, 500, "读取审批记录失败")
		return
	}
	promptTokens, outputTokens, tokenCost, recentPromptTokens, recentOutputTokens, recentTokenCost, tokenTrend := a.WorkCostSummary(user)
	hourlyUsage, usageCompare := a.WorkHourlyUsage(user)
	blueprintProjects, _ := a.LocalWorkspaceOptions(user)
	blueprintAgents := map[string]map[string]string{}
	blueprintCLIProjects := map[string]bool{}
	if data, err := a.Data(); err == nil {
		for id, flow := range data.Workflows {
			resolved, required, _ := workflowExecutionBindings(flow, data.Configs, a.Demo)
			if a.HasPermission(user, "agent:view") {
				blueprintAgents[id] = resolved
			}
			if required {
				blueprintCLIProjects[id] = true
			}
		}
	}
	send(w, 200, map[string]any{
		"issues": issues, "skills": skills, "autopilots": autopilots,
		"inbox": inbox, "reviewHistory": reviewHistory, "usage": usage, "squadUsage": squadUsage, "executors": service.ChatExecutors(r.Context()),
		"projects": a.workProjectOptions(user), "blueprintProjects": blueprintProjects, "blueprintAgents": blueprintAgents, "blueprintCLIProjects": blueprintCLIProjects,
		"squads": squads, "triggers": triggers,
		"tokens": map[string]any{
			"prompt": promptTokens, "output": outputTokens, "cost": tokenCost,
			"recent24h": map[string]any{"prompt": recentPromptTokens, "output": recentOutputTokens, "cost": recentTokenCost},
			"trend":     tokenTrend,
			"hourly":    hourlyUsage,
			"compare":   usageCompare,
		},
	})
}

func workflowExecutionBindings(flow Workflow, configs map[string]Config, demo bool) (resolved map[string]string, required, optional bool) {
	resolved = make(map[string]string)
	for _, node := range flow.Nodes {
		if node.Kind != "agent" {
			continue
		}
		bound, err := model.ResolveNodeAgent(node, configs)
		if err != nil {
			continue
		}
		// Agent 变量按变量名下发，前端据此在启动时分配 Agent。
		if node.AgentVariable != "" {
			resolved[node.AgentVariable] = bound.Agent
		} else {
			resolved[node.ID] = bound.Agent
		}
		if demo {
			continue
		}
		run := Run{Mode: "live", Steps: []Step{{Node: bound, Status: "pending"}}}
		if service.WorkflowNeedsCLIProject(run, configs) {
			if node.Optional {
				optional = true
			} else {
				required = true
			}
		}
	}
	return resolved, required, optional
}

// workProjectOptions 只下发看板下拉需要的字段，避免把本机绝对路径带进前端。
func (a *Handler) workProjectOptions(user User) []map[string]string {
	projects, err := a.LocalProjects(user)
	if err != nil {
		return nil
	}
	list := make([]map[string]string, 0, len(projects))
	for _, project := range projects {
		if !project.Reachable || project.DeviceID != "" {
			continue
		}
		list = append(list, map[string]string{"id": project.ID, "name": project.Name})
	}
	return list
}

func (a *Handler) saveWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var in service.WorkIssueInput
	if !read(w, r, &in) {
		return
	}
	issue, err := a.SaveWorkIssue(actor(r), r.PathValue("id"), in)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.issue.save", issue.ID, issue.Title, actor(r).Space, r.Context())
	send(w, 200, issue)
}

func (a *Handler) saveWorkIssueExecution(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var in service.WorkIssueInput
	if !read(w, r, &in) {
		return
	}
	issue, err := a.SaveWorkIssueExecution(actor(r), r.PathValue("id"), in)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.issue.execution", issue.ID, in.ExecutionMode, actor(r).Space, r.Context())
	send(w, 200, issue)
}

func (a *Handler) getWorkIssue(w http.ResponseWriter, r *http.Request) {
	issue, comments, err := a.WorkIssue(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	runs, err := a.issueWorkflowRuns(actor(r), issue.ID)
	if err != nil {
		fail(w, 500, "读取关联运行失败")
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取调用链失败")
		return
	}
	calls := []model.AgentCall{}
	for _, call := range data.AgentCalls {
		if call.IssueID == issue.ID {
			calls = append(calls, call)
		}
	}
	sort.Slice(calls, func(i, j int) bool {
		if calls[i].Started.Equal(calls[j].Started) {
			return calls[i].ID < calls[j].ID
		}
		return calls[i].Started.Before(calls[j].Started)
	})
	send(w, 200, map[string]any{"issue": issue, "comments": comments, "runs": runs, "calls": calls})
}

type issueWorkflowRun struct {
	ID              string                 `json:"id"`
	Title           string                 `json:"title"`
	Workflow        string                 `json:"workflow"`
	Environment     string                 `json:"environment"`
	Status          string                 `json:"status"`
	PendingApproval string                 `json:"pendingApproval,omitempty"`
	Agents          []string               `json:"agents,omitempty"`
	Steps           []issueWorkflowRunStep `json:"steps,omitempty"`
	Created         time.Time              `json:"created"`
	Updated         time.Time              `json:"updated"`
}

type issueWorkflowRunStep struct {
	ID       string              `json:"id"`
	Name     string              `json:"name"`
	Kind     string              `json:"kind"`
	Status   string              `json:"status"`
	Agent    string              `json:"agent,omitempty"`
	Needs    []string            `json:"needs,omitempty"`
	Position *model.NodePosition `json:"position,omitempty"`
	Attempts int                 `json:"attempts,omitempty"`
	Started  time.Time           `json:"started,omitempty"`
	Finished time.Time           `json:"finished,omitempty"`
	Error    string              `json:"error,omitempty"`
}

func (a *Handler) issueWorkflowRuns(user User, issueID string) ([]issueWorkflowRun, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	runs := []issueWorkflowRun{}
	for _, run := range data.Runs {
		if run.WorkIssueID != issueID || run.Space != user.Space || run.OrgID != user.OrgID {
			continue
		}
		// 任务派发生成的 Agent 执行记录用于效能统计与报告归档。
		if strings.HasPrefix(run.ID, "run-exec-") {
			continue
		}
		item := issueWorkflowRun{ID: run.ID, Title: run.Intent.Title, Workflow: run.Workflow, Environment: run.Environment, Status: run.Status, Created: run.Created, Updated: run.Updated}
		for _, step := range run.Steps {
			summary := issueWorkflowRunStep{
				ID: step.ID, Name: step.Name, Kind: step.Kind, Status: step.Status, Needs: step.Needs,
				Position: step.Position, Attempts: step.Attempts,
				Started: step.Started, Finished: step.Finished, Error: step.Error,
			}
			if step.Kind == "approval" && step.Status == "waiting" {
				item.PendingApproval = step.Name
			}
			if step.Kind == "agent" && step.Agent != "" && step.Status != "skipped" {
				if config, exists := data.Configs[step.Agent]; exists && user.CanSeeResource(config.OrgID) {
					summary.Agent = step.Agent
					if !slices.Contains(item.Agents, step.Agent) {
						item.Agents = append(item.Agents, step.Agent)
					}
				}
			}
			item.Steps = append(item.Steps, summary)
		}
		runs = append(runs, item)
	}
	sort.Slice(runs, func(i, j int) bool {
		left, right := data.Runs[runs[i].ID], data.Runs[runs[j].ID]
		if left.Created.Equal(right.Created) {
			return left.ID > right.ID
		}
		return left.Created.After(right.Created)
	})
	return runs, nil
}

func (a *Handler) moveWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var req struct {
		State string `json:"state"`
	}
	if !read(w, r, &req) {
		return
	}
	issue, err := a.MoveWorkIssue(actor(r), r.PathValue("id"), req.State)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.issue.move", issue.ID, req.State, actor(r).Space, r.Context())
	send(w, 200, issue)
}

// reviewWorkIssue 是评审门禁：通过则关闭，驳回则退回待领取。
func (a *Handler) reviewWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "pr:review") {
		return
	}
	var req struct {
		Approved   bool    `json:"approved"`
		Kind       string  `json:"kind"` // reject（默认）/ clarify
		Note       string  `json:"note"`
		Title      *string `json:"title"`
		Body       *string `json:"body"`
		Acceptance *string `json:"acceptance"`
	}
	if !read(w, r, &req) {
		return
	}
	issue, err := a.ReviewWorkIssue(actor(r), r.PathValue("id"), req.Approved, req.Note, service.WorkReviewChanges{Kind: req.Kind, Title: req.Title, Body: req.Body, Acceptance: req.Acceptance})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	decision := "reject"
	if req.Approved {
		decision = "approve"
	} else if req.Kind == "clarify" {
		decision = "clarify"
	}
	a.Audit(actor(r).Name, "work.issue.review."+decision, issue.ID, req.Note, actor(r).Space, r.Context())
	send(w, 200, issue)
}

// dispatchWorkIssue 把任务交给指派执行器：建会话、起执行、状态推进到运行中。
func (a *Handler) dispatchWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	// 派发允许不带请求体：老调用方只发空 JSON，这里只在有体时读取 CLI 选择。
	var req struct {
		ExecutorID string `json:"executorId"`
	}
	if r.ContentLength != 0 && strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		if !read(w, r, &req) {
			return
		}
	}
	issue, err := a.DispatchWorkIssue(r.Context(), actor(r), r.PathValue("id"), req.ExecutorID)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.issue.dispatch", issue.ID, issue.Assignee, actor(r).Space, r.Context())
	send(w, http.StatusAccepted, issue)
}

func (a *Handler) startWorkIssueWorkflow(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var req struct {
		Workflow       string            `json:"workflow"`
		Environment    string            `json:"environment"`
		AfterReview    bool              `json:"afterReview"`
		WorkspaceID    *string           `json:"workspaceId"`
		ExecutorID     string            `json:"executorId"`
		PrimaryAgentID string            `json:"primaryAgentId"`
		AgentBindings  map[string]string `json:"agentBindings"`
	}
	if !read(w, r, &req) {
		return
	}
	// 运行环境已从建单表单移除：不指定时按开发环境执行。
	if strings.TrimSpace(req.Environment) == "" {
		req.Environment = "dev"
	}
	user := actor(r)
	issue, _, err := a.WorkIssue(user, r.PathValue("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	if issue.Triage {
		fail(w, 400, "请先接受任务，再启动关联工作流")
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取任务上下文失败")
		return
	}
	for _, blockerID := range issue.BlockedBy {
		if blocker, exists := data.WorkIssues[blockerID]; !exists || blocker.State != model.IssueDone {
			fail(w, 409, "任务仍有未完成的前置任务")
			return
		}
	}
	flow, exists := data.Workflows[req.Workflow]
	if !exists {
		fail(w, 400, "请选择有效的工作流")
		return
	}
	priority := issue.Priority
	if !slices.Contains([]string{"P0", "P1", "P2", "P3"}, priority) {
		priority = "P2"
	}
	intent := Intent{Title: issue.Title, Description: issue.Body, Type: flow.Type, Priority: priority, Source: "workboard"}
	if strings.TrimSpace(intent.Description) == "" {
		intent.Description = issue.Title
	}
	intent.Acceptance = defaultAcceptance(intent)
	workspaceID := issue.WorkspaceID
	if req.WorkspaceID != nil {
		workspaceID = *req.WorkspaceID
	}
	run, err := a.createWorkflowRun(user, Start{Workflow: req.Workflow, Environment: req.Environment, WorkspaceID: workspaceID, Intent: intent, Confirmed: true, ExecutorID: req.ExecutorID, PrimaryAgentID: req.PrimaryAgentID, AgentBindings: req.AgentBindings}, issue.ID, req.AfterReview)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(user.Name, "work.issue.workflow", issue.ID, req.Workflow+" · "+run.Status, user.Space, r.Context())
	send(w, http.StatusAccepted, run)
	if run.Status == "running" {
		go a.Advance(run.ID)
	}
}

func (a *Handler) deleteWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	if err := a.DeleteWorkIssue(actor(r), r.PathValue("id")); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.issue.delete", r.PathValue("id"), "", actor(r).Space, r.Context())
	send(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *Handler) addWorkComment(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if !read(w, r, &req) {
		return
	}
	user := actor(r)
	comment, err := a.AddWorkComment(user, r.PathValue("id"), user.Name, "human", req.Content)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, comment)
}

func (a *Handler) saveWorkSkill(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var skill model.WorkSkill
	if !read(w, r, &skill) {
		return
	}
	saved, err := a.SaveWorkSkill(actor(r), r.PathValue("id"), skill)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, saved)
}

func (a *Handler) deleteWorkSkill(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	if err := a.DeleteWorkSkill(actor(r), r.PathValue("id")); err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

func (a *Handler) saveWorkAutopilot(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var job model.WorkAutopilot
	if !read(w, r, &job) {
		return
	}
	saved, err := a.SaveWorkAutopilot(actor(r), r.PathValue("id"), job)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, saved)
}

func (a *Handler) deleteWorkAutopilot(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	if err := a.DeleteWorkAutopilot(actor(r), r.PathValue("id")); err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// workWorktrees 列出某个 Issue 的并行工作树（每个 worker 一份隔离副本）。
func (a *Handler) workWorktrees(w http.ResponseWriter, r *http.Request) {
	list, err := a.WorkWorktrees(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, list)
}

// createWorkWorktree 派生一个 worker：建分支、建工作树、起执行，可与已有 worker 并行。
func (a *Handler) createWorkWorktree(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var in service.WorktreeInput
	if !read(w, r, &in) {
		return
	}
	if in.Count > 1 || len(in.Executors) > 0 {
		list, err := a.CreateWorktreeGroup(r.Context(), actor(r), r.PathValue("id"), in)
		if err != nil && len(list) == 0 {
			fail(w, 400, err.Error())
			return
		}
		send(w, http.StatusAccepted, map[string]any{"worktrees": list, "warning": errString(err)})
		return
	}
	tree, err := a.CreateWorktree(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, http.StatusAccepted, tree)
}

// compareWorkWorktrees 横向对比同一任务的多个 worker，挑一个合并。
func (a *Handler) compareWorkWorktrees(w http.ResponseWriter, r *http.Request) {
	list, err := a.CompareWorktrees(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, list)
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (a *Handler) workWorktreeDiff(w http.ResponseWriter, r *http.Request) {
	diff, err := a.WorktreeDiff(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, diff)
}

func (a *Handler) mergeWorkWorktree(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "pr:merge") {
		return
	}
	tree, err := a.MergeWorktree(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, tree)
}

func (a *Handler) discardWorkWorktree(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	if err := a.DiscardWorktree(actor(r), r.PathValue("id")); err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// steerWorkIssue 在 Agent 运行中插话：消息注入当前 run，而不是排到下一次。
func (a *Handler) steerWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var req struct {
		Message string `json:"message"`
	}
	if !read(w, r, &req) {
		return
	}
	comment, err := a.SteerWorkIssue(r.Context(), actor(r), r.PathValue("id"), req.Message)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.issue.steer", r.PathValue("id"), req.Message, actor(r).Space, r.Context())
	send(w, 200, comment)
}

// retryWorkIssue 手动重试失败任务，受自动重试上限约束。
func (a *Handler) retryWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	issue, err := a.RetryWorkIssue(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.issue.retry", issue.ID, issue.Assignee, actor(r).Space, r.Context())
	send(w, http.StatusAccepted, issue)
}

// workRunLogs 返回可回放的执行日志（工具调用、命令、错误，带时间戳）。
func (a *Handler) workRunLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := a.WorkRunLogs(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, logs)
}

// workIssueUsage 返回单个任务的运行次数、耗时与折算成本。
func (a *Handler) workIssueUsage(w http.ResponseWriter, r *http.Request) {
	usage, err := a.WorkIssueUsage(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, usage)
}

func (a *Handler) saveWorkSquad(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var squad model.WorkSquad
	if !read(w, r, &squad) {
		return
	}
	saved, err := a.SaveWorkSquad(actor(r), r.PathValue("id"), squad)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.squad.save", saved.ID, saved.Name, actor(r).Space, r.Context())
	send(w, 200, saved)
}

func (a *Handler) deleteWorkSquad(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	if err := a.DeleteWorkSquad(actor(r), r.PathValue("id")); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.squad.delete", r.PathValue("id"), "", actor(r).Space, r.Context())
	send(w, 200, map[string]bool{"ok": true})
}

// acceptWorkIssue 分诊：未接受的任务不自动执行，接受后才进入待领取。
func (a *Handler) acceptWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	issue, err := a.AcceptWorkIssue(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.issue.accept", issue.ID, issue.Title, actor(r).Space, r.Context())
	send(w, 200, issue)
}

// splitWorkIssue 拆子任务：同 stage 并行，后一 stage 等前一 stage 全部完成。
func (a *Handler) splitWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var req struct {
		Parts []service.WorkIssueInput `json:"parts"`
	}
	if !read(w, r, &req) {
		return
	}
	list, err := a.SplitWorkIssue(actor(r), r.PathValue("id"), req.Parts)
	if err != nil && len(list) == 0 {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, list)
}

func (a *Handler) workIssueChildren(w http.ResponseWriter, r *http.Request) {
	list, err := a.WorkIssueChildren(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, list)
}

// dispatchChildren 派发当前 stage 的子任务（同 stage 并行）。
func (a *Handler) dispatchWorkChildren(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	list, err := a.DispatchReadyChildren(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, http.StatusAccepted, list)
}

// selectWorktree 方案级评审：选中一条工作树，其余自动丢弃。
func (a *Handler) selectWorkWorktree(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "pr:review") {
		return
	}
	var req struct {
		WorktreeID string `json:"worktreeId"`
	}
	if !read(w, r, &req) {
		return
	}
	issue, err := a.SelectWorktree(actor(r), r.PathValue("id"), req.WorktreeID)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, issue)
}

// mergeSelectedWorktree 合并选中方案，其余方案自动丢弃。
func (a *Handler) mergeSelectedWorktree(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "pr:merge") {
		return
	}
	issue, err := a.MergeSelectedWorktree(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, issue)
}

func (a *Handler) workIssueThreads(w http.ResponseWriter, r *http.Request) {
	counts, err := a.ThreadConcurrency(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, counts)
}

// routeWorkIssue 由小队 leader 自动选执行器并派发（按负载与历史成功率）。
func (a *Handler) routeWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	issue, err := a.AutoRouteAndDispatch(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work.issue.route", issue.ID, issue.Assignee, actor(r).Space, r.Context())
	send(w, http.StatusAccepted, issue)
}

// distillWorkIssue 把已完成任务的解决方式沉淀成 Playbook，下次自动注入提示词。
func (a *Handler) distillWorkIssue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	skill, err := a.DistillWorkIssue(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, skill)
}

// workIssueCost 返回任务的真实 token 用量与成本。
func (a *Handler) workIssueCost(w http.ResponseWriter, r *http.Request) {
	prompt, output, cost, err := a.WorkIssueCost(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, map[string]any{"promptTokens": prompt, "outputTokens": output, "cost": cost})
}

func (a *Handler) readWorkInbox(w http.ResponseWriter, r *http.Request) {
	// 收件箱是看板的一部分：C 端用户没有 work:view，不该能标记已读。
	// Service 层已按 Space/OrgID 过滤，这里补的是身份维度的闸门。
	if !a.requirePermission(w, r, "work:view") {
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if !read(w, r, &req) {
		return
	}
	if err := a.ReadWorkInbox(actor(r), req.ID); err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}
