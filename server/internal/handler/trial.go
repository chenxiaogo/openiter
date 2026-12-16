package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
)

// trialRun 在编排画布上「试运行」一次工作流：只跑 Agent 节点，不产生正式运行记录。
func (a *Handler) trialRun(w http.ResponseWriter, r *http.Request) {
	var req TrialRequest
	if !read(w, r, &req) {
		return
	}
	user := actor(r)
	if !a.HasPermission(user, "work:create") {
		fail(w, 403, "缺少权限：work:create")
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取工作流失败")
		return
	}
	if r.Header.Get("Accept") == "application/x-ndjson" {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		controller := http.NewResponseController(w)
		encoder := json.NewEncoder(w)
		write := func(event string, payload any) {
			if ctx.Err() != nil {
				return
			}
			if encoder.Encode(map[string]any{"event": event, "data": payload}) != nil || controller.Flush() != nil {
				cancel()
			}
		}
		result, err := a.TrialWithProgress(ctx, data, req, func(step TrialStep) { write("step", step) })
		if err != nil {
			write("error", err.Error())
			return
		}
		write("result", result)
		return
	}
	result, err := a.Trial(r.Context(), data, req, user.Name)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, result)
}

// trialSets 返回当前空间可复用的测试集。
func (a *Handler) trialSets(w http.ResponseWriter, r *http.Request) {
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取测试集失败")
		return
	}
	user := actor(r)
	items := make([]TrialTestSet, 0, len(data.TrialSets))
	for _, item := range data.TrialSets {
		if item.Space != "" && item.Space != user.Space {
			continue
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Created.After(items[j].Created) })
	send(w, 200, items)
}

// saveTrialSet 新建或覆盖一个测试集（按 ID 幂等）。
func (a *Handler) saveTrialSet(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var req TrialTestSet
	if !read(w, r, &req) {
		return
	}
	user := actor(r)
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || strings.TrimSpace(req.Input) == "" {
		fail(w, 400, "请填写测试集名称与输入")
		return
	}
	if req.ID == "" {
		req.ID = "trial-set-" + id()
	} else if !ValidID.MatchString(req.ID) {
		fail(w, 400, "测试集 ID 无效")
		return
	}
	var saved TrialTestSet
	err := a.Update(func(data *Data) error {
		if existing, exists := data.TrialSets[req.ID]; exists && existing.Space != "" && existing.Space != user.Space {
			return errors.New("无权修改该测试集")
		}
		saved = req
		saved.Space = user.Space
		saved.OrgID = user.OrgID
		saved.Owner = user.Name
		if saved.Created.IsZero() {
			saved.Created = time.Now().UTC()
		}
		data.TrialSets[saved.ID] = saved
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, saved)
}

// deleteTrialSet 删除测试集。
func (a *Handler) deleteTrialSet(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	user := actor(r)
	key := r.PathValue("id")
	err := a.Update(func(data *Data) error {
		item, exists := data.TrialSets[key]
		if !exists {
			return errors.New("测试集不存在")
		}
		if item.Space != "" && item.Space != user.Space {
			return errors.New("无权删除该测试集")
		}
		delete(data.TrialSets, key)
		return nil
	})
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, map[string]string{"id": key})
}
