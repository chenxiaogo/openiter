package service

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"openiter/internal/model"
)

// 融合层：把 Multica 的团队语义（分诊、子任务屏障、线程并发、方案级评审）
// 与 Orca 的并行执行语义（多 worker、diff 对比、挑一个合并）对齐到同一套 Issue 模型。

// AcceptWorkIssue 分诊：把未接受的任务转成可执行，避免脏输入直接烧执行器。
func (a *Service) AcceptWorkIssue(user model.User, key string) (model.WorkIssue, error) {
	var result model.WorkIssue
	err := a.Update(func(data *Data) error {
		issue, exists := data.WorkIssues[key]
		if !exists || !workIssueVisible(issue, user) {
			return ErrWorkIssueNotFound
		}
		issue.Triage, issue.Updated = false, time.Now().UTC()
		if issue.State == model.IssueBacklog && issue.Assignee != "" {
			issue.State = model.IssueTodo
		}
		data.WorkIssues[key] = issue
		result = issue
		return nil
	})
	return result, err
}

// WorkIssueChildren 返回子任务，按 stage 排序：同 stage 是一组并行屏障。
func (a *Service) WorkIssueChildren(user model.User, parentID string) ([]model.WorkIssue, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	parent, exists := data.WorkIssues[parentID]
	if !exists || !workIssueVisible(parent, user) {
		return nil, ErrWorkIssueNotFound
	}
	list := make([]model.WorkIssue, 0, 4)
	for _, issue := range data.WorkIssues {
		if issue.ParentID == parentID {
			list = append(list, issue)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Stage != list[j].Stage {
			return list[i].Stage < list[j].Stage
		}
		return list[i].Created.Before(list[j].Created)
	})
	return list, nil
}

// SplitWorkIssue 把任务拆成子任务：同 stage 并行，后一 stage 等前一 stage 全部完成。
// 这是 Multica「有序屏障组」的简化实现，配合 Orca 的多 worker 并行。
func (a *Service) SplitWorkIssue(user model.User, parentID string, parts []WorkIssueInput) ([]model.WorkIssue, error) {
	parent, _, err := a.WorkIssue(user, parentID)
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, errors.New("请至少提供一个子任务")
	}
	if len(parts) > 8 {
		return nil, errors.New("一次最多拆 8 个子任务")
	}
	list := make([]model.WorkIssue, 0, len(parts))
	for index, part := range parts {
		part.Title = strings.TrimSpace(part.Title)
		if part.Title == "" {
			return nil, errors.New("子任务标题不能为空")
		}
		// 未显式指定业务线时先继承父任务，再交给 SaveWorkIssue 落库；
		// 否则 SaveWorkIssue 的默认业务线会先写入，导致父任务的归属丢失。
		if strings.TrimSpace(part.Group) == "" {
			part.Group = parent.Group
		}
		child, err := a.SaveWorkIssue(user, "", part)
		if err != nil {
			return list, err
		}
		_ = a.Update(func(data *Data) error {
			current := data.WorkIssues[child.ID]
			current.ParentID = parent.ID
			// 未显式指定 stage 时按顺序排，保证「先拆解再实现」这类依赖成立。
			if current.Stage == 0 {
				current.Stage = index + 1
			}
			if current.SquadID == "" {
				current.SquadID = parent.SquadID
			}
			// 子任务继承父任务业务线，保证效能统计里父子任务落在同一条业务线上。
			if current.Group == "" {
				current.Group = parent.Group
			}
			data.WorkIssues[child.ID] = current
			child = current
			return nil
		})
		list = append(list, child)
	}
	return list, nil
}

// WakeParentIfReady 在子任务完成时检查屏障：同 stage 全部完成才唤醒下一 stage 或父任务。
func (a *Service) WakeParentIfReady(data *Data, issue model.WorkIssue) {
	if issue.ParentID == "" {
		return
	}
	parent, exists := data.WorkIssues[issue.ParentID]
	if !exists {
		return
	}
	children := make([]model.WorkIssue, 0, 4)
	for _, child := range data.WorkIssues {
		if child.ParentID == parent.ID {
			children = append(children, child)
		}
	}
	if len(children) == 0 {
		return
	}
	// 找当前最小未完成的 stage；该 stage 全部 done 才允许推进。
	stage := -1
	for _, child := range children {
		if child.State != model.IssueDone && (stage < 0 || child.Stage < stage) {
			stage = child.Stage
		}
	}
	if stage < 0 {
		// 所有子任务完成：父任务进入评审。
		parent.State, parent.Updated = model.IssueReview, time.Now().UTC()
		data.WorkIssues[parent.ID] = parent
		a.pushWorkInbox(data, parent, "review", "子任务全部完成："+parent.Title, "确认结果后即可关闭父任务。")
		return
	}
}

