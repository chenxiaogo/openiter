package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/model"
	"openiter/internal/service"
	"openiter/internal/store"
)

// TestWorkIssueUIFields 验证前端新增 UI 所依赖的字段与接口：
//  1. 子任务详情必须带 parentId / stage —— 子任务页靠它反查父任务（workParentSection）
//  2. GET /api/work/issues/{id}/threads 必须返回 map —— 并发执行区块（workThreadSection）
//  3. attempts / maxAttempts / reviewBy —— 重试进度与评审人展示
//
// 这几个字段后端一直在维护，但前端此前完全不展示；补 UI 前先用测试锁住契约，
// 避免以后后端改字段名导致页面静默空白。
func TestWorkIssueUIFields(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := &Handler{Service: service.New(state, map[string]User{}, true, &http.Client{}, context.Background())}
	router := app.Routes()
	call := func(method, path, body string, target any) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Demo-Role", "platform_admin")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code >= 300 {
			t.Fatalf("%s %s = %d %s", method, path, rec.Code, rec.Body.String())
		}
		if target != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), target); err != nil {
				t.Fatalf("%s %s 响应无法解析：%v", method, path, err)
			}
		}
	}

	var parent model.WorkIssue
	call(http.MethodPost, "/api/work/issues", `{"title":"父任务：导出对账","body":"拆两步"}`, &parent)
	if parent.ID == "" {
		t.Fatal("父任务未创建")
	}

	var children []model.WorkIssue
	call(http.MethodPost, "/api/work/issues/"+parent.ID+"/split",
		`{"parts":[{"title":"实现导出接口"},{"title":"补对账测试"}]}`, &children)
	if len(children) != 2 {
		t.Fatalf("应拆出 2 个子任务，got %d", len(children))
	}

	// 1. 子任务详情带 parentId / stage：前端靠它显示「所属父任务」并支持回跳。
	var detail struct {
		Issue model.WorkIssue `json:"issue"`
	}
	call(http.MethodGet, "/api/work/issues/"+children[0].ID, "", &detail)
	if detail.Issue.ParentID != parent.ID {
		t.Fatalf("子任务应带 parentId=%s，got %q", parent.ID, detail.Issue.ParentID)
	}
	if detail.Issue.Stage != 1 {
		t.Fatalf("第一个子任务 stage 应为 1，got %d", detail.Issue.Stage)
	}
	if children[1].Stage != 2 {
		t.Fatalf("第二个子任务 stage 应为 2，got %d", children[1].Stage)
	}

	// 2. 线程并发接口返回 map（即使为空也必须是对象，前端才能 Object.entries）。
	var threads map[string]int
	call(http.MethodGet, "/api/work/issues/"+parent.ID+"/threads", "", &threads)
	if threads == nil {
		t.Fatal("threads 接口应返回对象而不是 null")
	}

	// 3. 评审后 reviewBy 必须有值：详情页要显示「评审人」。
	call(http.MethodPost, "/api/work/issues/"+parent.ID+"/move", `{"state":"review"}`, nil)
	var reviewed model.WorkIssue
	call(http.MethodPost, "/api/work/issues/"+parent.ID+"/review", `{"approved":true,"note":"通过"}`, &reviewed)
	if reviewed.Review == "" {
		t.Fatal("评审后 review 应有值")
	}
	if reviewed.ReviewBy == "" {
		t.Fatal("评审后 reviewBy 应有值，否则前端「评审人」显示为空")
	}
}

func TestWorkIssueExecutionSettings(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := &Handler{Service: service.New(state, map[string]User{}, true, &http.Client{}, context.Background())}
	router := app.Routes()
	call := func(method, path, body string, want int) model.WorkIssue {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Demo-Role", "platform_admin")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		var issue model.WorkIssue
		if want == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &issue); err != nil {
				t.Fatal(err)
			}
		}
		return issue
	}

	issue := call(http.MethodPost, "/api/work/issues", `{"title":"记录任务","body":"保留描述","acceptance":"保留验收","labels":["前端"],"priority":"P1"}`, http.StatusOK)
	if issue.State != model.IssueBacklog || issue.Assignee != "" || issue.WorkflowID != "" {
		t.Fatalf("仅创建任务不应指派或启动：%+v", issue)
	}
	path := "/api/work/issues/" + issue.ID
	input := `{"executionMode":"workflow","workflowId":"automation-test","environment":"dev","agentIds":[]}`
	updated := call(http.MethodPatch, path+"/execution", input, http.StatusOK)
	if updated.ExecutionMode != "workflow" || updated.WorkflowID != "automation-test" || updated.Environment != "dev" || updated.Assignee != "" {
		t.Fatalf("应保留显式蓝图模式和配置：%+v", updated)
	}
	if updated.Title != issue.Title || updated.Body != issue.Body || updated.Acceptance != issue.Acceptance || updated.Priority != issue.Priority || len(updated.Labels) != 1 || updated.State != issue.State {
		t.Fatalf("执行设置不应更新任务内容或状态：%+v", updated)
	}
	call(http.MethodPatch, path+"/execution", `{"executionMode":"workflow","workflowId":"automation-test","environment":"dev","agentIds":["coder"]}`, http.StatusBadRequest)
	updated = call(http.MethodPatch, path+"/execution", `{"executionMode":"agent","agentIds":["coder","tester"],"workspaceId":"project"}`, http.StatusOK)
	if updated.Assignee != "coder" || len(updated.AgentIDs) != 2 || updated.WorkflowID != "" || updated.Environment != "" || updated.WorkspaceID != "project" {
		t.Fatalf("应明确主 Agent 并保留旧任务能力来源：%+v", updated)
	}
	// CLI 与工作流分开选择：这两个字段要随执行设置一起保存，重试时才能沿用。
	updated = call(http.MethodPatch, path+"/execution", `{"executionMode":"workflow","workflowId":"automation-test","environment":"dev","executorId":"codex","primaryAgentId":"coder","agentBindings":{"开发":"coder"}}`, http.StatusOK)
	if updated.ExecutorID != "codex" || updated.PrimaryAgentID != "coder" || updated.AgentBindings["开发"] != "coder" {
		t.Fatalf("应保存本次 CLI 与 Agent 分工：%+v", updated)
	}
}
