package service

import (
	"time"

	"openiter/internal/model"
)

// WorkPulse 是工作区级「实时摘要」：只放角标与趋势需要的聚合数字，
// 不包含任何业务实体明细，因此可以高频下发（SSE 每秒最多一次）。
//
// 它与 /api/work/bootstrap 的分工：
//   - bootstrap 是进入页面时的完整快照（任务、技能、小队、用量明细）
//   - pulse 是常驻订阅的轻量摘要（待办数、失败数、成本），驱动侧栏角标与指标条
type WorkPulse struct {
	Version   uint64    `json:"version"`
	Updated   time.Time `json:"updated"`
	Generated time.Time `json:"generated"`

	// 注意力：需要「人」处理的数量，直接用于侧栏「收件箱」角标。
	PendingApprovals int `json:"pendingApprovals"`
	InboxUnread      int `json:"inboxUnread"`
	ReviewIssues     int `json:"reviewIssues"`
	FailedIssues     int `json:"failedIssues"`

	// 运行态：任务工作台看板列头与效能看板的实时数字。
	Issues       map[string]int `json:"issues"`
	RunningRuns  int            `json:"runningRuns"`
	WaitingRuns  int            `json:"waitingRuns"`
	FailedRuns   int            `json:"failedRuns"`
	TotalRuns    int            `json:"totalRuns"`
	TotalCost    float64        `json:"totalCost"`
	TotalTokens  int            `json:"totalTokens"`
	DeployCount  int            `json:"deployCount"`
	AgentTaskRun int            `json:"agentTaskRun"`
}

// WorkPulseSummary 计算当前用户的实时摘要。
// 权限口径与前端 pendingApprovals() 完全一致，避免角标与页面数字对不上。
func (a *Service) WorkPulseSummary(user model.User) (WorkPulse, error) {
	data, err := a.Data()
	if err != nil {
		return WorkPulse{}, err
	}
	pulse := WorkPulse{
		Version:   a.PulseVersion(),
		Generated: time.Now().UTC(),
		Issues:    map[string]int{},
	}
	for _, state := range model.WorkIssueStates {
		pulse.Issues[state] = 0
	}

	// 任务：只统计当前用户可见的，并把「待评审 / 失败」单独提出来做角标。
	for _, issue := range data.WorkIssues {
		if !workIssueVisible(issue, user) {
			continue
		}
		pulse.Issues[issue.State]++
		switch issue.State {
		case model.IssueReview:
			pulse.ReviewIssues++
		}
		if issue.Error != "" && issue.State != model.IssueDone {
			pulse.FailedIssues++
		}
	}

	// 收件箱：未读提醒条数（审批另算，二者合并就是侧栏角标）。
	for _, item := range data.WorkInbox {
		if item.Space != user.Space || item.OrgID != user.OrgID || item.Read {
			continue
		}
		if user.IsConsumer() && item.Owner != user.Name {
			continue
		}
		pulse.InboxUnread++
	}

	// 审批：与前端 canApproveStep 同口径（非发起人 + 有审批权限 + 生产节点需发布权限）。
	canApprove := a.HasPermission(user, "work:approve")
	canRelease := a.HasPermission(user, "work:release")
	for _, run := range data.Runs {
		if run.Space != user.Space || !user.CanSeeResource(run.OrgID) {
			continue
		}
		pulse.TotalRuns++
		if !run.Updated.IsZero() && run.Updated.After(pulse.Updated) {
			pulse.Updated = run.Updated
		}
		switch run.Status {
		case "running":
			pulse.RunningRuns++
		case "waiting":
			pulse.WaitingRuns++
		case "failed", "rejected":
			pulse.FailedRuns++
		}
		for _, step := range run.Steps {
			if step.Kind == "deploy" && step.Status == "completed" {
				pulse.DeployCount++
			}
			if step.Kind == "agent" && step.Attempts > 0 {
				pulse.AgentTaskRun++
			}
			if !canApprove || run.Status != "waiting" || step.Status != "waiting" {
				continue
			}
			if run.Owner == user.Name {
				continue
			}
			if len(step.ID) >= 5 && step.ID[:5] == "prod-" {
				if !canRelease || approvedBy(run, user.Name) {
					continue
				}
			}
			pulse.PendingApprovals++
		}
	}

	// 成本与 token：复用 bootstrap 的汇总口径，保证首页与侧栏数字一致。
	promptTokens, outputTokens, cost, _, _, _, _ := a.WorkCostSummary(user)
	pulse.TotalTokens = promptTokens + outputTokens
	pulse.TotalCost = cost

	if pulse.Updated.IsZero() {
		pulse.Updated = pulse.Generated
	}
	return pulse, nil
}

// approvedBy 判断该用户是否已经对这次运行投过赞成票（生产节点不允许同一人连审）。
func approvedBy(run model.Run, actor string) bool {
	for _, decision := range run.Decisions {
		if decision.Approved && decision.Actor == actor {
			return true
		}
	}
	return false
}
