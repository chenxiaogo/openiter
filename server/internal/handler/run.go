package handler

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"openiter/internal/model"
	"openiter/internal/service"
)

func (a *Handler) checkConfig(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	if (!user.IsPlatformAdmin() && user.UserType() != UserTypeEnterpriseAdmin) || a.Demo {
		fail(w, 403, "连通性测试需要正式模式的平台管理者或客户管理员")
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "无法读取配置")
		return
	}
	config := data.Configs[r.PathValue("id")]
	if config.Kind != "executor" && config.Kind != "integration" {
		fail(w, 404, "配置不存在")
		return
	}
	// 内置执行器（Playwright）没有 HTTP 端点：连通性测试改为探测本机依赖，
	// 直接看 Node.js 与 @playwright/test 是否就绪，而不是去打一个不存在的地址。
	if model.IsBuiltinExecutor(config) {
		checks := builtinExecutorChecks(config.ID)
		ok := true
		for _, check := range checks {
			if !check.OK {
				ok = false
			}
		}
		status := 200
		if !ok {
			status = 502
		}
		send(w, status, map[string]any{"ok": ok, "kind": "builtin", "checks": checks})
		return
	}
	// 本机 CLI 执行器同样没有端点：改为探测可执行文件与版本，未安装时给出安装命令，
	// 避免把「缺端点」误报成配置错误。
	if model.IsCLIExecutor(config) {
		executor, _ := service.FindChatExecutor(r.Context(), config.ID)
		checks := []BuiltinCheck{{Name: "命令行", OK: executor.Available, Hint: executor.Hint}}
		if executor.Path != "" {
			checks = append(checks, BuiltinCheck{Name: "可执行文件", OK: true, Hint: executor.Path})
		} else if executor.Install != "" {
			checks = append(checks, BuiltinCheck{Name: "安装命令", OK: false, Hint: executor.Install})
		}
		if executor.Version != "" {
			checks = append(checks, BuiltinCheck{Name: "版本", OK: true, Hint: executor.Version})
		}
		status := 200
		if !executor.Available {
			status = 502
		}
		send(w, status, map[string]any{"ok": executor.Available, "kind": "cli", "checks": checks, "install": executor.Install})
		return
	}
	if config.AuthRef != "" && os.Getenv(config.AuthRef) == "" {
		fail(w, 400, "执行端凭证尚未配置")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := a.Call(ctx, os.Getenv(config.Endpoint), http.MethodGet, os.Getenv(config.AuthRef), nil, nil); err != nil {
		fail(w, 502, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// BuiltinCheck 是内置执行器的单项就绪检查结果，前端按 name/ok/hint 展示。
type BuiltinCheck struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Hint string `json:"hint,omitempty"`
}

// builtinExecutorChecks 探测内置执行器的本机依赖。
// 目前只有 Playwright：它由平台插件直接调用本机 node 运行，因此检查 node 与项目依赖即可。
func builtinExecutorChecks(id string) []BuiltinCheck {
	if id != "playwright" {
		return []BuiltinCheck{{Name: "内置执行器", OK: true, Hint: "由平台插件在本机运行，无需端点"}}
	}
	checks := make([]BuiltinCheck, 0, 2)
	if _, err := exec.LookPath("node"); err == nil {
		checks = append(checks, BuiltinCheck{Name: "Node.js", OK: true})
	} else {
		checks = append(checks, BuiltinCheck{Name: "Node.js", OK: false, Hint: "Playwright 需要 Node.js，请先安装并加入 PATH"})
	}
	if _, err := exec.LookPath("npm"); err == nil {
		checks = append(checks, BuiltinCheck{Name: "npm", OK: true, Hint: "首次运行会自动安装项目测试依赖"})
	} else {
		checks = append(checks, BuiltinCheck{Name: "npm", OK: false, Hint: "缺少 npm，无法安装 @playwright/test"})
	}
	return checks
}

func (a *Handler) localRunnerHandler(w http.ResponseWriter, r *http.Request) {
	expected := os.Getenv("OPENITER_RUNNER_TOKEN")
	if expected != "" {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token != expected {
			fail(w, 401, "本机执行端鉴权失败")
			return
		}
	}
	var req RunnerRequest
	if !read(w, r, &req) {
		return
	}
	workDir := os.Getenv("OPENITER_RUNNER_WORKDIR")
	if workDir == "" {
		workDir = filepath.Join(os.TempDir(), "openiter-runner")
	}
	executor := &LocalExecutor{WorkDir: workDir, MaxDuration: 120 * time.Second}
	for _, item := range strings.Split(os.Getenv("OPENITER_RUNNER_ALLOWLIST"), ",") {
		if item = strings.TrimSpace(item); item != "" {
			executor.Allowlist = append(executor.Allowlist, item)
		}
	}
	if req.Workspace != "" {
		executor.WorkDir = req.Workspace
	}
	result := executor.Execute(r.Context(), req)
	send(w, 200, result)
}

func (a *Handler) pluginArtifact(w http.ResponseWriter, r *http.Request) {
	run, ok := a.visibleRun(r)
	if !ok {
		fail(w, 404, "运行不存在")
		return
	}
	name := r.PathValue("file")
	for _, step := range run.Steps {
		if step.ID != r.PathValue("node") || !slices.Contains(step.Files, name) {
			continue
		}
		if content, err := service.PluginArtifact(run.ID, step, name); err == nil {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(content)
			return
		}
		break
	}
	fail(w, 404, "节点产物不存在")
}

func (a *Handler) listLogs(w http.ResponseWriter, r *http.Request) {
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取日志失败")
		return
	}
	runID := r.PathValue("id")
	items := []ExecutionLog{}
	for _, item := range data.Logs {
		if item.RunID == runID && item.Space == actor(r).Space {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].At.Before(items[j].At) })
	send(w, 200, items)
}

