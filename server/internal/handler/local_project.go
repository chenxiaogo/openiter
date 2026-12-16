package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"openiter/internal/service"
)

// localProjects 返回当前用户可见的本机研发项目，附带 Git / 可达性探测结果。
func (a *Handler) localProjects(w http.ResponseWriter, r *http.Request) {
	items, err := a.LocalProjects(actor(r))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	send(w, 200, items)
}

// saveLocalProject 登记或更新本机项目目录。
func (a *Handler) saveLocalProject(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var input struct {
		ID               string   `json:"id"`
		Name             string   `json:"name"`
		ProjectDir       string   `json:"projectDir"`
		TestCommand      []string `json:"testCommand"`
		PlaywrightConfig string   `json:"playwrightConfig"`
		Aliases          []string `json:"aliases"`
		DeviceID         string   `json:"deviceId"`
		OrgID            string   `json:"orgId"`
	}
	if !read(w, r, &input) {
		return
	}
	project, err := a.SaveLocalProject(actor(r), service.LocalProjectInput{
		ID: input.ID, Name: input.Name, ProjectDir: input.ProjectDir,
		TestCommand: input.TestCommand, PlaywrightConfig: input.PlaywrightConfig,
		Aliases: input.Aliases, DeviceID: input.DeviceID, OrgID: input.OrgID,
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, project)
}

// deleteLocalProject 移除项目登记，不删除研发机上的目录。
func (a *Handler) deleteLocalProject(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	if err := a.DeleteLocalProject(actor(r), r.PathValue("id")); err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// browseLocalDir 列出服务所在主机的目录树，供前端「选择项目路径」逐层点选。
func (a *Handler) browseLocalDir(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	listing, err := service.BrowseLocalDir(r.URL.Query().Get("path"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, listing)
}

// localTools 探测本机研发依赖（OpenCode / Git / Node / npm）的就绪状态。
func (a *Handler) localTools(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	send(w, 200, service.LocalToolStatus(ctx))
}

// installLocalTool 在服务所在机器上安装缺失的研发依赖。
func (a *Handler) installLocalTool(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "work:create") {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !read(w, r, &req) {
		return
	}
	output, err := service.InstallLocalTool(r.Context(), strings.TrimSpace(req.Name))
	a.Audit(actor(r).Name, "local_tool.install", req.Name, errMsg(err), actor(r).Space, r.Context())
	if err != nil {
		fail(w, 500, err.Error()+"："+output)
		return
	}
	send(w, 200, map[string]any{"ok": true, "output": output})
}
