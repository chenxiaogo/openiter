package handler

import (
	"errors"
	"net/http"
	"slices"
	"time"
)

func (a *Handler) manageDraft(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if !read(w, r, &req) {
		return
	}
	user := actor(r)
	if !slices.Contains([]string{"reviewed", "merged"}, req.Decision) {
		fail(w, 400, "无效决定")
		return
	}
	if !a.HasPermission(user, "pr:review") {
		fail(w, 403, "缺少权限：pr:review")
		return
	}
	var result DraftPR
	err := a.Update(func(d *Data) error {
		item := d.DraftPRs[r.PathValue("id")]
		if item.ID == "" || item.Status != "draft" {
			return errors.New("草稿 PR 不存在或已处理")
		}
		if d.Runs[item.RunID].Owner == user.Name {
			return errors.New("AI 产物不能由发起人自批")
		}
		item.Status = req.Decision
		item.Approver = user.Name
		item.Updated = time.Now().UTC()
		if req.Reason != "" {
			item.GateResult = req.Reason
		}
		d.DraftPRs[item.ID] = item
		result = item
		return nil
	})
	if err != nil {
		fail(w, 409, err.Error())
		return
	}
	a.Audit(user.Name, "draft_pr."+req.Decision, result.ID, req.Reason, result.Space, r.Context())
	send(w, 200, result)
}

func (a *Handler) saveGatePolicy(w http.ResponseWriter, r *http.Request) {
	if actor(r).Role != "admin" {
		fail(w, 403, "管理员才能配置闸门策略")
		return
	}
	var policy GatePolicy
	if !read(w, r, &policy) {
		return
	}
	if !ValidID.MatchString(policy.ID) || policy.ID != r.PathValue("id") || !slices.Contains([]string{"g1", "g2", "cr"}, policy.ID) {
		fail(w, 400, "闸门策略无效")
		return
	}
	_ = a.Update(func(d *Data) error {
		if d.GatePolicies == nil {
			d.GatePolicies = map[string]GatePolicy{}
		}
		d.GatePolicies[policy.ID] = policy
		return nil
	})
	a.Audit(actor(r).Name, "gate_policy.save", policy.ID, policy.WhenExpr, "", r.Context())
	send(w, 200, policy)
}
