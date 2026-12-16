package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"openiter/internal/service"
	"openiter/internal/store"
	"strings"
	"testing"
	"time"
)

func TestPermissionPolicyFirstMatchWinsAndCache(t *testing.T) {
	store, err := store.Open(t.TempDir() + "/state.json")
	if err != nil {
		t.Fatal(err)
	}
	service := service.NewPermissionService(store)
	user := User{Name: "alice", Role: "member", Space: "dept"}
	if !service.Has(user, "work:create") {
		t.Fatal("role base missing work:create")
	}
	policy := PermissionPolicy{
		ID: "policy-1", Name: "部门限制", SubjectType: "department", DepartmentID: "dept",
		Priority: 10, Status: "available",
		Rules: []PermissionRule{
			{ID: "a", PermissionCode: "work:create", Effect: "deny"},
			{ID: "b", PermissionCode: "work:approve", Effect: "allow"},
			{ID: "c", PermissionCode: "work:approve", Effect: "deny"},
		},
	}
	_ = store.Update(func(d *Data) error { d.Policies[policy.ID] = policy; return nil })
	service.ClearCache()
	if service.Has(user, "work:create") {
		t.Fatal("deny did not override role")
	}
	if !service.Has(user, "work:approve") {
		t.Fatal("first matching rule (allow) should win")
	}
	if !service.Has(user, "work:retry") {
		t.Fatal("unrelated role permission lost")
	}
	user2 := User{Name: "bob", Role: "member", Space: "other"}
	if !service.Has(user2, "work:create") {
		t.Fatal("policy leaked to other department")
	}
	policy.Rules[0].Effect = "allow"
	_ = store.Update(func(d *Data) error { d.Policies[policy.ID] = policy; return nil })
	if service.Has(user, "work:create") {
		t.Fatal("cache not invalidated")
	}
	service.ClearCache()
	if !service.Has(user, "work:create") {
		t.Fatal("cache refresh failed")
	}
}

func TestSuperAdminAndPolicyAPI(t *testing.T) {
	store, _ := store.Open(t.TempDir() + "/state.json")
	app := &Handler{Service: service.New(store, map[string]User{}, false, &http.Client{}, context.Background())}
	admin := User{Name: "admin", Role: "admin", IsSystemAdmin: true}
	if !app.HasPermission(admin, "anything") {
		t.Fatal("admin wildcard failed")
	}
	_ = app.Update(func(d *Data) error {
		d.RolePerms["member"] = RolePermission{Role: "member", Codes: []string{"work:view"}}
		return nil
	})
	app.Permissions.ClearCache()
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(context.WithValue(req.Context(), userKey{}, User{Name: "dev", Role: "member", Space: "s"}))
	recorder := httptest.NewRecorder()
	app.effectivePermissions(recorder, req)
	if recorder.Code != 200 {
		t.Fatalf("status: %d", recorder.Code)
	}
	var result map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &result)
	codes, _ := result["codes"].([]any)
	if len(codes) != 1 || codes[0] != "work:view" {
		t.Fatalf("codes: %v", codes)
	}
}

func TestPermissionCatalogAndAPIMapping(t *testing.T) {
	for _, permission := range allPermissions() {
		if permission.Name == "" || permission.Name == permission.Code || permission.Group == "" {
			t.Fatalf("权限目录缺少中文名或分组：%+v", permission)
		}
	}
	store, _ := store.Open(t.TempDir() + "/state.json")
	_ = store.Update(func(d *Data) error {
		d.Permissions = map[string]Permission{"work:view": {Code: "work:view", Name: "work:view"}}
		return nil
	})
	data, err := store.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Permissions) < 20 {
		t.Fatalf("权限目录未回填：%d", len(data.Permissions))
	}
	if item := data.Permissions["work:view"]; item.Name != "查看工作项" || item.Group != "交付流程" {
		t.Fatalf("存量权限未补齐：%+v", item)
	}
	cases := []struct{ method, path, want string }{
		{"POST", "/api/runs", "work:create"},
		{"POST", "/api/runs/run-1/approve", "work:approve"},
		{"POST", "/api/runs/run-1/retry", "work:retry"},
		{"POST", "/api/runs/batch", "work:approve"},
		{"POST", "/api/ai/models", "agent:edit"},
		{"PUT", "/api/ai/assistant", "agent:edit"},
		{"PUT", "/api/gate-policies/g1", "gate:edit"},
		{"PUT", "/api/channels/dingtalk", "integration:edit"},
		{"POST", "/api/policies/p1", "rbac:policy:edit"},
		{"DELETE", "/api/policies/p1", "rbac:policy:edit"},
		{"GET", "/api/bootstrap", ""},
		{"GET", "/api/permissions/effective", ""},
		{"POST", "/api/chat/stream", ""},
	}
	for _, tc := range cases {
		if got := apiPermission(httptest.NewRequest(tc.method, tc.path, nil)); got != tc.want {
			t.Fatalf("%s %s 权限码=%q，期望 %q", tc.method, tc.path, got, tc.want)
		}
	}
}

func init() { _ = strings.TrimSpace; _ = time.Now }
