package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/model"
	"openiter/internal/service"
	"openiter/internal/store"
)

// Orca 能力主链路：自动化（webhook 触发 + 预检跳过）、产物分享、Design Mode 元素脱敏、
// 分屏布局、diff 行内批注回传。
func TestOrcaCapabilities(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := &Handler{Service: service.New(state, map[string]User{}, true, &http.Client{}, context.Background())}
	router := app.Routes()
	call := func(method, path, body string, target any) int {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Demo-Role", "platform_admin")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code < 300 && target != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), target); err != nil {
				t.Fatalf("%s %s 响应无法解析：%v", method, path, err)
			}
		}
		return rec.Code
	}

	// 自动化：webhook 触发需要密钥，密钥错误必须拒绝。
	var automation model.WorkAutomation
	call(http.MethodPost, "/api/work/automations", `{"name":"每日巡检","prompt":"检查失败任务","trigger":"webhook","enabled":true}`, &automation)
	if automation.ID == "" || automation.WebhookKey == "" {
		t.Fatalf("webhook 自动化应生成密钥：%+v", automation)
	}
	if code := call(http.MethodPost, "/public/work/automations/"+automation.ID+"/webhook/wrong", `{}`, nil); code != http.StatusBadRequest {
		t.Fatalf("错误密钥应被拒绝：%d", code)
	}
	var run model.WorkAutomationRun
	if code := call(http.MethodPost, "/public/work/automations/"+automation.ID+"/webhook/"+automation.WebhookKey, `{}`, &run); code != http.StatusAccepted {
		t.Fatalf("正确密钥应触发运行：%d", code)
	}
	if run.IssueID == "" || run.Trigger != "webhook" {
		t.Fatalf("运行应生成任务：%+v", run)
	}
	// 预检失败：工作区不在任何 Git 仓库内（临时目录），不消耗执行器，直接跳过。
	var precheck model.WorkAutomation
	notRepo := filepath.Join(t.TempDir(), "not-a-repo")
	if err := os.MkdirAll(notRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"name": "预检任务", "prompt": "x", "trigger": "schedule", "rrule": "0 9 * * *", "enabled": true, "precheck": "go test", "workspaceId": notRepo})
	call(http.MethodPost, "/api/work/automations", string(body), &precheck)
	if precheck.NextRunAt == "" {
		t.Fatalf("cron 自动化应算出下次触发时间：%+v", precheck)
	}
	var skipped model.WorkAutomationRun
	call(http.MethodPost, "/api/work/automations/"+precheck.ID+"/trigger", `{}`, &skipped)
	if skipped.Status != service.AutomationRunSkippedPre {
		t.Fatalf("预检失败应跳过运行：%+v", skipped)
	}

	// 产物：只允许 HTML / Markdown，分享后可匿名读取。
	var artifact model.WorkArtifact
	call(http.MethodPost, "/api/work/artifacts", `{"name":"报告","contentType":"text/markdown","content":"# 报告"}`, &artifact)
	if artifact.ID == "" {
		t.Fatal("产物应保存成功")
	}
	if code := call(http.MethodPost, "/api/work/artifacts", `{"name":"脚本","contentType":"application/javascript","content":"x"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("非白名单内容类型应被拒绝：%d", code)
	}
	var share map[string]string
	call(http.MethodPost, "/api/work/artifacts/"+artifact.ID+"/share", `{}`, &share)
	if share["token"] == "" {
		t.Fatalf("分享应返回 token：%+v", share)
	}
	req := httptest.NewRequest(http.MethodGet, "/public/artifacts/"+share["token"], nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "报告") {
		t.Fatalf("匿名访问分享产物应成功：%d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("分享产物应带 CSP 沙箱头")
	}

	// Design Mode：URL 去参数、样式白名单、敏感值丢弃。
	var element model.WorkElement
	call(http.MethodPost, "/api/work/elements", `{"pageUrl":"https://example.com/a?token=secret#x","pageTitle":"页面","tagName":"button","selector":"#save","textSnippet":"保存","styles":{"color":"red","background":"url(token=1)"},"accessibility":{"role":"button"}}`, &element)
	if strings.Contains(element.PageURL, "token") || strings.Contains(element.PageURL, "#") {
		t.Fatalf("页面 URL 应去掉 query 与 fragment：%s", element.PageURL)
	}
	if _, ok := element.Styles["background"]; ok {
		t.Fatalf("疑似密钥的样式应被丢弃：%+v", element.Styles)
	}
	if element.Styles["color"] != "red" {
		t.Fatalf("白名单样式应保留：%+v", element.Styles)
	}

	// 分屏布局：面板类型白名单。
	var layout model.WorkLayout
	call(http.MethodPost, "/api/work/layouts", `{"name":"开发布局","panels":[{"id":"p1","kind":"agent"},{"id":"p2","kind":"diff"}]}`, &layout)
	if layout.ID == "" || len(layout.Panels) != 2 {
		t.Fatalf("布局应保存成功：%+v", layout)
	}
	if code := call(http.MethodPost, "/api/work/layouts", `{"name":"坏布局","panels":[{"id":"p1","kind":"shell"}]}`, nil); code != http.StatusBadRequest {
		t.Fatalf("非法面板类型应被拒绝：%d", code)
	}

	// diff 行内批注：回传后标记已发送。
	issue, err := app.SaveWorkIssue(model.User{Name: "demo-platform", Space: "OpenIter 平台团队", Role: "superadmin"}, "", service.WorkIssueInput{Title: "改样式"})
	if err != nil {
		t.Fatal(err)
	}
	var comment model.WorkReviewComment
	call(http.MethodPost, "/api/work/issues/"+issue.ID+"/review-comments", `{"file":"web/app.js","line":42,"content":"这里应该抽成函数"}`, &comment)
	if comment.ID == "" {
		t.Fatalf("批注应保存成功：%+v", comment)
	}
	var sent model.WorkComment
	call(http.MethodPost, "/api/work/issues/"+issue.ID+"/review-comments/send", `{}`, &sent)
	if !strings.Contains(sent.Content, "web/app.js:42") {
		t.Fatalf("批注应回传成评论：%+v", sent)
	}
	var list []model.WorkReviewComment
	call(http.MethodGet, "/api/work/review-comments?issueId="+issue.ID, "", &list)
	if len(list) != 1 || !list[0].SentToAgent {
		t.Fatalf("批注应标记已回传：%+v", list)
	}
}
