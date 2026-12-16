package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"openiter/internal/model"
)

// 产品化收尾：leader 自动路由、合并后一键沉淀 Playbook、真实 token 成本。

// RouteWorkIssue 由小队 leader 自动选执行器：按「在办负载 → 历史成功率 → 可用性」排序。
// 返回选中的执行器 ID；小队没有可用 Agent 时返回空串，由调用方决定是否退回平台助手。
func (a *Service) RouteWorkIssue(user model.User, issueID string) (string, error) {
	issue, _, err := a.WorkIssue(user, issueID)
	if err != nil {
		return "", err
	}
	if issue.SquadID == "" {
		return issue.Assignee, nil
	}
	data, err := a.Data()
	if err != nil {
		return "", err
	}
	squad, exists := data.WorkSquads[issue.SquadID]
	if !exists {
		return issue.Assignee, nil
	}
	// 成员既可能是人（成员账号）也可能是 Agent（执行器 ID）；只有 Agent 能被派活。
	agents := make([]string, 0, len(squad.Members))
	for _, member := range squad.Members {
		if ChatExecutorNeedsProject(member) {
			agents = append(agents, member)
		}
	}
	if len(agents) == 0 {
		return "", nil
	}
	load := map[string]int{}
	success, failure := map[string]int{}, map[string]int{}
	for _, other := range data.WorkIssues {
		if other.Assignee != "" && (other.State == model.IssueRunning || other.State == model.IssueTodo) {
			load[other.Assignee]++
		}
	}
	for _, execution := range data.ChatExecutions {
		switch execution.Status {
		case "completed":
			success[execution.Executor]++
		case "failed", "cancelled":
			failure[execution.Executor]++
		}
	}
	successRate := func(name string) float64 {
		total := success[name] + failure[name]
		if total == 0 {
			// 没有历史时给中性分，避免新 Agent 永远排不上。
			return 0.5
		}
		return float64(success[name]) / float64(total)
	}
	sort.SliceStable(agents, func(i, j int) bool {
		if load[agents[i]] != load[agents[j]] {
			return load[agents[i]] < load[agents[j]]
		}
		return successRate(agents[i]) > successRate(agents[j])
	})
	return agents[0], nil
}

// AutoRouteAndDispatch 先由 leader 路由，再派发；用于「一键交给小队」。
func (a *Service) AutoRouteAndDispatch(ctx context.Context, user model.User, issueID string) (model.WorkIssue, error) {
	executor, err := a.RouteWorkIssue(user, issueID)
	if err != nil {
		return model.WorkIssue{}, err
	}
	if executor == "" {
		return model.WorkIssue{}, errors.New("小队里没有可用的 Agent，请先给小队加入执行器成员")
	}
	if err := a.Update(func(data *Data) error {
		issue, exists := data.WorkIssues[issueID]
		if !exists || !workIssueVisible(issue, user) {
			return ErrWorkIssueNotFound
		}
		if issue.State == model.IssueReview || issue.State == model.IssueCancelled {
			return errors.New("任务当前不可派发，请先处理评审或重新打开任务")
		}
		leader := data.WorkSquads[issue.SquadID].Leader
		issue.Assignee, issue.Updated = executor, time.Now().UTC()
		data.WorkIssues[issueID] = issue
		callID := "squad|" + issueID + "|" + executor
		data.AgentCalls[callID] = model.AgentCall{
			ID: callID, IssueID: issueID, Caller: leader, Callee: executor,
			CallType: "squad_route", Status: "running", Started: time.Now().UTC(), Depth: 1,
		}
		return nil
	}); err != nil {
		return model.WorkIssue{}, err
	}
	return a.DispatchWorkIssue(ctx, user, issueID)
}

