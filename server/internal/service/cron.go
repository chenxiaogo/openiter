package service

import (
	"time"
)

func (a *Service) StartCron() {
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		exports := time.NewTicker(15 * time.Second)
		defer exports.Stop()
		// 定时任务（Autopilots）按分钟粒度检查，到点即生成 Issue 并交给执行器。
		autopilots := time.NewTicker(time.Minute)
		defer autopilots.Stop()
		for {
			select {
			case <-a.Shutdown.Done():
				return
			case <-ticker.C:
				a.TBPoll()
			case <-exports.C:
				a.RetryOnlineExports()
			case <-autopilots.C:
				a.RunDueAutopilots(a.Shutdown)
				// Orca Automations：定时 / 一次性等待到点各触发一次。
				a.RunDueAutomations(a.Shutdown)
			}
		}
	}()
}

func (a *Service) DetectBaselineChange(run Run) {
	if run.Status != "completed" {
		return
	}
	_ = a.Update(func(data *Data) error {
		detectBaselineChange(data, run)
		return nil
	})
}

func detectBaselineChange(data *Data, run Run) {
	if run.Status != "completed" {
		return
	}
	for _, other := range data.Runs {
		if other.ID == run.ID || other.Status != "completed" || other.Space != run.Space {
			continue
		}
		if other.Intent.Type != run.Intent.Type {
			continue
		}
		if other.Intent.Title != run.Intent.Title {
			continue
		}
		rerun := Rerun{ID: id(), RunID: other.ID, Reason: "baseline_change", FromNode: "understand", Status: "pending", Space: other.Space, Created: time.Now().UTC()}
		data.Reruns[rerun.ID] = rerun
		appendLog(data, other.ID, "", "baseline", "检测到同类基线变更，建议重跑")
		return
	}
}
