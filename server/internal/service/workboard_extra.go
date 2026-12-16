package service

import (
	"context"
	"errors"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"openiter/internal/model"
)

// 本文件补齐 Multica 的其余核心能力：Squads（小队）、Steering（运行中插话）、
// 自动重试与超时、可回放执行日志、按 Issue 的用量成本。

// WorkSquads 返回当前空间的小队。
func (a *Service) WorkSquads(user model.User) ([]model.WorkSquad, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]model.WorkSquad, 0, len(data.WorkSquads))
	for _, squad := range data.WorkSquads {
		// Space 为空表示内置示例（对所有空间可见），与 WorkSkills 同口径。
		if (squad.Space == "" || squad.Space == user.Space) && (squad.OrgID == "" || squad.OrgID == user.OrgID) {
			list = append(list, squad)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Updated.After(list[j].Updated) })
	return list, nil
}

// SaveWorkSquad 新建或更新小队；leader 必须是成员之一。
func (a *Service) SaveWorkSquad(user model.User, key string, squad model.WorkSquad) (model.WorkSquad, error) {
	squad.Name = strings.TrimSpace(squad.Name)
	if squad.Name == "" {
		return model.WorkSquad{}, errors.New("请填写小队名称")
	}
	if len(squad.Members) == 0 {
		return model.WorkSquad{}, errors.New("小队至少需要一名成员")
	}
	if squad.Leader != "" && !slices.Contains(squad.Members, squad.Leader) {
		return model.WorkSquad{}, errors.New("leader 必须是小队成员")
	}
	var result model.WorkSquad
	err := a.Update(func(data *Data) error {
		now := time.Now().UTC()
		current, exists := data.WorkSquads[key]
		if key != "" && !exists {
			return errors.New("小队不存在")
		}
		if !exists {
			current = model.WorkSquad{ID: "squad-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Created: now}
		}
		current.Name, current.Purpose, current.Leader, current.Members, current.Updated = squad.Name, squad.Purpose, squad.Leader, squad.Members, now
		data.WorkSquads[current.ID] = current
		result = current
		return nil
	})
	return result, err
}

func (a *Service) DeleteWorkSquad(user model.User, key string) error {
	return a.Update(func(data *Data) error {
		squad, exists := data.WorkSquads[key]
		if !exists || squad.Space != user.Space {
			return errors.New("小队不存在")
		}
		delete(data.WorkSquads, key)
		return nil
	})
}

// SteerWorkIssue 在 Agent 运行中插话：消息注入当前 run，而不是排到下一次。
// 已支持的 CLI 会把它当作用户追加输入；其余执行器退化为评论留痕。
func (a *Service) SteerWorkIssue(ctx context.Context, user model.User, key, message string) (model.WorkComment, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return model.WorkComment{}, errors.New("请输入要补充的内容")
	}
	issue, _, err := a.WorkIssue(user, key)
	if err != nil {
		return model.WorkComment{}, err
	}
	// 只有真正在运行时才注入当前 run；否则退化为普通评论，消息不丢。
	if issue.State == model.IssueRunning && issue.ExecutionID != "" {
		_ = a.SteerChatExecution(user, issue.ExecutionID, message)
		return a.AddWorkComment(user, key, user.Name, "human", "（插话）"+message)
	}
	return a.AddWorkComment(user, key, user.Name, "human", message)
}

// SteerChatExecution 把补充指令写进正在运行的执行记录，供执行器下一轮读取。
func (a *Service) SteerChatExecution(user User, executionID, message string) error {
	execution, err := a.ChatExecution(user, executionID)
	if err != nil {
		return err
	}
	if execution.Status != "running" {
		return errors.New("执行已结束")
	}
	return a.Update(func(data *Data) error {
		session, exists := data.Sessions[execution.SessionID]
		if !exists {
			return ErrChatExecutionNotFound
		}
		now := time.Now().UTC()
		data.Messages[session.ID] = append(data.Messages[session.ID], ChatMessage{
			ID: id(), SessionID: session.ID, Role: "user", Content: "【运行中补充】" + message, At: now,
		})
		session.Updated = now
		data.Sessions[session.ID] = session
		return nil
	})
}