// DistillWorkIssue 把已完成任务的解决方式沉淀成 Playbook：
// 内容取评审选中的方案摘要与评论，标签带上执行器，下次自动注入。
func (a *Service) DistillWorkIssue(user model.User, issueID string) (model.WorkSkill, error) {
	issue, comments, err := a.WorkIssue(user, issueID)
	if err != nil {
		return model.WorkSkill{}, err
	}
	if issue.State != model.IssueDone {
		return model.WorkSkill{}, errors.New("只有已完成的任务可以沉淀为 Playbook")
	}
	var b strings.Builder
	if body := strings.TrimSpace(issue.Body); body != "" {
		b.WriteString("背景：\n" + body + "\n\n")
	}
	b.WriteString("做法：\n")
	added := 0
	for _, comment := range comments {
		if comment.Role != "agent" {
			continue
		}
		text := strings.TrimSpace(comment.Content)
		if text == "" {
			continue
		}
		if len([]rune(text)) > 600 {
			text = string([]rune(text)[:600]) + "…"
		}
		b.WriteString("- " + text + "\n")
		added++
	}
	if added == 0 {
		b.WriteString("- " + issue.Title + "\n")
	}
	b.WriteString("\n验收：复现同类问题时按上述步骤执行，结果需通过既有测试。")
	tags := []string{"all"}
	if issue.Assignee != "" {
		tags = []string{issue.Assignee}
	}
	return a.SaveWorkSkill(user, "", model.WorkSkill{
		Name:        "经验：" + issue.Title,
		Description: "由任务「" + issue.Title + "」沉淀",
		Content:     b.String(),
		SourceIssue: issue.ID,
		Tags:        tags,
	})
}

// ExecutionTokenUsage 从执行进度里取真实 token 用量（执行器若上报）。
func (a *Service) ExecutionTokenUsage(executionID string) (prompt, output int) {
	progress, ok := a.ChatExecutionProgress(executionID)
	if !ok {
		return 0, 0
	}
	return progress.PromptTokens, progress.OutputTokens
}

// RecordExecutionUsage 把一次执行的 token 用量写进 AI 用量明细，供成本统计复用。
func (a *Service) RecordExecutionUsage(execution model.ChatExecution, prompt, output int) {
	if prompt == 0 && output == 0 {
		return
	}
	_ = a.Update(func(data *Data) error {
		data.AIUsage = append(data.AIUsage, model.AIUsageLog{
			ID: "usage-" + id(), At: time.Now().UTC().Format(time.RFC3339),
			Source: "executor:" + execution.Executor, Model: execution.Executor,
			PromptTokens: prompt, OutputTokens: output, TotalTokens: prompt + output,
			Status: execution.Status, Detail: execution.ID,
		})
		return nil
	})
}

// WorkCostSummary 汇总当前空间可见的执行器 token；同时返回近 24 小时用量与近 7 天按天趋势。
func (a *Service) WorkCostSummary(user model.User) (int, int, float64, int, int, float64, []model.AIUsagePoint) {
	data, err := a.Data()
	if err != nil {
		return 0, 0, 0, 0, 0, 0, nil
	}
	visibleExecutions := make(map[string]bool, len(data.ChatExecutions))
	for _, execution := range data.ChatExecutions {
		session, exists := data.Sessions[execution.SessionID]
		if exists && session.Space == user.Space && session.OrgID == user.OrgID {
			visibleExecutions[execution.ID] = true
		}
	}
	now := time.Now()
	prompt, output := 0, 0
	cost := 0.0
	recentPrompt, recentOutput := 0, 0
	recentCost := 0.0
	since := now.Add(-24 * time.Hour)
	// 趋势按自然日补齐 7 个点，缺失补 0，前端直接画折线。
	trendStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -6)
	days := make(map[string]*model.AIUsagePoint, 7)
	for cursor := trendStart; !cursor.After(now); cursor = cursor.AddDate(0, 0, 1) {
		days[cursor.Format("2006-01-02")] = &model.AIUsagePoint{Date: cursor.Format("2006-01-02")}
	}
	for _, log := range data.AIUsage {
		if !strings.HasPrefix(log.Source, "executor:") || !visibleExecutions[log.Detail] {
			continue
		}
		prompt += log.PromptTokens
		output += log.OutputTokens
		cost += log.Cost
		at, parseErr := time.Parse(time.RFC3339, log.At)
		if parseErr != nil {
			continue
		}
		local := at.Local()
		if !local.Before(since) {
			recentPrompt += log.PromptTokens
			recentOutput += log.OutputTokens
			recentCost += log.Cost
		}
		if point, ok := days[local.Format("2006-01-02")]; ok {
			point.Tokens += log.PromptTokens + log.OutputTokens
			point.Requests++
			point.Cost += log.Cost
		}
	}
	trend := make([]model.AIUsagePoint, 0, len(days))
	for cursor := trendStart; !cursor.After(now); cursor = cursor.AddDate(0, 0, 1) {
		key := cursor.Format("2006-01-02")
		point := days[key]
		point.Cost = math.Round(point.Cost*1e6) / 1e6
		trend = append(trend, *point)
	}
	return prompt, output, cost, recentPrompt, recentOutput, recentCost, trend
}