func (a *Handler) listToolCalls(w http.ResponseWriter, r *http.Request) {
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取工具记录失败")
		return
	}
	runID := r.PathValue("id")
	items := []ToolCallRecord{}
	for _, item := range data.ToolCalls {
		if item.RunID == runID && item.Space == actor(r).Space {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].At.Before(items[j].At) })
	send(w, 200, items)
}

func (a *Handler) evidenceList(w http.ResponseWriter, r *http.Request) {
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取证据失败")
		return
	}
	items := []Evidence{}
	for _, item := range data.Evidences {
		if item.RunID == r.PathValue("id") && item.Space == actor(r).Space {
			items = append(items, item)
		}
	}
	send(w, 200, items)
}

func (a *Handler) rerunFromNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Node   string `json:"node"`
		Reason string `json:"reason"`
	}
	if !read(w, r, &req) {
		return
	}
	user := actor(r)
	if !a.HasPermission(user, "work:retry") {
		fail(w, 403, "缺少重试权限")
		return
	}
	key := r.PathValue("id")
	var result Run
	err := a.Update(func(d *Data) error {
		run := d.Runs[key]
		if run.ID == "" || run.Space != user.Space {
			return errors.New("运行不存在")
		}
		index := slices.IndexFunc(run.Steps, func(s Step) bool { return s.ID == req.Node })
		if index < 0 || run.Steps[index].Status == "skipped" {
			return errors.New("请选择一个可执行节点")
		}
		if run.Status == "running" || run.Status == "waiting" || run.Status == model.RunWaitingForIssueReview {
			return errors.New("请等待当前运行结束后再重跑")
		}
		children := make(map[string][]string)
		for _, step := range run.Steps {
			for _, parent := range step.Needs {
				children[parent] = append(children[parent], step.ID)
			}
		}
		affected := map[string]bool{req.Node: true}
		queue := []string{req.Node}
		for len(queue) > 0 {
			for _, child := range children[queue[0]] {
				if !affected[child] {
					affected[child] = true
					queue = append(queue, child)
				}
			}
			queue = queue[1:]
		}
		for i := range run.Steps {
			if !affected[run.Steps[i].ID] || run.Steps[i].Status == "skipped" {
				continue
			}
			step := &run.Steps[i]
			if run.Mode == "live" && (step.Kind == "deploy" || step.Kind == "post-test") && !step.Started.IsZero() && strings.TrimSpace(req.Reason) == "" {
				return errors.New("重跑会包含外部发布或验证，请填写外部任务核对结果")
			}
			delete(d.Artifacts, run.ID+"|"+step.ID)
			step.Status = "pending"
			run.Steps[i].Output = ""
			run.Steps[i].Files = nil
			run.Steps[i].Error = ""
			run.Steps[i].Attempts = 0
			run.Steps[i].Started = time.Time{}
			run.Steps[i].Finished = time.Time{}
		}
		run.Status = "running"
		reason := req.Reason
		if reason == "" {
			reason = "baseline_change"
		}
		run.Record(req.Node, "从节点重新开始："+reason)
		d.Runs[key] = run
		rerun := Rerun{ID: id(), RunID: key, Reason: reason, FromNode: req.Node, Status: "running", Space: run.Space, Created: time.Now().UTC()}
		d.Reruns[rerun.ID] = rerun
		result = run
		return nil
	})
	if err != nil {
		fail(w, 409, err.Error())
		return
	}
	send(w, 200, result)
	go a.Advance(key)
}

func (a *Handler) batchApprove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Runs     []string `json:"runs"`
		Node     string   `json:"node"`
		Decision string   `json:"decision"`
		Reason   string   `json:"reason"`
	}
	if !read(w, r, &req) {
		return
	}
	user := actor(r)
	if !a.HasPermission(user, "work:approve") {
		fail(w, 403, "缺少审批权限")
		return
	}
	if !slices.Contains([]string{"approve", "reject"}, req.Decision) {
		fail(w, 400, "无效决定")
		return
	}
	if req.Decision == "reject" && strings.TrimSpace(req.Reason) == "" {
		fail(w, 400, "请填写打回理由")
		return
	}
	updated := []Run{}
	err := a.Update(func(d *Data) error {
		for _, key := range req.Runs {
			run := d.Runs[key]
			if run.ID == "" || run.Space != user.Space || run.Status != "waiting" {
				continue
			}
			index := slices.IndexFunc(run.Steps, func(s Step) bool { return s.ID == req.Node && s.Status == "waiting" })
			if index < 0 {
				continue
			}
			if run.Owner == user.Name || strings.HasPrefix(req.Node, "prod-") {
				continue
			}
			step := &run.Steps[index]
			step.Status = "completed"
			step.Finished = time.Now().UTC()
			if req.Decision == "reject" {
				step.Status = "rejected"
				step.Error = req.Reason
				run.Status = "rejected"
			} else {
				run.Status = "running"
			}
			run.Decisions = append(run.Decisions, Decision{Node: req.Node, Actor: user.Name, Approved: req.Decision == "approve", Reason: req.Reason, At: step.Finished})
			run.Record(req.Node, "批量审批："+req.Decision)
			d.Runs[key] = run
			updated = append(updated, run)
		}
		return nil
	})
	if err != nil {
		fail(w, 409, err.Error())
		return
	}
	send(w, 200, map[string]int{"updated": len(updated)})
	for _, run := range updated {
		if run.Status == "running" {
			go a.Advance(run.ID)
		} else if run.Status == "rejected" {
			go a.FinishRun(run)
		}
	}
}