// DispatchReadyChildren 派发当前 stage 的待领取子任务（同 stage 并行）。
func (a *Service) DispatchReadyChildren(ctx context.Context, user model.User, parentID string) ([]model.WorkIssue, error) {
	children, err := a.WorkIssueChildren(user, parentID)
	if err != nil {
		return nil, err
	}
	stage := -1
	for _, child := range children {
		if child.State != model.IssueDone && (stage < 0 || child.Stage < stage) {
			stage = child.Stage
		}
	}
	if stage < 0 {
		return nil, nil
	}
	dispatched := make([]model.WorkIssue, 0, len(children))
	for _, child := range children {
		if child.Stage != stage || child.State != model.IssueTodo || child.Assignee == "" || child.Triage {
			continue
		}
		if len(child.BlockedBy) != 0 {
			continue
		}
		issue, err := a.DispatchWorkIssue(ctx, user, child.ID)
		if err != nil {
			continue
		}
		dispatched = append(dispatched, issue)
	}
	return dispatched, nil
}

// SelectWorktree 方案级评审：选中一条工作树，其余自动丢弃，只有选中的允许合并。
func (a *Service) SelectWorktree(user model.User, issueID, worktreeID string) (model.WorkIssue, error) {
	issue, _, err := a.WorkIssue(user, issueID)
	if err != nil {
		return model.WorkIssue{}, err
	}
	if issue.State != model.IssueReview {
		return model.WorkIssue{}, errors.New("只有待评审的任务可以选择方案")
	}
	trees, err := a.WorkWorktrees(user, issueID)
	if err != nil {
		return model.WorkIssue{}, err
	}
	found := false
	for _, tree := range trees {
		if tree.ID == worktreeID && tree.Status == "ready" {
			found = true
		}
	}
	if !found {
		return model.WorkIssue{}, errors.New("所选方案不存在或尚未就绪")
	}
	var result model.WorkIssue
	err = a.Update(func(data *Data) error {
		current := data.WorkIssues[issueID]
		current.SelectedWorktree, current.Updated = worktreeID, time.Now().UTC()
		data.WorkIssues[issueID] = current
		result = current
		return nil
	})
	return result, err
}

// MergeSelectedWorktree 合并选中方案，并把其余方案自动丢弃，避免残留分支。
func (a *Service) MergeSelectedWorktree(user model.User, issueID string) (model.WorkIssue, error) {
	issue, _, err := a.WorkIssue(user, issueID)
	if err != nil {
		return model.WorkIssue{}, err
	}
	if issue.SelectedWorktree == "" {
		return model.WorkIssue{}, errors.New("请先选择一个方案")
	}
	if _, err := a.MergeWorktree(user, issue.SelectedWorktree); err != nil {
		return model.WorkIssue{}, err
	}
	trees, _ := a.WorkWorktrees(user, issueID)
	for _, tree := range trees {
		if tree.ID == issue.SelectedWorktree || tree.Status == "merged" || tree.Status == "discarded" {
			continue
		}
		_ = a.DiscardWorktree(user, tree.ID)
	}
	var result model.WorkIssue
	var woken, readyRuns []string
	err = a.Update(func(data *Data) error {
		current := data.WorkIssues[issueID]
		current.State, current.Review, current.ReviewBy, current.Updated = model.IssueDone, "approved", user.Name, time.Now().UTC()
		data.WorkIssues[issueID] = current
		woken = a.wakeUnblockedIssues(data, issueID)
		readyRuns = releaseIssueWorkflowRuns(data, current)
		result = current
		return nil
	})
	if err == nil {
		for _, runID := range readyRuns {
			go a.Advance(runID)
		}
	}
	if err == nil && len(woken) > 0 {
		// 事务外自动派发被解除阻塞的任务。
		go func(user model.User, ids []string) {
			ctx, cancel := context.WithTimeout(a.Shutdown, 30*time.Second)
			defer cancel()
			for _, id := range ids {
				_, _ = a.DispatchWorkIssue(ctx, user, id)
			}
		}(user, woken)
	}
	return result, err
}

// ThreadConcurrency 返回某任务下同一 Agent 的并发执行道数量。
// 对齐 Multica：同一线程内串行，不同线程可并发，避免同一上下文互相踩。
func (a *Service) ThreadConcurrency(user model.User, issueID string) (map[string]int, error) {
	issue, _, err := a.WorkIssue(user, issueID)
	if err != nil {
		return nil, err
	}
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, execution := range data.ChatExecutions {
		if execution.SessionID != issue.SessionID || execution.Status != "running" {
			continue
		}
		counts[execution.Executor]++
	}
	return counts, nil
}
