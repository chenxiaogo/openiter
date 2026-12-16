package service

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"openiter/internal/model"
	"openiter/internal/store"
)

// 普通 Agent 的内部工具写在 tools 白名单里（形如 mcpId.toolName），
// 多选 Agent 建任务执行时必须把这些 MCP 服务下发给执行器。
func TestInstallAgentCapabilitiesForIssuePassesToolWhitelist(t *testing.T) {
	t.Setenv("OPENITER_MCP_GITHUB_URL", "https://mcp.example.com/mcp")
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]model.User{}, false, &http.Client{}, context.Background())
	err = svc.Update(func(d *model.Data) error {
		d.MCPServers["github"] = model.MCPServer{ID: "github", Name: "GitHub", URLRef: "OPENITER_MCP_GITHUB_URL", Enabled: true, Tools: []string{"get_repo"}}
		d.MCPServers["unused"] = model.MCPServer{ID: "unused", Name: "未引用", URLRef: "OPENITER_MCP_GITHUB_URL", Enabled: true}
		d.Configs["coder"] = model.Config{ID: "coder", Kind: "agent", Name: "研发", Tools: []string{"github.get_repo", "github/create_issue", "builtin_read"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := svc.InstallAgentCapabilitiesForIssue(model.User{Name: "tester"}, []string{"coder"}, "opencode", dir); err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(filepath.Join(dir, "opencode.json"))
	if err != nil {
		t.Fatalf("未生成 opencode.json：%v", err)
	}
	var config struct {
		MCP map[string]any `json:"mcp"`
	}
	if err := json.Unmarshal(payload, &config); err != nil {
		t.Fatal(err)
	}
	if _, ok := config.MCP["github"]; !ok {
		t.Fatalf("工具白名单引用的 MCP 未下发：%s", payload)
	}
	if _, ok := config.MCP["unused"]; ok {
		t.Fatalf("未被引用的 MCP 不应下发：%s", payload)
	}
}

func TestAgentToolMCPIDs(t *testing.T) {
	servers := map[string]model.MCPServer{"github": {}, "g": {}}
	agent := model.Config{Tools: []string{" github.get_repo ", "github/create_issue", "g.tool", " mcp_missing.x ", "builtin_read", "", "github"}}
	got := agentToolMCPIDs(agent, servers)
	want := []string{"github", "g"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
