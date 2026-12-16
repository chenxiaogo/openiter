package service

import (
	"testing"

	"openiter/internal/model"
)

// 收敛的核心不变量：前端请求只能收紧，不能放宽。
func TestResolvePipelineScopeNeverWidens(t *testing.T) {
	data := model.Data{Assistant: model.AssistantConfig{ApprovalMode: "manual"}}
	member := model.User{Name: "dev", Role: "developer"}

	cases := []struct {
		name       string
		requested  string
		user       model.User
		configured string
		want       string
	}{
		{"成员请求 full_access 应降级", "full_access", member, "manual", "manual"},
		{"成员请求 manual 保持", "manual", member, "manual", "manual"},
		{"未指定跟随全局 manual", "", member, "manual", "manual"},
		{"管理员请求 full_access 放行", "full_access", model.User{Name: "a", Role: "admin"}, "manual", "full_access"},
		{"管理员显式收紧为 manual", "manual", model.User{Name: "a", Role: "admin"}, "full_access", "manual"},
		{"全局允许时成员可放宽", "full_access", member, "full_access", "full_access"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			data.Assistant.ApprovalMode = item.configured
			got := ResolvePipelineScope(PipelineRequest{User: item.user, Permission: item.requested}, data, nil)
			if got.ApprovalMode != item.want {
				t.Fatalf("期望 %q，实际 %q", item.want, got.ApprovalMode)
			}
		})
	}
}

// 平台管理者不应被降级：否则超管反而比管理员权限更小。
func TestResolvePipelineScopePlatformAdmin(t *testing.T) {
	data := model.Data{Assistant: model.AssistantConfig{ApprovalMode: "manual"}}
	admin := model.User{Name: "root", Type: model.UserTypePlatformAdmin}
	if got := ResolvePipelineScope(PipelineRequest{User: admin}, data, nil); got.ApprovalMode != "full_access" {
		t.Fatalf("平台管理者应默认 full_access，实际 %q", got.ApprovalMode)
	}
	if got := ResolvePipelineScope(PipelineRequest{User: admin, Permission: "manual"}, data, nil); got.ApprovalMode != "manual" {
		t.Fatalf("平台管理者显式收紧时应尊重请求，实际 %q", got.ApprovalMode)
	}
}

// 分组只认已登记的项目；伪造的 ID 不能把写范围放开。
func TestResolvePipelineScopeWorkspace(t *testing.T) {
	projects := []model.LocalProject{
		{ID: "p1", Name: "demo", ProjectDir: "/tmp/demo"},
	}
	data := model.Data{}

	got := ResolvePipelineScope(PipelineRequest{WorkspaceID: "p1", User: model.User{Role: "developer"}}, data, projects)
	if got.WriteRoot != "/tmp/demo" {
		t.Fatalf("应命中项目目录，实际 %q", got.WriteRoot)
	}

	// 不存在的分组要被清空，避免下游误以为范围已限定。
	got = ResolvePipelineScope(PipelineRequest{WorkspaceID: "ghost", User: model.User{Role: "developer"}}, data, projects)
	if got.WorkspaceID != "" || got.WriteRoot != "" {
		t.Fatalf("未知分组应被清空，实际 %+v", got)
	}

	// 项目没配目录时同样不能生效。
	got = ResolvePipelineScope(PipelineRequest{WorkspaceID: "p2"}, data, []model.LocalProject{{ID: "p2"}})
	if got.WorkspaceID != "" {
		t.Fatalf("无目录的项目不应生效，实际 %+v", got)
	}
}

// 路径判定必须挡住同前缀的兄弟目录（/a/bc 不能通过 /a/b 的检查）。
func TestPathAllowed(t *testing.T) {
	cases := []struct {
		root, target string
		want         bool
	}{
		{"/tmp/demo", "/tmp/demo", true},
		{"/tmp/demo", "/tmp/demo/a/b.go", true},
		{"/tmp/demo", "/tmp/demo/../etc/passwd", false},
		{"/tmp/demo", "/tmp/demo2/x", false},
		{"/tmp/demo", "/etc/passwd", false},
		{"", "/anywhere", true},
	}
	for _, item := range cases {
		if got := PathAllowed(item.root, item.target); got != item.want {
			t.Fatalf("PathAllowed(%q,%q)=%v 期望 %v", item.root, item.target, got, item.want)
		}
	}
}
