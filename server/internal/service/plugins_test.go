package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openiter/internal/store"
)

func TestOpenSpecAndPlaywrightPipeline(t *testing.T) {
	openspec := os.Getenv("OPENITER_TEST_OPENSPEC_BIN")
	if openspec == "" {
		t.Skip("set OPENITER_TEST_OPENSPEC_BIN to run real OpenSpec and Chromium integration")
	}
	project := t.TempDir()
	bin := filepath.Join(t.TempDir(), "coding-agent")
	files := map[string]string{
		"package.json":          `{"private":true,"devDependencies":{"@playwright/test":"1.64.0-alpha-1790635538000"}}`,
		"playwright.config.cjs": `module.exports = { testDir: './tests', workers: 1 };`,
		"tests/smoke.spec.cjs": `const {test, expect} = require('@playwright/test');
const fs = require('node:fs');
test('renders the page title', async ({page}) => {
  if (process.env.PLAYWRIGHT_BASE_URL) await page.goto(process.env.PLAYWRIGHT_BASE_URL);
  else await page.setContent('<h1>' + fs.readFileSync('title.txt', 'utf8') + '</h1>');
  await expect(page.locator('h1')).toHaveText('OpenIter ready');
});`,
		".gitignore": "node_modules/\ntest-results/\n",
	}
	for name, content := range files {
		path := filepath.Join(project, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	script := `#!/bin/sh
set -eu
change=openspec/changes/run-e2e
if [ ! -e "$change/tasks.md" ]; then
  mkdir -p "$change/specs/title"
  cat > "$change/proposal.md" <<'EOF'
## Why
Show when the application is ready.
## What Changes
- Display a readiness title.
## Impact
- Browser landing page.
EOF
  printf '## Context\n\nUse a plain heading.\n' > "$change/design.md"
  printf '## 1. Implementation\n\n- [ ] 1.1 Add the readiness title\n' > "$change/tasks.md"
  cat > "$change/specs/title/spec.md" <<'EOF'
## ADDED Requirements
### Requirement: Readiness title
The browser page SHALL display the readiness title.

#### Scenario: Application ready
- **WHEN** the page loads
- **THEN** the heading displays OpenIter ready
EOF
else
  printf 'OpenIter ready' > title.txt
  printf '## 1. Implementation\n\n- [x] 1.1 Add the readiness title\n' > "$change/tasks.md"
fi
printf '%s\n' '{"type":"text","part":{"text":"stage complete"}}'
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := func(binary string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Dir = project
		result, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", binary, args, err, result)
		}
		return strings.TrimSpace(string(result))
	}
	command("npm", "install", "--package-lock-only", "--ignore-scripts", "--no-audit", "--no-fund")
	command("git", "init", "--quiet")
	command("git", "add", ".")
	tree := command("git", "write-tree")
	commit := command("git", "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "commit-tree", tree, "-m", "fixture")
	command("git", "update-ref", "HEAD", commit)
	t.Setenv("OPENITER_PROJECT_DIR", project)
	t.Setenv("OPENITER_PLUGIN_WORKDIR", t.TempDir())
	t.Setenv("OPENITER_OPENSPEC_BIN", openspec)
	t.Setenv("OPENITER_OPENCODE_BIN", bin)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<h1>OpenIter ready</h1>"))
	}))
	defer server.Close()
	t.Setenv("OPENITER_PLAYWRIGHT_POST_CONFIG", "playwright.config.cjs")
	t.Setenv("OPENITER_PLAYWRIGHT_BASE_URL_DEV", server.URL)
	run := Run{ID: "run-e2e", Mode: "live", Environment: "dev"}
	workspace, err := pluginWorkspace(ctx, run.ID, project)
	if err != nil {
		t.Fatal(err)
	}
	session := &pluginSession{ctx: ctx, project: workspace, change: run.ID}
	verify := Step{Node: Node{ID: "verify", Command: "/opsx:verify"}, Attempts: 1, Started: time.Now()}
	for _, stage := range []string{"/opsx:propose", "/opsx:apply", "/opsx:verify", "playwright-post", "/opsx:archive", "/opsx:archive"} {
		step := verify
		if stage == "playwright-post" {
			step.ID = "post-test"
		}
		output, err := session.execute(run, step, Config{}, stage, nil)
		if err != nil {
			t.Fatalf("%s: %v\n%s\n%s", stage, err, output, session.logs.String())
		}
		if strings.Contains(stage, "verify") || stage == "playwright-post" {
			if report, err := PluginArtifact(run.ID, step, "report.json"); err != nil || !strings.Contains(string(report), "renders the page title") {
				t.Fatalf("missing Chromium result for %s: %v", stage, err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(workspace, "title.txt"), []byte("regression"), 0600); err != nil {
		t.Fatal(err)
	}
	failure := verify
	failure.Attempts++
	if output, err := session.playwright(run, failure, false); err == nil || !strings.Contains(output, "失败 1") {
		t.Fatalf("Playwright failure was not propagated: output=%q error=%v", output, err)
	}
	if _, err := PluginArtifact(run.ID, failure, "report.json"); err != nil {
		t.Fatal("failed run must retain a downloadable report", err)
	}
	verify.Status = "completed"
	run.Steps = []Step{verify}
	revision, patch, err := verifiedPluginSource(run)
	if err != nil || revision != commit || !strings.Contains(patch, "+OpenIter ready") {
		t.Fatalf("verified source not ready for release: revision=%s, error=%v", revision, err)
	}
	if _, err := os.Stat(filepath.Join(project, "title.txt")); !os.IsNotExist(err) {
		t.Fatal("plugin mutated original project")
	}

	adapter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Revision string `json:"sourceRevision"`
			Patch    string `json:"sourcePatch"`
			Digest   string `json:"sourceDigest"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Revision != revision || req.Patch != patch || req.Digest == "" {
			t.Error("release adapter did not receive the verified checkout")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"buildNumber": 1, "result": "SUCCESS", "sourceDigest": req.Digest})
	}))
	defer adapter.Close()
	t.Setenv("OPENITER_JENKINS_ENABLED", "1")
	t.Setenv("OPENITER_JENKINS_INTEGRATION", "jenkins")
	t.Setenv("OPENITER_ENDPOINT_JENKINS", adapter.URL)
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := &Service{Store: st, Shutdown: ctx, Client: adapter.Client()}
	if _, err := app.JenkinsTrigger(ctx, run, Step{Node: Node{ID: "deploy"}}, "test-deploy"); err != nil {
		t.Fatal(err)
	}
}

