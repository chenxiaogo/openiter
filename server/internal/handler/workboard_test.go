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

// 看板主链路：新建任务 → 指派执行器 → 执行完成进评审 → 评审通过关闭，
// 同时验证 Playbook、定时任务与收件箱接口可用。
func TestWorkBoardIssueLifecycle(t *testing.T) {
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

	var issue model.WorkIssue
	call(http.MethodPost, "/api/work/issues", `{"title":"补齐登录审计","body":"记录登录失败次数"}`, &issue)
	if issue.ID == "" || issue.State != model.IssueBacklog {
		t.Fatalf("新建任务应落在待规划：%+v", issue)
	}

	// 指派执行器后自动进入待领取。
	call(http.MethodPut, "/api/work/issues/"+issue.ID, `{"title":"补齐登录审计","assignee":"codex"}`, &issue)
	if issue.State != model.IssueTodo || issue.Assignee != "codex" {
		t.Fatalf("指派后应进入待领取：%+v", issue)
	}

	call(http.MethodPost, "/api/work/issues/"+issue.ID+"/move", `{"state":"review"}`, &issue)
	if issue.State != model.IssueReview {
		t.Fatalf("应能推进到待评审：%+v", issue)
	}
	var inbox []model.WorkInboxItem
	call(http.MethodGet, "/api/work/bootstrap", "", nil)
	call(http.MethodGet, "/api/work/bootstrap", "", &struct {
		Inbox *[]model.WorkInboxItem `json:"inbox"`
	}{Inbox: &inbox})
	if len(inbox) == 0 || inbox[0].Kind != "review" || inbox[0].Read {
		t.Fatalf("进入评审应产生未读提醒：%+v", inbox)
	}

	call(http.MethodPost, "/api/work/issues/"+issue.ID+"/review", `{"approved":true,"note":"符合预期"}`, &issue)
	if issue.State != model.IssueDone || issue.Review != "approved" || issue.ReviewBy == "" {
		t.Fatalf("评审通过应关闭任务：%+v", issue)
	}

	var detail struct {
		Issue    model.WorkIssue     `json:"issue"`
		Comments []model.WorkComment `json:"comments"`
	}
	call(http.MethodGet, "/api/work/issues/"+issue.ID, "", &detail)
	if len(detail.Comments) == 0 || detail.Comments[len(detail.Comments)-1].Role != "human" {
		t.Fatalf("评审结论应写入评论时间线：%+v", detail.Comments)
	}

	var skill model.WorkSkill
	call(http.MethodPost, "/api/work/skills", `{"name":"登录审计经验","content":"先查失败日志再补计数"}`, &skill)
	if skill.ID == "" {
		t.Fatal("Playbook 应保存成功")
	}
	// Playbook 只给指定执行器时，其他执行器不应拿到这段提示词。
	// 保存接口按整体覆盖，必须带上原内容，否则等于清空。
	call(http.MethodPut, "/api/work/skills/"+skill.ID, `{"name":"登录审计经验","content":"先查失败日志再补计数","tags":["claude"]}`, &skill)
	if skill.Content == "" || len(skill.Tags) != 1 {
		t.Fatalf("Playbook 更新应保留内容并写入标签：%+v", skill)
	}
	if prompt, used := app.WorkSkillPrompt(model.User{Space: "OpenIter 平台团队", OrgID: "org-openiter"}, "codex"); prompt != "" || len(used) != 0 {
		t.Fatalf("标签限定的 Playbook 不应注入其他执行器：%q", prompt)
	}
	if prompt, used := app.WorkSkillPrompt(model.User{Space: "OpenIter 平台团队", OrgID: "org-openiter"}, "claude"); prompt == "" || len(used) != 1 {
		t.Fatalf("Playbook 应注入指定执行器：%q %v", prompt, used)
	}
	var job model.WorkAutopilot
	call(http.MethodPost, "/api/work/autopilots", `{"name":"每日巡检","prompt":"检查失败任务","schedule":"0 9 * * 1-5","enabled":true}`, &job)
	if job.NextRun == "" {
		t.Fatalf("定时任务应算出下次触发时间：%+v", job)
	}
	// 小队：leader 必须在成员里，否则拒绝。
	bad := httptest.NewRequest(http.MethodPost, "/api/work/squads", strings.NewReader(`{"name":"交付小队","members":["codex"],"leader":"claude"}`))
	bad.Header.Set("X-Demo-Role", "platform_admin")
	bad.Header.Set("Content-Type", "application/json")
	badRec := httptest.NewRecorder()
	router.ServeHTTP(badRec, bad)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("leader 不在成员里应被拒绝：%d %s", badRec.Code, badRec.Body.String())
	}
	var squad model.WorkSquad
	call(http.MethodPost, "/api/work/squads", `{"name":"交付小队","members":["codex","claude"],"leader":"codex"}`, &squad)
	if squad.ID == "" || squad.Leader != "codex" {
		t.Fatalf("小队应保存成功：%+v", squad)
	}
	// 运行中插话：没有运行中的执行时退化为评论留痕。
	var steer model.WorkComment
	call(http.MethodPost, "/api/work/issues/"+issue.ID+"/steer", `{"message":"顺便补测试"}`, &steer)
	if steer.Content == "" {
		t.Fatal("插话应至少留下评论")
	}
	// 子任务屏障：拆两个子任务，派发当前阶段只动第一个 stage。
	var children []model.WorkIssue
	call(http.MethodPost, "/api/work/issues/"+issue.ID+"/split", `{"parts":[{"title":"拆解需求"},{"title":"实现接口"}]}`, &children)
	if len(children) != 2 || children[0].Stage != 1 || children[1].Stage != 2 {
		t.Fatalf("子任务应按顺序分阶段：%+v", children)
	}
	var listed []model.WorkIssue
	call(http.MethodGet, "/api/work/issues/"+issue.ID+"/children", "", &listed)
	if len(listed) != 2 {
		t.Fatalf("应列出子任务：%+v", listed)
	}
	// 方案级评审：没有待评审任务时拒绝选择方案。
	var moved model.WorkIssue
	call(http.MethodPost, "/api/work/issues/"+issue.ID+"/move", `{"state":"review"}`, &moved)
	badSelect := httptest.NewRequest(http.MethodPost, "/api/work/issues/"+issue.ID+"/select-worktree", strings.NewReader(`{"worktreeId":"wt-missing"}`))
	badSelect.Header.Set("X-Demo-Role", "platform_admin")
	badSelect.Header.Set("Content-Type", "application/json")
	badSelectRec := httptest.NewRecorder()
	router.ServeHTTP(badSelectRec, badSelect)
	if badSelectRec.Code != http.StatusBadRequest {
		t.Fatalf("不存在的方案应被拒绝：%d %s", badSelectRec.Code, badSelectRec.Body.String())
	}

	// 评审通过后任务关闭，才能沉淀经验。
	call(http.MethodPost, "/api/work/issues/"+issue.ID+"/move", `{"state":"review"}`, &moved)
	call(http.MethodPost, "/api/work/issues/"+issue.ID+"/review", `{"approved":true,"note":"可以了"}`, &moved)
	// leader 自动路由：小队里没有可用 Agent 时明确报错，而不是静默派给空执行器。
	routeReq := httptest.NewRequest(http.MethodPost, "/api/work/issues/"+issue.ID+"/route", strings.NewReader(`{}`))
	routeReq.Header.Set("X-Demo-Role", "platform_admin")
	routeReq.Header.Set("Content-Type", "application/json")
	routeRec := httptest.NewRecorder()
	router.ServeHTTP(routeRec, routeReq)
	if routeRec.Code != http.StatusBadRequest {
		t.Fatalf("无小队成员时应拒绝路由：%d %s", routeRec.Code, routeRec.Body.String())
	}
	// 沉淀：只有已完成任务可以沉淀为 Playbook。
	var distilled model.WorkSkill
	call(http.MethodPost, "/api/work/issues/"+issue.ID+"/distill", `{}`, &distilled)
	if distilled.ID == "" || distilled.SourceIssue != issue.ID {
		t.Fatalf("沉淀应生成带来源的 Playbook：%+v", distilled)
	}
	var cost struct {
		PromptTokens int     `json:"promptTokens"`
		OutputTokens int     `json:"outputTokens"`
		Cost         float64 `json:"cost"`
	}
	call(http.MethodGet, "/api/work/issues/"+issue.ID+"/cost", "", &cost)

	var logs []model.WorkRunLog
	call(http.MethodGet, "/api/work/issues/"+issue.ID+"/logs", "", &logs)
	var usage model.WorkUsage
	call(http.MethodGet, "/api/work/issues/"+issue.ID+"/usage", "", &usage)
	if usage.Issues != 1 {
		t.Fatalf("任务用量应统计在办任务：%+v", usage)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/work/autopilots", strings.NewReader(`{"name":"非法调度","prompt":"x","schedule":"bad"}`))
	req.Header.Set("X-Demo-Role", "platform_admin")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 cron 应被拒绝：%d %s", rec.Code, rec.Body.String())
	}
}
