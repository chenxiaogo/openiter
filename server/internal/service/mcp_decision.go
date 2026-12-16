package service

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// DecideToolRun 执行 openiter_decide 工具的审批动作。
// 校验口径与 handler.runAction 保持一致：非发起人、具备审批权限、
// 生产节点需要发布权限且不能与首审同一人。工具内不做 owner 豁免，
// 因此 Demo 模式之外没有「跳过权限」的路径，避免助手绕过人工闸门。
func (a *Service) DecideToolRun(user User, runID, node, decision, reason string) error {
	approved := decision == "approve"
	if !a.HasPermission(user, "work:approve") {
		return errors.New("缺少审批权限：work:approve")
	}
	var result Run
	err := a.Update(func(d *Data) error {
		run, exists := d.Runs[runID]
		if !exists || run.Space != user.Space || !user.CanSeeResource(run.OrgID) {
			return errors.New("运行不存在")
		}
		if user.Name == run.Owner {
			return errors.New("审批需由有权限的非发起人处理")
		}
		i := slices.IndexFunc(run.Steps, func(s Step) bool { return s.ID == node && s.Status == "waiting" })
		if run.Status != "waiting" || i < 0 {
			return errors.New("节点不存在或未进入审批")
		}
		step := &run.Steps[i]
		if strings.HasPrefix(step.ID, "prod-") {
			if !a.HasPermission(user, "work:release") {
				return errors.New("生产发布需要具备发布权限的成员审批")
			}
			for _, previous := range run.Decisions {
				if previous.Approved && previous.Actor == user.Name {
					return errors.New("生产二次审批需由其他人处理")
				}
			}
		}
		step.Finished = time.Now().UTC()
		if approved {
			step.Status, run.Status = "completed", "running"
		} else {
			step.Status, run.Status = "rejected", "rejected"
			step.Error = reason
		}
		run.Decisions = append(run.Decisions, Decision{Node: step.ID, Actor: user.Name, Approved: approved, Reason: reason, At: step.Finished})
		run.Record(step.ID, "审批决定由 "+user.Name+" 通过助手提交")
		d.Runs[runID] = run
		result = run
		return nil
	})
	if err != nil {
		return err
	}
	if result.Status == "rejected" {
		go a.FinishRun(result)
	} else {
		go a.Advance(result.ID)
	}
	return nil
}