// WorkHourlyUsage 把近 24 小时按小时聚合，同时给出上一 24 小时总量供环比。
// 口径与 WorkCostSummary 一致：只算当前空间可见、且有对应执行记录的用量。
func (a *Service) WorkHourlyUsage(user model.User) ([]model.AIUsageHour, model.AIUsageCompare) {
	data, err := a.Data()
	if err != nil {
		return []model.AIUsageHour{}, model.AIUsageCompare{}
	}
	visible := make(map[string]bool, len(data.ChatExecutions))
	for _, execution := range data.ChatExecutions {
		session, exists := data.Sessions[execution.SessionID]
		if exists && session.Space == user.Space && session.OrgID == user.OrgID {
			visible[execution.ID] = true
		}
	}
	now := time.Now()
	hourStart := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location())
	windowStart := hourStart.Add(-23 * time.Hour) // 含当前小时共 24 个桶
	prevStart := windowStart.Add(-24 * time.Hour)
	hours := make(map[string]*model.AIUsageHour, 24)
	for cursor := windowStart; !cursor.After(hourStart); cursor = cursor.Add(time.Hour) {
		key := cursor.Format("2006-01-02T15")
		hours[key] = &model.AIUsageHour{Hour: key}
	}
	compare := model.AIUsageCompare{
		Current:  model.AIUsagePoint{Date: windowStart.Format("2006-01-02T15")},
		Previous: model.AIUsagePoint{Date: prevStart.Format("2006-01-02T15")},
	}
	for _, log := range data.AIUsage {
		if !strings.HasPrefix(log.Source, "executor:") || !visible[log.Detail] {
			continue
		}
		at, parseErr := time.Parse(time.RFC3339, log.At)
		if parseErr != nil {
			continue
		}
		local := at.Local()
		if point, ok := hours[local.Format("2006-01-02T15")]; ok {
			point.Requests++
			point.Tokens += log.PromptTokens + log.OutputTokens
			point.Cost += log.Cost
		}
		target := &compare.Previous
		if !local.Before(windowStart) {
			target = &compare.Current
		} else if local.Before(prevStart) {
			continue
		}
		target.Requests++
		target.Tokens += log.PromptTokens + log.OutputTokens
		target.Cost += log.Cost
	}
	result := make([]model.AIUsageHour, 0, 24)
	for cursor := windowStart; !cursor.After(hourStart); cursor = cursor.Add(time.Hour) {
		point := hours[cursor.Format("2006-01-02T15")]
		point.Cost = math.Round(point.Cost*1e6) / 1e6
		result = append(result, *point)
	}
	compare.Current.Cost = math.Round(compare.Current.Cost*1e6) / 1e6
	compare.Previous.Cost = math.Round(compare.Previous.Cost*1e6) / 1e6
	return result, compare
}

// WorkIssueCost 返回单个任务的真实 token 用量与成本。
func (a *Service) WorkIssueCost(user model.User, issueID string) (int, int, float64, error) {
	issue, _, err := a.WorkIssue(user, issueID)
	if err != nil {
		return 0, 0, 0, err
	}
	data, err := a.Data()
	if err != nil {
		return 0, 0, 0, err
	}
	executions := map[string]bool{}
	for _, execution := range data.ChatExecutions {
		if execution.SessionID == issue.SessionID {
			executions[execution.ID] = true
		}
	}
	prompt, output := 0, 0
	cost := 0.0
	for _, log := range data.AIUsage {
		if !executions[log.Detail] {
			continue
		}
		prompt += log.PromptTokens
		output += log.OutputTokens
		cost += log.Cost
	}
	return prompt, output, cost, nil
}

// FormatWorkCost 把 token 与成本格式化成一行摘要，前端直接展示。
func FormatWorkCost(prompt, output int, cost float64) string {
	if prompt == 0 && output == 0 {
		return ""
	}
	return fmt.Sprintf("%d+%d tokens · ¥%.4f", prompt, output, cost)
}