// AppendWorkRunLog 追加一条可回放的执行日志（工具调用、命令、错误）。
func (a *Service) AppendWorkRunLog(log model.WorkRunLog) {
	if log.Kind == "" {
		log.Kind = "status"
	}
	if log.At.IsZero() {
		log.At = time.Now().UTC()
	}
	if log.ID == "" {
		log.ID = "log-" + id()
	}
	_ = a.Update(func(data *Data) error {
		data.WorkRunLog[log.ID] = log
		return nil
	})
}

// WorkRunLogs 返回某个 Issue 的执行日志，按时间正序，便于回放。
func (a *Service) WorkRunLogs(user model.User, issueID string) ([]model.WorkRunLog, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	if issueID != "" {
		if issue, exists := data.WorkIssues[issueID]; !exists || !workIssueVisible(issue, user) {
			return nil, ErrWorkIssueNotFound
		}
	}
	list := make([]model.WorkRunLog, 0, 32)
	for _, item := range data.WorkRunLog {
		if issueID != "" && item.IssueID != issueID {
			continue
		}
		if issueID == "" && item.Executor == "" {
			continue
		}
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At.Before(list[j].At) })
	if len(list) > 200 {
		list = list[len(list)-200:]
	}
	return list, nil
}

// RetryWorkIssue 手动重试：失败任务回到待领取后再次派发，受重试上限约束。
func (a *Service) RetryWorkIssue(ctx context.Context, user model.User, key string) (model.WorkIssue, error) {
	issue, _, err := a.WorkIssue(user, key)
	if err != nil {
		return model.WorkIssue{}, err
	}
	limit := issue.MaxAttempts
	if limit <= 0 {
		limit = 2
	}
	if issue.Attempts >= limit {
		return model.WorkIssue{}, errors.New("已达到自动重试上限，请检查失败原因后再手动重试")
	}
	return a.DispatchWorkIssue(ctx, user, key)
}

// WorkIssueUsage 按 Issue 汇总运行次数与耗时，回答「这个任务花了多少」。
func (a *Service) WorkIssueUsage(user model.User, issueID string) (model.WorkUsage, error) {
	issue, _, err := a.WorkIssue(user, issueID)
	if err != nil {
		return model.WorkUsage{}, err
	}
	data, err := a.Data()
	if err != nil {
		return model.WorkUsage{}, err
	}
	usage := model.WorkUsage{Assignee: issue.Assignee, Issues: 1}
	for _, execution := range data.ChatExecutions {
		if execution.SessionID != issue.SessionID {
			continue
		}
		usage.Runs++
		switch execution.Status {
		case "completed":
			usage.Completed++
		case "failed", "cancelled":
			usage.Failed++
		}
		end := execution.Finished
		if end.IsZero() {
			end = time.Now().UTC()
		}
		if !execution.Started.IsZero() && end.After(execution.Started) {
			usage.Seconds += end.Sub(execution.Started).Seconds()
		}
	}
	usage.Cost = workCost(usage.Seconds)
	return usage, nil
}

// workCost 把执行耗时折算成成本：按每分钟单价估算，单价可用环境变量覆盖。
func workCost(seconds float64) float64 {
	if seconds <= 0 {
		return 0
	}
	rate := 0.02 // 元/分钟，仅用于相对比较
	if raw := strings.TrimSpace(os.Getenv("OPENITER_WORK_COST_PER_MINUTE")); raw != "" {
		if parsed, err := strconv.ParseFloat(raw, 64); err == nil && parsed >= 0 {
			rate = parsed
		}
	}
	return float64(int(seconds/60*rate*10000+0.5)) / 10000
}
