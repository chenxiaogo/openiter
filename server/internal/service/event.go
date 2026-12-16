package service

import (
	"errors"
	"time"
)

// EventPayload 是事件规则接收的通用事件载荷。
type EventPayload struct {
	EventID     string `json:"event_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Priority    string `json:"priority"`
	Source      string `json:"source"`
	Evidence    string `json:"evidence"`
	Acceptance  string `json:"acceptance"`
}

// IngestEvent 幂等接收事件并自动建单。返回 status（accepted/duplicate）、runID 与错误。
func (s *Service) IngestEvent(ruleID string, payload EventPayload) (string, string, error) {
	var run Run
	duplicate := false
	err := s.Update(func(d *Data) error {
		rule := d.EventRules[ruleID]
		if rule.ID == "" || !rule.Enabled || (rule.Space == "" && !s.Demo) {
			return errors.New("事件规则未启用或未绑定工作空间")
		}
		if record, exists := d.Events[ruleID+"|"+payload.EventID]; exists {
			run.ID = record.RunID
			duplicate = true
			return nil
		}
		space := rule.Space
		if space == "" {
			space = "研发体验空间"
		}
		intent := Intent{Title: payload.Title, Description: payload.Description, Type: rule.Type, Priority: payload.Priority, Source: payload.EventID, Evidence: payload.Evidence, Acceptance: payload.Acceptance}
		if intent.Priority == "" {
			intent.Priority = rule.Priority
		}
		if intent.Priority == "" {
			intent.Priority = "P2"
		}
		run = Run{ID: "run-" + id(), Owner: "event:" + ruleID, Space: space, Environment: rule.Environment, Workflow: rule.WorkflowID, Intent: intent, Status: "running", Mode: "live", Created: time.Now().UTC(), Events: []Event{}, Decisions: []Decision{}}
		if s.Demo {
			run.Mode = "demo"
		}
		flow, exists := d.Workflows[rule.WorkflowID]
		if !exists {
			return errors.New("工作流不存在")
		}
		if flow.Type != rule.Type {
			return errors.New("事件类型与工作流不一致")
		}
		resolved, resolveErr := ResolveNodes(flow.Nodes, d.Configs)
		if resolveErr != nil {
			return resolveErr
		}
		for _, node := range resolved {
			status := "pending"
			if node.Optional {
				status = "skipped"
			}
			run.Steps = append(run.Steps, Step{Node: node, Status: status})
		}
		if err := EnforceDeployment(&run, d.Configs); err != nil {
			return err
		}
		// Update 已持有写锁，这里直接用回调内的数据，避免二次读 Store 自锁。
		if err := BindWorkflowWorkspaceFrom(d, &run, ""); err != nil {
			return err
		}
		run.Record("", "事件 "+payload.EventID+" 自动建单")
		d.Runs[run.ID] = run
		d.Events[ruleID+"|"+payload.EventID] = EventRecord{ID: payload.EventID, Source: rule.Source, RuleID: ruleID, Subject: payload.Title, RunID: run.ID, Status: "accepted", At: time.Now().UTC()}
		rule.LastEvent = payload.EventID
		d.EventRules[ruleID] = rule
		return nil
	})
	if err != nil {
		return "", "", err
	}
	if duplicate {
		return "duplicate", run.ID, nil
	}
	return "accepted", run.ID, nil
}
