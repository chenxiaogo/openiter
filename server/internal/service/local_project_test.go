package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/store"
)

// newLocalProjectService 构造一个只依赖本地状态的服务实例。
func newLocalProjectService(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: st, Shutdown: context.Background()}
}

// gitProject 创建一个带 .git 目录的项目，并返回其路径。
func gitProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestDetectTestCommand(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"go", map[string]string{"go.mod": "module demo\n"}, []string{"go", "test", "./..."}},
		{"npm", map[string]string{"package.json": `{"scripts":{"test":"vitest run"}}`}, []string{"npm", "run", "test"}},
		{"pnpm", map[string]string{"package.json": `{"scripts":{"test":"vitest"}}`, "pnpm-lock.yaml": ""}, []string{"pnpm", "run", "test"}},
		{"cargo", map[string]string{"Cargo.toml": "[package]\n"}, []string{"cargo", "test"}},
		{"pytest", map[string]string{"pyproject.toml": "[project]\n"}, []string{"python3", "-m", "pytest"}},
		{"make", map[string]string{"Makefile": "test:\n\ttrue\n"}, []string{"make", "test"}},
		{"unknown", map[string]string{"readme.md": "hi"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := gitProject(t, tc.files)
			if got := DetectTestCommand(dir); !slices.Equal(got, tc.want) {
				t.Fatalf("DetectTestCommand = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSaveLocalProjectAcceptsPlainDirectoryAndDetectsTest(t *testing.T) {
	app := newLocalProjectService(t)
	user := User{Name: "dev", Space: "team-a", OrgID: "org-a", Role: "admin"}
	plain, err := app.SaveLocalProject(user, LocalProjectInput{Name: "普通目录", ProjectDir: t.TempDir()})
	if err != nil || len(plain.TestCommand) != 0 {
		t.Fatalf("save plain directory: project=%+v, err=%v", plain, err)
	}
	if selected, err := app.SelectedChatProject(user, plain.ID); err != nil || selected.ID != plain.ID {
		t.Fatalf("select plain directory: project=%+v, err=%v", selected, err)
	}
	if _, err := app.SaveLocalProject(user, LocalProjectInput{Name: "相对路径", ProjectDir: "demo"}); err == nil {
		t.Fatal("accepted a relative path")
	}
	dir := gitProject(t, map[string]string{"go.mod": "module demo\n"})
	project, err := app.SaveLocalProject(user, LocalProjectInput{Name: "示例服务", ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(project.TestCommand, []string{"go", "test", "./..."}) {
		t.Fatalf("auto test command = %v", project.TestCommand)
	}
	if project.Space != user.Space || project.Owner != user.Name {
		t.Fatalf("project scope = %+v", project)
	}
	views, err := app.LocalProjects(user)
	if err != nil || len(views) != 2 {
		t.Fatalf("projects = %v, error = %v", views, err)
	}
	for _, view := range views {
		if !view.Reachable || view.Git != (view.ID == project.ID) {
			t.Fatalf("project view = %+v", view)
		}
		if view.ID == project.ID && view.Test == "" {
			t.Fatalf("git project lost detected test command: %+v", view)
		}
	}
}

func TestLocalProjectsAreTenantScoped(t *testing.T) {
	app := newLocalProjectService(t)
	dir := gitProject(t, map[string]string{"go.mod": "module demo\n"})
	owner := User{Name: "dev", Space: "team-a", OrgID: "org-a", Role: "admin"}
	project, err := app.SaveLocalProject(owner, LocalProjectInput{Name: "A 团队服务", ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	other := User{Name: "dev2", Space: "team-b", OrgID: "org-b", Role: "admin"}
	views, err := app.LocalProjects(other)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 0 {
		t.Fatalf("other tenant saw %d projects", len(views))
	}
	if err := app.DeleteLocalProject(other, project.ID); err == nil {
		t.Fatal("other tenant deleted the project")
	}
	if err := app.DeleteLocalProject(owner, project.ID); err != nil {
		t.Fatal(err)
	}
}

// 平台登记的项目要能被本地研发链路直接选用，不再依赖环境变量。
func TestRegisteredProjectDrivesLocalDevelopment(t *testing.T) {
	app := newLocalProjectService(t)
	dir := gitProject(t, map[string]string{"go.mod": "module demo\n"})
	user := User{Name: "dev", Space: "team-a", OrgID: "org-a", Role: "admin"}
	project, err := app.SaveLocalProject(user, LocalProjectInput{Name: "示例服务", ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_OPENCODE_BIN", "git")
	run := Run{Mode: "live", Environment: "dev", Space: user.Space, OrgID: user.OrgID,
		Steps: []Step{{Node: Node{Kind: "agent", Command: model.LocalCodeCommand}}}}
	if err := app.BindLocalWorkspace(&run, ""); err != nil {
		t.Fatal(err)
	}
	if run.LocalWorkspace == nil || run.LocalWorkspace.ID != project.ID {
		t.Fatalf("bound workspace = %+v", run.LocalWorkspace)
	}
	if run.LocalWorkspace.Test != "go test ./..." {
		t.Fatalf("workspace test label = %q", run.LocalWorkspace.Test)
	}
}

func TestWorkflowBindsProjectForRegisteredCLIAgent(t *testing.T) {
	app := newLocalProjectService(t)
	user := User{Name: "dev", Space: "team-a", OrgID: "org-a", Role: "admin"}
	var selected string
	for _, name := range []string{"项目 A", "项目 B"} {
		project, err := app.SaveLocalProject(user, LocalProjectInput{Name: name, ProjectDir: gitProject(t, map[string]string{"README.md": name})})
		if err != nil {
			t.Fatal(err)
		}
		selected = project.ID
	}
	err := app.Update(func(data *Data) error {
		data.Configs["cli-agent"] = model.Config{ID: "cli-agent", Kind: "agent", Executor: "codex"}
		data.Configs["codex"] = model.Config{ID: "codex", Kind: "executor", Role: model.ExecutorRoleCLI}
		run := Run{Mode: "live", Environment: "dev", Space: user.Space, OrgID: user.OrgID,
			Steps: []Step{{Node: Node{Kind: "agent", Agent: "cli-agent"}, Status: "pending"}}}
		if !WorkflowNeedsCLIProject(run, data.Configs) {
			t.Error("普通 CLI Agent 节点应要求项目")
		}
		if err := BindWorkflowWorkspaceFrom(data, &run, selected); err != nil {
			return err
		}
		if run.LocalWorkspace == nil || run.LocalWorkspace.ID != selected {
			t.Errorf("应冻结指定项目：%+v", run.LocalWorkspace)
		}
		run.Steps[0].Status = "skipped"
		if WorkflowNeedsCLIProject(run, data.Configs) {
			t.Error("跳过的 CLI 节点不应要求项目")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOpenSpecStageUsesSelectedProject(t *testing.T) {
	app := newLocalProjectService(t)
	user := User{Name: "dev", Space: "team-a", OrgID: "org-a", Role: "admin"}
	project, err := app.SaveLocalProject(user, LocalProjectInput{Name: "OpenSpec 项目", ProjectDir: initGitRepo(t)})
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "opencode")
	script := `#!/bin/sh
set -eu
if [ "$1" = run ]; then
  test "$(cat README.md)" = base
  printf '%s\n' '{"type":"text","part":{"text":"selected project"}}'
fi
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_OPENCODE_BIN", bin)
	t.Setenv("OPENITER_PLUGIN_WORKDIR", t.TempDir())
	t.Setenv("OPENITER_PROJECT_DIR", filepath.Join(t.TempDir(), "unused"))
	const action = "/opsx:explore"
	step := Step{Node: Node{ID: "explore", Kind: "agent", Command: action}, Status: "pending"}
	run := Run{ID: "run-selected-project", Mode: "live", Environment: "dev", Space: user.Space, OrgID: user.OrgID, Steps: []Step{step}}
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if err := BindWorkflowWorkspaceFrom(&data, &run, project.ID); err != nil {
		t.Fatal(err)
	}
	output, err := app.executePlugin(context.Background(), run, step, Config{}, action, nil, Config{})
	if err != nil || output != "selected project\n" {
		t.Fatalf("OpenSpec 未在所选项目运行：%q, %v", output, err)
	}
}

// 回归：BindLocalWorkspaceFrom 必须能在 Update 回调（已持写锁）里安全调用。
// 早期实现内部调用 a.Data() 会二次抢锁，导致创建任务接口直接挂死。
func TestBindLocalWorkspaceFromInsideUpdateDoesNotDeadlock(t *testing.T) {
	app := newLocalProjectService(t)
	dir := gitProject(t, map[string]string{"go.mod": "module demo\n"})
	user := User{Name: "dev", Space: "team-a", OrgID: "org-a", Role: "admin"}
	project, err := app.SaveLocalProject(user, LocalProjectInput{Name: "示例服务", ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_OPENCODE_BIN", "git")
	t.Setenv("OPENITER_LOCAL_WORKSPACES", "")
	done := make(chan error, 1)
	go func() {
		done <- app.Update(func(d *Data) error {
			run := Run{Mode: "live", Environment: "dev", Space: user.Space, OrgID: user.OrgID,
				Steps: []Step{{Node: Node{Kind: "agent", Command: model.LocalCodeCommand}}}}
			if err := BindLocalWorkspaceFrom(d.LocalProjects, &run, ""); err != nil {
				return err
			}
			if run.LocalWorkspace == nil || run.LocalWorkspace.ID != project.ID {
				t.Errorf("bound workspace = %+v", run.LocalWorkspace)
			}
			d.Runs["run-deadlock"] = run
			return nil
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("BindLocalWorkspaceFrom deadlocked inside Update")
	}
}

func TestLocalToolStatusReportsMissingBinary(t *testing.T) {
	t.Setenv("OPENITER_OPENCODE_BIN", "definitely-not-installed-binary")
	statuses := LocalToolStatus(context.Background())
	var found bool
	for _, status := range statuses {
		if status.Name != "OpenCode" {
			continue
		}
		found = true
		if status.Installed {
			t.Fatal("missing binary reported as installed")
		}
		if status.Install == "" {
			t.Fatal("missing OpenCode has no install command")
		}
	}
	if !found {
		t.Fatal("OpenCode status missing")
	}
}

func TestInstallLocalToolRejectsUnknownTool(t *testing.T) {
	if _, err := InstallLocalTool(context.Background(), "unknown-tool"); err == nil {
		t.Fatal("installed an unknown tool")
	}
}

func TestDetectPlaywrightConfig(t *testing.T) {
	dir := gitProject(t, map[string]string{"playwright.config.ts": "export default {}"})
	if got := DetectPlaywrightConfig(dir); got != "playwright.config.ts" {
		t.Fatalf("DetectPlaywrightConfig = %q", got)
	}
	if got := DetectPlaywrightConfig(t.TempDir()); got != "" {
		t.Fatalf("empty project returned %q", got)
	}
}

// 目录选择器：只列目录、跳过隐藏目录、标记 Git 根目录、拒绝越界路径。
func TestBrowseLocalDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("OPENITER_LOCAL_BROWSE_ROOTS", root)
	project := filepath.Join(root, "demo")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "plain"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".hidden"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("hi"), 0600); err != nil {
		t.Fatal(err)
	}

	listing, err := BrowseLocalDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if listing.Path != root {
		t.Fatalf("path = %q", listing.Path)
	}
	if len(listing.Roots) != 1 || listing.Roots[0].Path != root {
		t.Fatalf("roots = %+v", listing.Roots)
	}
	names := make(map[string]bool, len(listing.Entries))
	for _, entry := range listing.Entries {
		names[entry.Name] = entry.Git
	}
	if _, ok := names["note.txt"]; ok {
		t.Fatal("listed a regular file")
	}
	if _, ok := names[".hidden"]; ok {
		t.Fatal("listed a hidden directory")
	}
	if git, ok := names["demo"]; !ok || !git {
		t.Fatalf("git project not flagged: %+v", listing.Entries)
	}
	if git, ok := names["plain"]; !ok || git {
		t.Fatalf("plain directory flagged as git: %+v", listing.Entries)
	}

	// 越界路径必须被拒绝，防止通过接口浏览主机任意目录。
	if _, err := BrowseLocalDir(filepath.Join(root, "..")); err == nil {
		t.Fatal("browsed outside configured roots")
	}
	// 空路径回落第一个根目录。
	fallback, err := BrowseLocalDir("")
	if err != nil || fallback.Path != root {
		t.Fatalf("fallback = %+v, error = %v", fallback, err)
	}
}

// 保证测试环境里 Go 工具链可见，避免 CI 上误判。
func TestGoToolchainAvailable(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not in PATH")
	}
}
