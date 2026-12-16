package handler

import (
	"context"
	"net/http"
	"openiter/internal/service"
	"openiter/internal/store"
	"testing"
)

// 只读成员能看主机目录/日志，但不能落命令、改主机文件；只读账号也不能跑项目脚本。
func TestCanUseInternalTool(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/state.json")
	if err != nil {
		t.Fatal(err)
	}
	app := &Handler{Service: service.New(st, map[string]User{}, false, &http.Client{}, context.Background())}
	_ = app.Update(func(d *Data) error {
		d.RolePerms["member"] = RolePermission{Role: "member", Codes: []string{"work:view", "integration:view"}}
		return nil
	})
	app.Permissions.ClearCache()
	user := User{Name: "dev", Role: "member", Space: "s"}

	for _, name := range []string{service.AssistantHostListFilesTool, service.AssistantHostReadFileTool, service.ProjectToolListFiles} {
		if !app.canUseInternalTool(user, name) {
			t.Fatalf("%s 应允许只读成员使用", name)
		}
	}
	for _, name := range []string{service.AssistantHostExecTool, service.AssistantHostWriteFileTool, service.ProjectToolRunScript, service.ProjectToolWriteFile} {
		if app.canUseInternalTool(user, name) {
			t.Fatalf("%s 不应允许只读成员使用", name)
		}
	}
	// 未登记的工具保持放行，不改变看板/平台工具的既有行为。
	if !app.canUseInternalTool(user, "openiter_create_issue") {
		t.Fatal("未登记工具应直接放行")
	}
	// 平台管理者通配符放行全部内置工具。
	admin := User{Name: "root", Role: "admin", IsSystemAdmin: true}
	if !app.canUseInternalTool(admin, service.AssistantHostExecTool) {
		t.Fatal("管理员应可用主机执行工具")
	}
}
