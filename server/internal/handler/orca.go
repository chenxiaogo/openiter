package handler

import (
	"net/http"
	"time"

	"openiter/internal/model"
	"openiter/internal/service"
)

// Orca 能力接口：Automations、Artifacts、Design Mode、Split Anything、diff 行内批注。

// ---------- Automations ----------

func (a *Handler) workAutomations(w http.ResponseWriter, r *http.Request) {
	list, err := a.WorkAutomations(actor(r))
	if err != nil {
		fail(w, 500, "读取自动化失败")
		return
	}
	send(w, 200, list)
}

func (a *Handler) saveWorkAutomation(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var item model.WorkAutomation
	if !read(w, r, &item) {
		return
	}
	saved, err := a.SaveWorkAutomation(actor(r), r.PathValue("id"), item)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, saved)
}

func (a *Handler) deleteWorkAutomation(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	if err := a.DeleteWorkAutomation(actor(r), r.PathValue("id")); err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

func (a *Handler) workAutomationRuns(w http.ResponseWriter, r *http.Request) {
	list, err := a.WorkAutomationRuns(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, list)
}

// triggerWorkAutomation 手动触发一次自动化运行。
func (a *Handler) triggerWorkAutomation(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	run, err := a.TriggerWorkAutomation(r.Context(), actor(r), r.PathValue("id"), "manual", "")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, http.StatusAccepted, run)
}

// publicAutomationWebhook 由外部系统调用：密钥在路径里，不需要登录会话。
func (a *Handler) publicAutomationWebhook(w http.ResponseWriter, r *http.Request) {
	payload := r.URL.Query().Get("payload")
	run, err := a.TriggerWorkAutomationWebhook(r.Context(), r.PathValue("id"), r.PathValue("key"), payload)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, http.StatusAccepted, run)
}

// ---------- Artifacts ----------

func (a *Handler) workArtifacts(w http.ResponseWriter, r *http.Request) {
	list, err := a.WorkArtifacts(actor(r), r.URL.Query().Get("issueId"))
	if err != nil {
		fail(w, 500, "读取产物失败")
		return
	}
	send(w, 200, list)
}

func (a *Handler) saveWorkArtifact(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var item model.WorkArtifact
	if !read(w, r, &item) {
		return
	}
	saved, err := a.SaveWorkArtifact(actor(r), r.PathValue("id"), item)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, saved)
}

// shareWorkArtifact 生成分享链接，返回带 token 的路径。
func (a *Handler) shareWorkArtifact(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	artifact, err := a.ShareWorkArtifact(actor(r), r.PathValue("id"), 7*24*time.Hour)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, map[string]string{
		"token": artifact.ShareToken,
		"url":   "/public/artifacts/" + artifact.ShareToken,
	})
}

// publicWorkArtifact 匿名访问分享产物：只读，过期即失效。
func (a *Handler) publicWorkArtifact(w http.ResponseWriter, r *http.Request) {
	artifact, err := a.PublicWorkArtifact(r.PathValue("token"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	w.Header().Set("Content-Type", artifact.ContentType+"; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// 产物是用户内容：禁止脚本执行与外部资源加载，避免 XSS。
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(artifact.Content))
}

// ---------- Design Mode ----------

func (a *Handler) workElements(w http.ResponseWriter, r *http.Request) {
	list, err := a.WorkElements(actor(r), r.URL.Query().Get("issueId"))
	if err != nil {
		fail(w, 500, "读取页面元素失败")
		return
	}
	send(w, 200, list)
}

func (a *Handler) saveWorkElement(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var item model.WorkElement
	if !read(w, r, &item) {
		return
	}
	saved, err := a.SaveWorkElement(actor(r), r.PathValue("id"), item)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, saved)
}

// ---------- Split Anything ----------

func (a *Handler) workLayouts(w http.ResponseWriter, r *http.Request) {
	list, err := a.WorkLayouts(actor(r), r.URL.Query().Get("issueId"))
	if err != nil {
		fail(w, 500, "读取分屏布局失败")
		return
	}
	send(w, 200, list)
}

func (a *Handler) saveWorkLayout(w http.ResponseWriter, r *http.Request) {
	// 布局是团队共享的协作配置，写操作必须校验权限：此前完全没有校验，
	// 任何登录用户都能改别人保存的布局。
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var item model.WorkLayout
	if !read(w, r, &item) {
		return
	}
	saved, err := a.SaveWorkLayout(actor(r), r.PathValue("id"), item)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, saved)
}

func (a *Handler) deleteWorkLayout(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	if err := a.DeleteWorkLayout(actor(r), r.PathValue("id")); err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// ---------- 工具直调 ----------

// orcaTools 返回可直调的本地工具目录。
func (a *Handler) orcaTools(w http.ResponseWriter, r *http.Request) {
	send(w, 200, a.OrcaTools())
}

// runOrcaTool 直调本地 opencode：小超时，结果不入库。
func (a *Handler) runOrcaTool(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var in service.OrcaToolCall
	if !read(w, r, &in) {
		return
	}
	result, err := a.RunOrcaTool(r.Context(), actor(r), in)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, result)
}

// orcaProjectStatus 读取项目分支与未提交改动数。
func (a *Handler) orcaProjectStatus(w http.ResponseWriter, r *http.Request) {
	summary, err := a.OrcaProjectStatus(actor(r), r.URL.Query().Get("projectId"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, summary)
}

// promoteOrcaToolResult 把工具输出转正为 Issue 或产物，进入正式流程。
func (a *Handler) promoteOrcaTool(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var req struct {
		Result service.OrcaToolResult `json:"result"`
		Target string                 `json:"target"`
	}
	if !read(w, r, &req) {
		return
	}
	id, err := a.PromoteOrcaToolResult(r.Context(), actor(r), req.Result, req.Target)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, map[string]string{"id": id})
}

// ---------- diff 行内批注 ----------

func (a *Handler) workReviewComments(w http.ResponseWriter, r *http.Request) {
	list, err := a.WorkReviewComments(actor(r), r.URL.Query().Get("issueId"), r.URL.Query().Get("worktreeId"))
	if err != nil {
		fail(w, 500, "读取批注失败")
		return
	}
	send(w, 200, list)
}

func (a *Handler) addWorkReviewComment(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "pr:review") {
		return
	}
	var item model.WorkReviewComment
	if !read(w, r, &item) {
		return
	}
	saved, err := a.AddWorkReviewComment(actor(r), r.PathValue("id"), item)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, saved)
}

func (a *Handler) resolveWorkReviewComment(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "pr:review") {
		return
	}
	if err := a.ResolveWorkReviewComment(actor(r), r.PathValue("id")); err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// sendReviewComments 把未处理批注回传给执行器，形成「审阅 → 修复」闭环。
func (a *Handler) sendReviewComments(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "pr:review") {
		return
	}
	comment, err := a.SendReviewCommentsToAgent(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, comment)
}
