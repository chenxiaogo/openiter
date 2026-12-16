package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/model"
	"openiter/internal/store"
)

func TestExportTargetsCoverAllTools(t *testing.T) {
	targets := model.ExportTargets()
	if len(targets) != 7 {
		t.Fatalf("targets: %d", len(targets))
	}
	for _, want := range []string{"codex", "codebuddy", "opencode", "workbuddy", "gemini", "copilot"} {
		if exportTarget(want).ID != want {
			t.Fatalf("missing target %s", want)
		}
	}
}

func TestExportBundleCodexAndJSONFormats(t *testing.T) {
	t.Setenv("OPENITER_ENDPOINT_TEST", "https://mcp.example.com/mcp")
	t.Setenv("OPENITER_SECRET_TEST", "token-value")
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]model.User{}, false, &http.Client{}, context.Background())
	err = svc.Update(func(d *model.Data) error {
		d.MCPServers["db-mcp"] = model.MCPServer{ID: "db-mcp", Name: "数据库 MCP", Transport: "streamable-http", URLRef: "OPENITER_ENDPOINT_TEST", HeadersRef: "OPENITER_SECRET_TEST", Enabled: true, Tools: []string{"query"}, ReadOnly: true}
		d.Assistant.Skills = []model.AssistantSkill{{ID: "skill-1", Name: "代码评审", Description: "review code", Content: "评审步骤", Enabled: true}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	codex, err := svc.ExportBundle("codex")
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]model.ExportFile{}
	for _, file := range codex.Files {
		byPath[file.Path] = file
	}
	config := byPath["config.toml"].Content
	for _, want := range []string{"skills = true", "url = \"https://mcp.example.com/mcp\"", "bearer_token_env_var = \"OPENITER_SECRET_TEST\"", "enabled_tools = [\"query\"]"} {
		if !strings.Contains(config, want) {
			t.Fatalf("codex config missing %q:\n%s", want, config)
		}
	}
	skill := byPath[".codex/skills/skill-1/SKILL.md"].Content
	if !strings.Contains(skill, "name: \"代码评审\"") || !strings.Contains(skill, "评审步骤") {
		t.Fatalf("codex skill: %s", skill)
	}

	for _, target := range []string{"codebuddy", "workbuddy", "opencode", "claude"} {
		bundle, err := svc.ExportBundle(target)
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		files := map[string]model.ExportFile{}
		for _, file := range bundle.Files {
			files[file.Path] = file
		}
		path := ".mcp.json"
		if target == "opencode" {
			path = "opencode.json"
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(files[path].Content), &parsed); err != nil {
			t.Fatalf("%s invalid JSON: %v", target, err)
		}
		base := ".codebuddy"
		if target == "opencode" {
			base = ".opencode"
		} else if target == "claude" {
			base = ".claude"
		}
		if files[base+"/skills/skill-1/SKILL.md"].Content == "" {
			t.Fatalf("%s missing skill", target)
		}
		if target != "opencode" {
			command := files[base+"/commands/skill-1.md"].Content
			if !strings.Contains(command, "评审步骤") || !strings.Contains(command, "$ARGUMENTS") {
				t.Fatalf("%s invalid command: %q", target, command)
			}
		}
	}
}

func TestExportZipContainsAllFiles(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]model.User{}, false, &http.Client{}, context.Background())
	name, data, err := svc.ExportZip("codebuddy")
	if err != nil {
		t.Fatal(err)
	}
	if name != "openiter-codebuddy.zip" {
		t.Fatalf("name: %s", name)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range reader.File {
		if file.Name == "openiter-codebuddy/OPENITER-README.md" {
			found = true
		}
	}
	if !found {
		t.Fatal("zip missing README")
	}
}

func TestExportInvalidTarget(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]model.User{}, false, &http.Client{}, context.Background())
	if _, err := svc.ExportBundle("cursor"); err == nil {
		t.Fatal("expected error")
	}
}
