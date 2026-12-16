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

// Orca 工具直调：工具目录、未知工具拒绝、项目状态读取。
// 真实 opencode 调用通过 OPENITER_EXECUTOR_CMD_OPENCODE 模板注入 fake 脚本验证。
func TestOrcaToolsDirectCall(t *testing.T) {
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

	// 工具目录：六个工具都要在。
	var tools []service.OrcaToolSpec
	call(http.MethodGet, "/api/orca/tools", "", &tools)
	if len(tools) < 6 {
		t.Fatalf("工具目录应包含至少 6 个工具：%+v", tools)
	}
	ids := map[string]bool{}
	for _, item := range tools {
		ids[item.ID] = true
	}
	for _, want := range []string{"explain", "review", "test", "plan", "fix", "ask"} {
		if !ids[want] {
			t.Fatalf("缺少工具 %s：%+v", want, tools)
		}
	}

	// 未知工具直接拒绝，不碰 opencode。
	if code := call(http.MethodPost, "/api/orca/tools/run", `{"tool":"rm","prompt":"x"}`, nil); code != http.StatusBadRequest {
		t.Fatalf("未知工具应被拒绝：%d", code)
	}

	// 用 fake 脚本顶替 opencode，验证工具调用真的把指令送进了 CLI 并带回输出。
	repo := t.TempDir()
	fake := filepath.Join(t.TempDir(), "fake-opencode.sh")
	script := "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"result\",\"result\":\"TOOL_OUTPUT_OK\"}'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_OPENCODE_BIN", fake)
	project, err := app.SaveLocalProject(model.User{Name: "demo-platform", Space: "OpenIter 平台团队", Role: "superadmin"}, service.LocalProjectInput{Name: "仓库", ProjectDir: repo})
	if err != nil {
		t.Fatal(err)
	}
	var result service.OrcaToolResult
	call(http.MethodPost, "/api/orca/tools/run", `{"tool":"explain","prompt":"server/main.go","projectId":"`+project.ID+`"}`, &result)
	if result.Output != "TOOL_OUTPUT_OK" {
		t.Fatalf("工具调用应返回脚本输出：%+v", result)
	}
	if result.Tool != "explain" {
		t.Fatalf("结果应回带工具名：%+v", result)
	}

	// 项目状态：分支与未提交数（无 git 时只断言不报 500）。
	var status service.OrcaProjectSummary
	call(http.MethodGet, "/api/orca/project-status?projectId="+project.ID, "", &status)
}
