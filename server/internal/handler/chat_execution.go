package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"openiter/internal/model"
	"openiter/internal/service"
)

func (a *Handler) startChatExecution(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var req service.ChatExecutionRequest
	if !readWithLimit(w, r, &req, 64<<20) {
		return
	}
	execution, err := a.StartChatExecution(r.Context(), actor(r), req)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, http.StatusAccepted, execution)
}

func (a *Handler) getChatExecution(w http.ResponseWriter, r *http.Request) {
	execution, err := a.ChatExecution(actor(r), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, service.ErrChatExecutionNotFound) {
			fail(w, 404, err.Error())
		} else {
			fail(w, 500, "读取执行状态失败")
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	send(w, 200, execution)
}

// chatExecutionDiff 返回执行中的实时工作区改动，前端轮询它边跑边看像 git 一样的 diff。
func (a *Handler) chatExecutionDiff(w http.ResponseWriter, r *http.Request) {
	diff := a.ChatExecutionLiveDiff(actor(r), r.PathValue("id"))
	w.Header().Set("Cache-Control", "no-store")
	send(w, 200, diff)
}

func (a *Handler) chatExecutionEvents(w http.ResponseWriter, r *http.Request) {
	user, key := actor(r), r.PathValue("id")
	execution, err := a.ChatExecution(user, key)
	if err != nil {
		if errors.Is(err, service.ErrChatExecutionNotFound) {
			fail(w, 404, err.Error())
		} else {
			fail(w, 500, "读取执行进展失败")
		}
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	emit := func(event string, value any) bool {
		body, err := json.Marshal(value)
		if err != nil {
			return false
		}
		_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
		defer controller.SetWriteDeadline(time.Time{})
		_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, body)
		return err == nil && controller.Flush() == nil
	}
	if !emit("ready", struct{}{}) {
		return
	}
	heartbeat := time.NewTicker(12 * time.Second)
	defer heartbeat.Stop()
	var version uint64
	var nextProgress time.Time
	observe := a.ObserveChatExecutionProgress(key)
	for {
		var changed <-chan struct{}
		var retry <-chan time.Time
		if observe != nil {
			snapshot, updates := observe(version)
			changed = updates
			if snapshot.Version > version {
				if !emit("progress", snapshot) {
					return
				}
				version = snapshot.Version
				nextProgress = time.Now().Add(40 * time.Millisecond)
			}
		}
		if changed == nil {
			if execution.Status == "running" {
				execution, err = a.ChatExecution(user, key)
				if err != nil {
					return
				}
			}
			if execution.Status != "running" {
				emit("done", map[string]string{"status": execution.Status})
				return
			}
			if observe != nil {
				return
			}
			// The execution row can become visible just before its progress buffer is registered.
			retry = time.After(100 * time.Millisecond)
		}
		select {
		case <-r.Context().Done():
			return
		case <-changed:
			if delay := time.Until(nextProgress); delay > 0 {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(delay):
				}
			}
		case <-retry:
			observe = a.ObserveChatExecutionProgress(key)
		case <-heartbeat.C:
			if !emit("ping", struct{}{}) {
				return
			}
			continue
		}
	}
}

func (a *Handler) stopChatExecution(w http.ResponseWriter, r *http.Request) {
	if err := a.StopChatExecution(actor(r), r.PathValue("id")); err != nil {
		if errors.Is(err, service.ErrChatExecutionNotFound) {
			fail(w, 404, err.Error())
		} else {
			fail(w, 500, "停止执行失败")
		}
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

func (a *Handler) streamChatExecution(w http.ResponseWriter, r *http.Request, req service.ChatExecutionRequest) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	user := actor(r)
	execution, err := a.StartChatExecution(r.Context(), user, req)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	emit := func(event string, value any) {
		body, _ := json.Marshal(value)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, body)
		_ = http.NewResponseController(w).Flush()
	}
	data, err := a.Data()
	if err != nil {
		emit("error", map[string]string{"detail": "任务已受理，暂时无法读取会话"})
		return
	}
	emit("session", data.Sessions[execution.SessionID])
	emit("executor", execution)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for execution.Status == "running" {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			emit("ping", struct{}{})
		case <-ticker.C:
			execution, err = a.ChatExecution(user, execution.ID)
			if err != nil {
				emit("error", map[string]string{"detail": "暂时无法读取执行状态"})
				return
			}
		}
	}
	data, err = a.Data()
	if err == nil {
		for _, message := range data.Messages[execution.SessionID] {
			if message.ID == model.ChatExecutionReplyID(execution.ID) {
				emit("answer", map[string]string{"content": message.Content, "executor": execution.Executor})
				break
			}
		}
	}
	if execution.Error != "" {
		emit("error", map[string]string{"detail": execution.Error})
	}
	emit("done", map[string]any{"sessionId": execution.SessionID, "error": execution.Status != "completed"})
}
