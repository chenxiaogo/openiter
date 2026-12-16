package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuditRequestTraceCapturesHTTPContext(t *testing.T) {
	app := testApp(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app.Audit("alice", "test.trace", "issue-1", "保存任务", "space-a", r.Context())
		send(w, http.StatusOK, map[string]any{"ok": true, "token": "secret-response"})
	})
	handler := app.auditRequestTrace(next)
	req := httptest.NewRequest(http.MethodPost, "/api/work/issues?token=abc&page=1", strings.NewReader(`{"title":"检查项目","password":"p1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("状态 %d，期望 200：%s", res.Code, res.Body.String())
	}

	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	var found Audit
	foundIt := false
	for _, item := range data.Audits {
		if item.Action == "test.trace" {
			found, foundIt = item, true
			break
		}
	}
	if !foundIt {
		t.Fatal("未写入审计记录")
	}
	if found.IP != "203.0.113.9" {
		t.Fatalf("来源 IP 错误：%q", found.IP)
	}
	if found.Method != http.MethodPost || found.Path != "/api/work/issues" {
		t.Fatalf("请求方法/路径错误：%s %s", found.Method, found.Path)
	}
	if !strings.Contains(found.Query, "token=***") || strings.Contains(found.Query, "token=abc") {
		t.Fatalf("查询参数未脱敏：%q", found.Query)
	}
	if !strings.Contains(found.Request, `"password":"***"`) || !strings.Contains(found.Request, "检查项目") {
		t.Fatalf("请求参数捕获/脱敏错误：%q", found.Request)
	}
	if !strings.Contains(found.Response, `"token":"***"`) || !strings.Contains(found.Response, `"ok":true`) {
		t.Fatalf("返回内容捕获/脱敏错误：%q", found.Response)
	}
	if found.Status != http.StatusOK {
		t.Fatalf("响应状态错误：%d", found.Status)
	}
	if strings.Contains(found.Request, "p1") || strings.Contains(found.Response, "secret-response") {
		t.Fatal("审计记录泄露了敏感值")
	}

	search := httptest.NewRequest(http.MethodGet, "/api/audits?q=203.0.113.9", nil)
	search = search.WithContext(context.WithValue(search.Context(), userKey{}, User{Name: "admin", Space: "space-a", Role: "admin"}))
	searchRes := httptest.NewRecorder()
	app.audits(searchRes, search)
	var out struct {
		Audits []Audit `json:"audits"`
		Total  int     `json:"total"`
	}
	if err := json.Unmarshal(searchRes.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Total != 1 || len(out.Audits) != 1 || out.Audits[0].ID != found.ID {
		t.Fatalf("按 IP 搜索审计记录失败：%+v", out)
	}
}
