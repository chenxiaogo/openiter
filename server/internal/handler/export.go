package handler

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"openiter/internal/model"
)

func (a *Handler) exportSkillIDs(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	agentID := r.URL.Query().Get("agent")
	if agentID == "" {
		return nil, true
	}
	if !a.requirePermission(w, r, "agent:view") {
		return nil, false
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取智能体配置失败")
		return nil, false
	}
	scopeDataForUser(&data, actor(r))
	agent := data.Configs[agentID]
	if agent.Kind != "agent" {
		fail(w, 404, "智能体不存在或不可见")
		return nil, false
	}
	if len(agent.SkillIDs) == 0 {
		fail(w, 400, "请先给该智能体绑定技能")
		return nil, false
	}
	return agent.SkillIDs, true
}

func (a *Handler) exportTargets(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:view") {
		return
	}
	send(w, 200, model.ExportTargets())
}

func (a *Handler) exportPreview(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:view") {
		return
	}
	skillIDs, ok := a.exportSkillIDs(w, r)
	if !ok {
		return
	}
	bundle, err := a.ExportBundle(r.PathValue("target"), skillIDs...)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, bundle)
}

func (a *Handler) exportProject(w http.ResponseWriter, r *http.Request, id, dir, device string, remote bool) (model.LocalProject, bool) {
	project, err := a.ExportProject(actor(r), id)
	if err != nil {
		fail(w, 400, err.Error())
		return model.LocalProject{}, false
	}
	if (project.DeviceID != "") != remote || (device != "" && device != project.DeviceID) || (dir != "" && dir != project.ProjectDir) {
		fail(w, 409, "项目的安装位置已变更，请刷新后重新选择")
		return model.LocalProject{}, false
	}
	return project, true
}

func (a *Handler) exportDispatch(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:edit") {
		return
	}
	var req struct {
		ProjectID    string `json:"projectId"`
		DeviceID     string `json:"deviceId"`
		Scope        string `json:"scope"`
		ProjectDir   string `json:"projectDir"`
		QueueOffline bool   `json:"queueOffline"`
		Protect      bool   `json:"protect"`
	}
	if !read(w, r, &req) {
		return
	}
	if req.ProjectID != "" {
		project, ok := a.exportProject(w, r, req.ProjectID, req.ProjectDir, req.DeviceID, true)
		if !ok {
			return
		}
		req.Scope, req.ProjectDir, req.DeviceID = "project", project.ProjectDir, project.DeviceID
	}
	if req.DeviceID == "" {
		fail(w, 400, "请选择本机代理")
		return
	}
	skillIDs, ok := a.exportSkillIDs(w, r)
	if !ok {
		return
	}
	bundle, err := a.ExportBundle(r.PathValue("target"), skillIDs...)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	req.Scope = strings.ToLower(strings.TrimSpace(req.Scope))
	req.ProjectDir = strings.TrimSpace(req.ProjectDir)
	if req.Scope == "" {
		req.Scope = "user"
	}
	root := "~"
	switch req.Scope {
	case "project":
		if req.ProjectDir == "" {
			fail(w, 400, "请输入目标电脑上的项目绝对路径")
			return
		}
		root = req.ProjectDir
	case "user":
	default:
		fail(w, 400, "安装范围无效")
		return
	}
	user := actor(r)
	if req.Protect && req.Scope != "project" {
		fail(w, 400, "仅项目目录支持配置保护")
		return
	}
	if req.QueueOffline || req.Protect {
		job, queueErr := a.QueueExport(user, req.DeviceID, req.Scope, req.ProjectDir, req.Protect, bundle)
		if queueErr != nil {
			fail(w, 409, queueErr.Error())
			return
		}
		go a.DrainExportQueue(user, req.DeviceID)
		send(w, http.StatusAccepted, job)
		return
	}
	installed, err := AgentHub.AgentInstall(user, req.DeviceID, bundle.Target, req.Scope, req.ProjectDir, bundle.Files)
	if len(installed) > 0 {
		a.Audit(user.Name, "export.dispatch", bundle.Target, fmt.Sprintf("%s · %s · %d 个文件", req.DeviceID, root, len(installed)), user.Space, r.Context())
	}
	if err != nil {
		if len(installed) > 0 {
			err = fmt.Errorf("已写入 %d 个文件，后续下发失败：%w", len(installed), err)
		}
		fail(w, 502, err.Error())
		return
	}
	send(w, 200, model.InstallResult{Target: bundle.Target, TargetName: bundle.TargetName, Scope: req.Scope, Root: root, Files: installed, Warnings: bundle.Warnings})
}

func (a *Handler) exportQueue(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:view") {
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取下发队列失败")
		return
	}
	user := actor(r)
	jobs := []model.ConfigDispatch{}
	for _, job := range data.ExportQueue {
		if job.Owner == user.Name && job.Space == user.Space {
			job.Files = nil
			jobs = append(jobs, job)
		}
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].Created.After(jobs[j].Created) })
	send(w, 200, jobs)
}

func (a *Handler) cancelExport(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:edit") {
		return
	}
	user := actor(r)
	jobID := r.PathValue("id")
	if err := a.CancelExport(user, jobID); err != nil {
		fail(w, 409, err.Error())
		return
	}
	a.Audit(user.Name, "export.queue.cancel", jobID, "", user.Space, r.Context())
	send(w, 200, map[string]bool{"ok": true})
}

func (a *Handler) installExport(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:edit") {
		return
	}
	var req struct {
		ProjectID  string `json:"projectId"`
		Scope      string `json:"scope"`
		ProjectDir string `json:"projectDir"`
	}
	if r.ContentLength > 0 && !read(w, r, &req) {
		return
	}
	if req.ProjectID != "" {
		project, ok := a.exportProject(w, r, req.ProjectID, req.ProjectDir, "", false)
		if !ok {
			return
		}
		req.Scope, req.ProjectDir = "project", project.ProjectDir
	}
	target := r.PathValue("target")
	skillIDs, ok := a.exportSkillIDs(w, r)
	if !ok {
		return
	}
	result, err := a.InstallExport(target, req.Scope, req.ProjectDir, skillIDs...)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "export.install", target, result.Scope, "", r.Context())
	send(w, 200, result)
}

func (a *Handler) exportDownload(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:view") {
		return
	}
	skillIDs, ok := a.exportSkillIDs(w, r)
	if !ok {
		return
	}
	name, data, err := a.ExportZip(r.PathValue("target"), skillIDs...)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}
