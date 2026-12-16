package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// workPulse 是侧栏角标与指标条的轻量摘要接口：前端常驻订阅 /api/work/events，
// 收到变更信号后调用它拿最新数字，避免每次刷新整份 bootstrap。
func (a *Handler) workPulse(w http.ResponseWriter, r *http.Request) {
	pulse, err := a.WorkPulseSummary(actor(r))
	if err != nil {
		fail(w, 500, "读取实时摘要失败")
		return
	}
	send(w, 200, pulse)
}

// workEvents 是工作区级 SSE：数据一有写入就推一次摘要，前端据此刷新角标、
// 收件箱与指标。与 /api/runs/{id}/events 的区别是它不绑定单次运行，
// 关掉详情页也仍然有效，这正是「侧栏数字不动」的根因修复。
func (a *Handler) workEvents(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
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
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, body); err != nil {
			return false
		}
		return controller.Flush() == nil
	}

	changes, unsubscribe := a.SubscribePulse()
	defer unsubscribe()

	// 首帧立刻给一份摘要：前端连上就有数字，不必等下一次写入。
	last := uint64(0)
	push := func(force bool) bool {
		pulse, err := a.WorkPulseSummary(user)
		if err != nil {
			return true
		}
		if !force && pulse.Version == last {
			return true
		}
		last = pulse.Version
		return emit("pulse", pulse)
	}
	if !push(true) {
		return
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	// 兜底轮询：万一某次写入没有经过 Service.Update（例如启动迁移），
	// 靠这个 ticker 让摘要与真实数据重新对齐。
	resync := time.NewTicker(15 * time.Second)
	defer resync.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-changes:
			if !push(false) {
				return
			}
		case <-resync.C:
			if !push(false) {
				return
			}
		case <-heartbeat.C:
			if !emit("ping", struct{}{}) {
				return
			}
		}
	}
}
