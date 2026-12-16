package service

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/model"
	"openiter/internal/store"
)

func TestMergeJSONConfigPreservesExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".mcp.json")
	original := `{
  // 团队已有服务
  "mcpServers": {"old": {"type": "stdio", "command": "old-tool"}},
  "projects": {"/work": {"mcpServers": {}}}
}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	incoming := `{"mcpServers": {"new": {"type": "http", "url": "https://example.com/mcp"}}}`
	text, status, err := mergeJSONConfig(path, incoming)
	if err != nil || status != "merged" {
		t.Fatalf("status=%s err=%v", status, err)
	}
	if !strings.Contains(text, `"old"`) || !strings.Contains(text, `"new"`) || !strings.Contains(text, `"projects"`) {
		t.Fatalf("合并结果丢失内容：%s", text)
	}
	if strings.Contains(text, "团队已有服务") {
		t.Fatalf("注释未剥离：%s", text)
	}
}

func TestMergeTOMLConfigPreservesSections(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	original := "# 用户已有注释\n[model]\nname = \"existing\"\n\n[mcp_servers.old]\nurl = \"https://old.example.com\"\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	incoming := "# 由 OpenIter 生成\n[features]\nskills = true\n\n[mcp_servers.new]\nurl = \"https://new.example.com\"\n"
	text, status, err := mergeTOMLConfig(path, incoming)
	if err != nil || status != "merged" {
		t.Fatalf("status=%s err=%v", status, err)
	}
	for _, want := range []string{"用户已有注释", `[model]`, `[mcp_servers.old]`, `[features]`, `[mcp_servers.new]`} {
		if !strings.Contains(text, want) {
			t.Fatalf("合并结果缺少 %q：%s", want, text)
		}
	}
}

func TestSafeInstallPathRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"../outside", "/etc/passwd", "skills/../../outside"} {
		if _, err := safeInstallPath(root, rel); err == nil {
			t.Fatalf("应拒绝路径 %q", rel)
		}
	}
	full, err := safeInstallPath(root, ".codex/skills/demo/SKILL.md")
	if err != nil || !strings.HasPrefix(full, root) {
		t.Fatalf("合法路径被拒绝：%s %v", full, err)
	}
}

func TestInstallExportWritesToHome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OPENITER_ENDPOINT_SMOKE", "http://127.0.0.1:9999/mcp")
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(state, map[string]model.User{}, true, &http.Client{}, context.Background())
	if err := app.Update(func(d *model.Data) error {
		d.MCPServers["smoke"] = model.MCPServer{ID: "smoke", Name: "烟雾", Transport: "streamable-http", URLRef: "OPENITER_ENDPOINT_SMOKE", HeadersRef: "OPENITER_SECRET_SMOKE", Enabled: true}
		d.Assistant = model.AssistantConfig{Skills: []model.AssistantSkill{{ID: "skill-1", Name: "代码评审", Content: "逐行审查", Enabled: true}}, ApprovalMode: "manual", MaxSteps: 6}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	result, err := app.InstallExport("codex", "user", "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Scope != "user" || result.Root != os.Getenv("HOME") {
		t.Fatalf("scope=%s root=%s", result.Scope, result.Root)
	}
	if _, err := os.Stat(filepath.Join(result.Root, ".codex/skills/代码评审/SKILL.md")); err == nil {
		t.Fatal("技能目录不应使用非 ASCII 名称")
	}
	config := filepath.Join(result.Root, ".codex/config.toml")
	content, err := os.ReadFile(config)
	if err != nil {
		t.Fatalf("配置未写入：%v", err)
	}
	if !strings.Contains(string(content), "[mcp_servers.\"smoke\"]") || !strings.Contains(string(content), "skills = true") {
		t.Fatalf("配置内容不完整：%s", content)
	}
	skillPath := filepath.Join(result.Root, ".codex/skills/skill-1/SKILL.md")
	content, err = os.ReadFile(skillPath)
	if err != nil || !strings.Contains(string(content), "逐行审查") {
		t.Fatalf("技能未写入：%s %v", content, err)
	}
	if len(result.Files) == 0 {
		t.Fatal("安装结果为空")
	}
}
