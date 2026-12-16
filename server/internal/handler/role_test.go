package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// roleCall 用真实 handler 方法发起请求，绕过 HTTP 层鉴权（身份由 context 注入）。
func roleCall(t *testing.T, app *Handler, actor User, method, target, pathID, body string, fn func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if pathID != "" {
		req.SetPathValue("id", pathID)
		req.SetPathValue("name", pathID)
		req.SetPathValue("token", pathID)
	}
	req = req.WithContext(context.WithValue(req.Context(), userKey{}, actor))
	rec := httptest.NewRecorder()
	fn(rec, req)
	return rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatalf("解析响应失败：%v（%s）", err, rec.Body.String())
	}
	return value
}

// TestRoleCatalogCRUD 校验自定义角色的创建、同名拦截与删除边界。
func TestRoleCatalogCRUD(t *testing.T) {
	app := testApp(t)
	admin := User{Name: "p", Type: UserTypePlatformAdmin}

	created := decodeBody[roleView](t, roleCall(t, app, admin, "POST", "/api/roles", "", `{"name":"客服主管","description":"处理售后咨询"}`, app.createRole))
	if created.ID == "" || !strings.HasPrefix(created.ID, "role-") {
		t.Fatalf("自定义角色 ID 应以 role- 开头，实际 %q", created.ID)
	}

	dup := roleCall(t, app, admin, "POST", "/api/roles", "", `{"name":"客服主管"}`, app.createRole)
	if dup.Code != 400 {
		t.Fatalf("同名角色应被拒绝，实际 %d", dup.Code)
	}

	list := decodeBody[[]roleView](t, roleCall(t, app, admin, "GET", "/api/roles", "", "", app.listRoles))
	var found bool
	for _, role := range list {
		if role.ID == created.ID {
			found = true
			if role.Builtin || role.Members != 0 {
				t.Fatalf("自定义角色应为非内置且无成员：%+v", role)
			}
		}
	}
	if !found {
		t.Fatal("新建角色应出现在角色目录里")
	}

	if rec := roleCall(t, app, admin, "DELETE", "/api/roles/admin", "lead", "", app.deleteRole); rec.Code != 400 {
		t.Fatalf("内置角色不应可删除，实际 %d", rec.Code)
	}

	if err := app.SaveUser(User{Name: "u1", Role: created.ID, Space: "test"}); err != nil {
		t.Fatalf("分配自定义角色失败：%v", err)
	}
	if rec := roleCall(t, app, admin, "DELETE", "/api/roles/"+created.ID, created.ID, "", app.deleteRole); rec.Code != 400 {
		t.Fatalf("有成员使用的角色不应可删除，实际 %d", rec.Code)
	}

	assigned, _ := app.LookupUser("u1")
	assigned.Role = "admin"
	if err := app.SaveUser(assigned); err != nil {
		t.Fatal(err)
	}
	if rec := roleCall(t, app, admin, "DELETE", "/api/roles/"+created.ID, created.ID, "", app.deleteRole); rec.Code != 200 {
		t.Fatalf("清空成员后应可删除，实际 %d（%s）", rec.Code, rec.Body.String())
	}
}

// TestPermissionExplainSources 校验权限来源解释：身份与角色分别标注。
func TestPermissionExplainSources(t *testing.T) {
	app := testApp(t)
	member := User{Name: "m", Type: UserTypeEnterpriseMember, OrgID: "org-xinghe", Role: "member"}
	sources := app.Permissions.Explain(member)
	if len(sources) == 0 {
		t.Fatal("应返回权限来源")
	}
	if !containsString(sources["agent:use"], "identity") {
		t.Fatalf("agent:use 应来自身份基线：%v", sources["agent:use"])
	}
	if !containsString(sources["work:create"], "identity") {
		t.Fatalf("work:create 应来自身份基线：%v", sources["work:create"])
	}
	consumer := User{Name: "c", Type: UserTypeConsumer}
	consumerSources := app.Permissions.Explain(consumer)
	if len(consumerSources) != 3 {
		t.Fatalf("C 端应只有 3 项身份权限，实际 %d：%v", len(consumerSources), consumerSources)
	}
	if _, hasEdit := consumerSources["agent:edit"]; hasEdit {
		t.Fatal("C 端不应有 agent:edit")
	}
	platform := User{Name: "p", Type: UserTypePlatformAdmin}
	platformSources := app.Permissions.Explain(platform)
	if !containsString(platformSources["*"], "identity") {
		t.Fatalf("平台管理者应标注为身份来源的通配权限：%v", platformSources)
	}
}

func containsString(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}
