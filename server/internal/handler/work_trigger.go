package handler

import (
	"io"
	"net/http"

	"openiter/internal/service"
)

// ---------- 渠道建单（对齐 Multica channel triggers） ----------

// workChannelTriggers 返回接入规则列表（密钥只在详情/重置后返回，列表也带 key 便于复制 URL）。
func (a *Handler) workChannelTriggers(w http.ResponseWriter, r *http.Request) {
	list, err := a.WorkChannelTriggers(actor(r))
	if err != nil {
		fail(w, 500, "读取渠道接入失败")
		return
	}
	send(w, 200, list)
}

func (a *Handler) saveWorkChannelTrigger(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:edit") {
		return
	}
	var in service.WorkChannelTriggerInput
	if !read(w, r, &in) {
		return
	}
	item, err := a.SaveWorkChannelTrigger(actor(r), r.PathValue("id"), in, false)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work_trigger.save", item.ID, item.Name, actor(r).Space, r.Context())
	send(w, 200, item)
}

func (a *Handler) deleteWorkChannelTrigger(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:edit") {
		return
	}
	if err := a.DeleteWorkChannelTrigger(actor(r), r.PathValue("id")); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work_trigger.delete", r.PathValue("id"), "", actor(r).Space, r.Context())
	send(w, 200, map[string]bool{"ok": true})
}

func (a *Handler) rotateWorkChannelTriggerKey(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:edit") {
		return
	}
	item, err := a.RotateWorkChannelTriggerKey(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "work_trigger.rotate", item.ID, "", actor(r).Space, r.Context())
	send(w, 200, item)
}

// publicWorkTriggerWebhook 外部系统建单入口：密钥在路径里，不需要登录会话。
// 载荷支持直接 JSON 或 {"payload":"{...json...}"} 包装（IM 机器人转发场景）。
// 来源识别：X-OpenIter-Source 头 > 查询参数 source > "webhook"。
func (a *Handler) publicWorkTriggerWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		fail(w, 400, "读取建单请求失败")
		return
	}
	source := r.Header.Get("X-OpenIter-Source")
	if source == "" {
		source = r.URL.Query().Get("source")
	}
	issue, err := a.TriggerWorkIssueViaWebhook(r.Context(), r.PathValue("id"), r.PathValue("key"), body, source)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, http.StatusCreated, map[string]string{"issueId": issue.ID, "title": issue.Title, "state": issue.State})
}
