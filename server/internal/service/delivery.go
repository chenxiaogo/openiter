package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

func (a *Service) EnsureArtifacts(run Run) error {
	return a.Update(func(d *Data) error {
		ensureArtifacts(d, run)
		return nil
	})
}

func ensureArtifacts(d *Data, run Run) {
	if latest, exists := d.Runs[run.ID]; exists && !latest.Updated.Equal(run.Updated) {
		return
	}
	if d.Artifacts == nil {
		d.Artifacts = map[string]Artifact{}
	}
	for _, step := range run.Steps {
		if step.Status != "completed" || step.Output == "" {
			continue
		}
		key := run.ID + "|" + step.ID
		sum := sha256.Sum256([]byte(step.Output))
		checksum := hex.EncodeToString(sum[:8])
		if existing, exists := d.Artifacts[key]; exists && existing.Checksum == checksum {
			continue
		}
		kind := step.Kind
		if step.Kind == "agent" {
			kind = "spec"
		}
		path := step.ID + ".md"
		if step.Kind == "deploy" {
			path = "deployment/" + run.Environment + ".json"
			kind = "snapshot"
		}
		if step.Kind == "post-test" {
			path = "tests/report.md"
			kind = "test"
		}
		d.Artifacts[key] = Artifact{ID: key, RunID: run.ID, Node: step.ID, Kind: kind, Path: path, Checksum: checksum, Size: len(step.Output), Space: run.Space, Created: time.Now().UTC()}
	}
}

func (a *Service) EnsureDraftPR(run Run) error {
	return a.Update(func(d *Data) error {
		EnsureDraftPR(d, run)
		return nil
	})
}

func EnsureDraftPR(d *Data, run Run) {
	var evidence []string
	for _, step := range run.Steps {
		if step.Kind != "agent" || step.Status != "completed" || step.Output == "" {
			continue
		}
		evidence = append(evidence, fmt.Sprintf("## %s\n\n%s", step.Name, step.Output))
	}
	if len(evidence) == 0 || d.DraftPRs[run.ID].ID != "" {
		return
	}
	branch := "work/" + run.ID
	stamp := time.Now().UTC()
	d.DraftPRs[run.ID] = DraftPR{ID: run.ID, RunID: run.ID, Branch: branch, SessionLog: strings.Join(evidence, "\n\n"), Status: "draft", Evidence: []string{branch}, Space: run.Space, Created: stamp, Updated: stamp}
}

func (a *Service) RecordDeployment(run Run, step Step, status string) error {
	return a.Update(func(d *Data) error {
		RecordDeployment(d, run, step, status)
		return nil
	})
}

func RecordDeployment(d *Data, run Run, step Step, status string) {
	env := d.Configs[run.Environment]
	key := run.ID + "|" + step.ID
	item := Deployment{ID: key, RunID: run.ID, Job: env.Job, Version: run.ID, Env: run.Environment, Status: status, Space: run.Space, Started: step.Started, Finished: step.Finished}
	previous := make([]Deployment, 0, len(d.Deployments))
	for _, deployment := range d.Deployments {
		if deployment.Space == run.Space {
			previous = append(previous, deployment)
		}
	}
	item.RollbackTo = RollbackToVersion(previous, item)
	d.Deployments[key] = item
}

// Audit 写一条审计记录。传入请求 context 时，记录会暂存到请求追踪器，
// 等中间件捕获到响应内容后统一落库；没有 context 的后台任务仍立即写入。
func (a *Service) Audit(actor, action, target, detail, space string, ctxs ...context.Context) {
	for _, ctx := range ctxs {
		if trace := RequestTraceFrom(ctx); trace != nil {
			trace.AddPendingAudit(PendingAudit{Actor: actor, Action: action, Target: target, Detail: detail, Space: space})
			return
		}
	}
	a.writeAudit(Audit{Actor: actor, Action: action, Target: target, Detail: detail, Space: space}, nil)
}

// FlushRequestTrace 把请求期间暂存的审计项连同 HTTP 上下文一次性落库。
func (a *Service) FlushRequestTrace(trace *RequestTrace) {
	if trace == nil {
		return
	}
	for _, pending := range trace.takePending() {
		item := Audit{Actor: pending.Actor, Action: pending.Action, Target: pending.Target, Detail: pending.Detail, Space: pending.Space}
		a.writeAudit(item, trace)
	}
}

func (a *Service) writeAudit(item Audit, trace *RequestTrace) {
	_ = a.Update(func(d *Data) error {
		if d.Audits == nil {
			d.Audits = map[string]Audit{}
		}
		orgID := ""
		if profile, ok := d.UserProfiles[item.Actor]; ok {
			orgID = profile.OrgID
		}
		item.ID = id()
		item.OrgID = orgID
		item.At = time.Now().UTC()
		if trace != nil {
			item.IP = trace.IP
			item.Method = trace.Method
			item.Path = trace.Path
			item.Query = trace.Query
			item.Request = trace.Request
			item.Response = trace.Response
			item.Status = trace.Status
			item.DurationMS = trace.Duration
		}
		d.Audits[item.ID] = item
		// 审计记录只留最近 5000 条，防止长期运行把状态文件撑大。
		const maxAudits = 5000
		if len(d.Audits) > maxAudits {
			keys := make([]string, 0, len(d.Audits))
			for key := range d.Audits {
				keys = append(keys, key)
			}
			sort.Slice(keys, func(i, j int) bool { return d.Audits[keys[i]].At.Before(d.Audits[keys[j]].At) })
			for _, key := range keys[:len(keys)-maxAudits] {
				delete(d.Audits, key)
			}
		}
		return nil
	})
}

func GateAllowedWith(run Run, step Step, configured map[string]GatePolicy) bool {
	policies := configured
	if len(policies) == 0 {
		policies = map[string]GatePolicy{}
		for _, policy := range GatePolicies() {
			policies[policy.ID] = policy
		}
	}
	for _, policy := range policies {
		if policy.ID != step.ID {
			continue
		}
		if strings.Contains(policy.WhenExpr, "P0,P1") && slices.Contains([]string{"P2", "P3"}, run.Intent.Priority) {
			return policy.AutoPassAllowed
		}
		if policy.Priority != "" && run.Intent.Priority != "" && !slices.Contains(strings.Split(policy.Priority, ","), run.Intent.Priority) {
			return policy.AutoPassAllowed
		}
	}
	return true
}

func (a *Service) GateAllowed(run Run, step Step) bool {
	data, err := a.Data()
	if err != nil {
		return false
	}
	return GateAllowedWith(run, step, data.GatePolicies)
}