func TestPlainLocalWorkspaceProducesPatchWithoutTests(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git is required for creating patch artifacts")
	}
	t.Setenv("OPENITER_GIT_BIN", git)
	source := t.TempDir()
	t.Setenv("OPENITER_PLUGIN_WORKDIR", filepath.Join(source, "workspaces"))
	if err := os.WriteFile(filepath.Join(source, "notes.txt"), []byte("existing notes\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	run := Run{ID: "plain-run"}
	workspace, err := pluginWorkspace(ctx, run.ID, source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "workspaces")); !os.IsNotExist(err) {
		t.Fatalf("workspace copied its own staging directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(source, ".git")); !os.IsNotExist(err) {
		t.Fatalf("source directory gained Git metadata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "new.txt"), []byte("new content\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(source, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("changes were written to source: %v", err)
	}
	step := Step{Node: Node{ID: "verify"}, Attempts: 1}
	session := pluginSession{ctx: ctx, project: workspace}
	if output, err := session.testLocalChange(run, step); err != nil || !strings.Contains(output, "跳过自动测试") {
		t.Fatalf("archive without tests: output=%q, err=%v", output, err)
	}
	patch, err := PluginArtifact(run.ID, step, "source.patch")
	if err != nil || !strings.Contains(string(patch), "+new content") || strings.Contains(string(patch), "notes.txt") {
		t.Fatalf("unexpected patch: %s, error: %v", patch, err)
	}
}

func TestLocalWorkspaceSelection(t *testing.T) {
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_OPENCODE_BIN", "git")
	targets := []localWorkspace{
		{ID: "orders", Name: "订单服务", ProjectDir: project, TestCommand: []string{"git", "status"}, OrgID: "org-a"},
		{ID: "billing", Name: "账单服务", ProjectDir: project, TestCommand: []string{"git", "diff"}, Space: "team-a"},
		{ID: "private", Name: "其它团队", ProjectDir: project, TestCommand: []string{"git", "log"}, OrgID: "org-b"},
	}
	configure := func() {
		t.Helper()
		data, err := json.Marshal(targets)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("OPENITER_LOCAL_WORKSPACES", string(data))
	}
	configure()
	user := User{Space: "team-a", OrgID: "org-a"}
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := &Service{Store: st, Shutdown: context.Background()}
	options, err := app.LocalWorkspaceOptions(user)
	if err != nil || len(options) != 2 {
		t.Fatalf("workspaces = %v, error = %v", options, err)
	}
	run := Run{Mode: "live", Environment: "dev", Space: user.Space, OrgID: user.OrgID,
		Steps: []Step{{Node: Node{Kind: "agent", Command: "local:code"}}}}
	for _, id := range []string{"", "private", "unknown"} {
		if err := app.BindLocalWorkspace(&run, id); err == nil {
			t.Fatalf("accepted unavailable or ambiguous workspace %q", id)
		}
	}
	if err := app.BindLocalWorkspace(&run, "billing"); err != nil {
		t.Fatal(err)
	}
	if run.LocalWorkspace.ID != "billing" || run.LocalWorkspace.Test != "git diff" {
		t.Fatalf("workspace snapshot = %+v", run.LocalWorkspace)
	}
	if target, err := app.localWorkspaceForRun(run); err != nil || target.ID != "billing" {
		t.Fatalf("resolved workspace = %+v, error = %v", target, err)
	}
	targets[1].TestCommand = []string{"git", "status"}
	configure()
	if _, err := app.localWorkspaceForRun(run); err == nil {
		t.Fatal("changed test command silently replaced the confirmed configuration")
	}
	t.Setenv("OPENITER_LOCAL_WORKSPACES", "")
	t.Setenv("OPENITER_PROJECT_DIR", project)
	t.Setenv("OPENITER_LOCAL_TEST_COMMAND", `["git","status"]`)
	if err := app.BindLocalWorkspace(&run, ""); err != nil || run.LocalWorkspace.ID != "default" {
		t.Fatalf("single legacy workspace = %+v, error = %v", run.LocalWorkspace, err)
	}
}
