package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/model"
)

func TestProjectToolPathStaysInsideProject(t *testing.T) {
	root := t.TempDir()
	project := model.LocalProject{ProjectDir: root}
	for _, name := range []string{"../escape.txt", "/etc/passwd", "a/../../escape.txt"} {
		if _, _, err := projectToolPath(project, name); err == nil {
			t.Fatalf("accepted path outside project: %s", name)
		}
	}
	target, rel, err := projectToolPath(project, "src/main.go")
	if err != nil || rel != filepath.Join("src", "main.go") || !strings.HasPrefix(target, root) {
		t.Fatalf("resolve path: target=%q rel=%q err=%v", target, rel, err)
	}
	if _, rel, err := projectToolPath(project, ""); err != nil || rel != "" {
		t.Fatalf("resolve project root: rel=%q err=%v", rel, err)
	}
}

func TestProjectToolsWriteReadListAndRun(t *testing.T) {
	app := &Service{}
	root := t.TempDir()
	project := model.LocalProject{ID: "local-test", Name: "示例", ProjectDir: root}
	user := model.User{Name: "dev", Space: "team-a", OrgID: "org-a"}
	ctx := context.Background()

	written, err := app.CallAssistantProjectTool(ctx, user, project, ProjectToolWriteFile, map[string]any{
		"path": "docs/note.md", "content": "第一行\n第二行\n",
	})
	if err != nil || !strings.Contains(written, "docs/note.md") {
		t.Fatalf("write file: %q, %v", written, err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "note.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CallAssistantProjectTool(ctx, user, project, ProjectToolWriteFile, map[string]any{
		"path": "docs/note.md", "content": "覆盖后\n",
	}); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(filepath.Join(root, "docs", "note.md.bak"))
	if err != nil || !strings.Contains(string(backup), "第一行") {
		t.Fatalf("backup = %q, error = %v", backup, err)
	}
	read, err := app.CallAssistantProjectTool(ctx, user, project, ProjectToolReadFile, map[string]any{"path": "docs/note.md"})
	if err != nil || !strings.Contains(read, "覆盖后") {
		t.Fatalf("read file: %q, %v", read, err)
	}
	list, err := app.CallAssistantProjectTool(ctx, user, project, ProjectToolListFiles, map[string]any{"path": "docs"})
	if err != nil || !strings.Contains(list, "note.md") {
		t.Fatalf("list files: %q, %v", list, err)
	}
	if _, err := app.CallAssistantProjectTool(ctx, user, project, ProjectToolReadFile, map[string]any{"path": "../outside.txt"}); err == nil {
		t.Fatal("read outside project was allowed")
	}
}

func TestProjectRunScriptUsesProjectDirectory(t *testing.T) {
	app := &Service{}
	root := t.TempDir()
	project := model.LocalProject{ProjectDir: root}
	user := model.User{Name: "dev", Space: "team-a"}
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	output, err := app.CallAssistantProjectTool(context.Background(), user, project, ProjectToolRunScript, map[string]any{
		"command": "pwd && cat hello.txt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "退出码：0") || !strings.Contains(output, root) || !strings.Contains(output, "hi") {
		t.Fatalf("run script output = %q", output)
	}
	output, err = app.CallAssistantProjectTool(context.Background(), user, project, ProjectToolRunScript, map[string]any{"command": "exit 3"})
	if err != nil || !strings.Contains(output, "退出码：3") {
		t.Fatalf("exit code not reported: %q, %v", output, err)
	}
}

func TestProjectToolRiskNeedsApproval(t *testing.T) {
	for _, name := range []string{ProjectToolWriteFile, ProjectToolRunScript} {
		risk, reason := AssessToolCall(name, map[string]any{"command": "make test"})
		if risk != "high" || reason == "" {
			t.Fatalf("%s risk = %q, reason = %q", name, risk, reason)
		}
	}
	for _, name := range []string{ProjectToolListFiles, ProjectToolReadFile} {
		if risk, _ := AssessToolCall(name, map[string]any{"path": "README.md"}); risk != "" {
			t.Fatalf("%s should not need approval, got %q", name, risk)
		}
	}
	if risk, _ := AssessToolCall(ProjectToolRunScript, map[string]any{"command": "rm -rf /"}); risk != "critical" {
		t.Fatal("dangerous command was not blocked")
	}
}

func TestProjectToolsRequireSelectedProject(t *testing.T) {
	app := &Service{}
	if _, err := app.CallAssistantProjectTool(context.Background(), model.User{Name: "dev"}, model.LocalProject{}, ProjectToolRunScript, map[string]any{"command": "echo hi"}); err == nil {
		t.Fatal("ran command without a project")
	}
}
