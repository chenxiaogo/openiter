package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeExecutionDiffFile(t *testing.T, root, path, content string) {
	t.Helper()
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionDiffSnapshotSkipsNoiseAndConfirmsDeletion(t *testing.T) {
	dir := t.TempDir()
	writeExecutionDiffFile(t, dir, "delete.txt", "removed\n")
	writeExecutionDiffFile(t, dir, "large.txt", "small\n")
	writeExecutionDiffFile(t, dir, "nested/.git", "gitdir: ../git-meta\n")
	writeExecutionDiffFile(t, dir, "nested/source.go", "before\n")
	baseline := snapshotExecutionWorkspace(dir)
	if err := os.Remove(filepath.Join(dir, "delete.txt")); err != nil {
		t.Fatal(err)
	}
	writeExecutionDiffFile(t, dir, "large.txt", strings.Repeat("a", executionSnapshotMaxFileSize+1))
	writeExecutionDiffFile(t, dir, "nested/source.go", "after\n")
	writeExecutionDiffFile(t, dir, ".playwright-cli/console.log", "browser output\n")
	writeExecutionDiffFile(t, dir, "source.go", "added\n")
	diff := collectSnapshotWorkspaceDiff(dir, baseline)
	if diff.Scope != "directory-snapshot" || !reflect.DeepEqual(diff.Files, []string{"D delete.txt", "A source.go"}) {
		t.Fatalf("unexpected workspace diff: %+v", diff)
	}
}

func TestExecutionDiffGitUsesRegisteredDirectory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	dir := t.TempDir()
	if _, err := gitOutput(dir, "init"); err != nil {
		t.Fatal(err)
	}
	writeExecutionDiffFile(t, dir, "project/source.go", "before\n")
	writeExecutionDiffFile(t, dir, "project/.playwright-cli/console.log", "before\n")
	if _, err := gitOutput(dir, "add", "--", "project"); err != nil {
		t.Fatal(err)
	}
	writeExecutionDiffFile(t, dir, "project/source.go", "after\n")
	writeExecutionDiffFile(t, dir, "project/.playwright-cli/console.log", "browser output\n")
	writeExecutionDiffFile(t, dir, "outside.txt", "outside\n")
	writeExecutionDiffFile(t, dir, "project/new file.txt", "from project\n")
	diff := collectGitWorkspaceDiff(filepath.Join(dir, "project"))
	if diff.Scope != "git-worktree" || !reflect.DeepEqual(diff.Files, []string{"AM project/source.go", "?? project/new file.txt"}) {
		t.Fatalf("unexpected Git diff: %+v", diff)
	}
	if strings.Contains(diff.Patch+diff.Stat, "console.log") || !strings.Contains(diff.Patch, "+from project") {
		t.Fatalf("unexpected Git patch: %+v", diff)
	}
}

func TestExecutionDiffGitOnlyReportsThisExecution(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	dir := t.TempDir()
	if _, err := gitOutput(dir, "init"); err != nil {
		t.Fatal(err)
	}
	writeExecutionDiffFile(t, dir, "keep.go", "one\ntwo\n")
	writeExecutionDiffFile(t, dir, "clean.go", "stable\n")
	if _, err := gitOutput(dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	// 用户自己先留了一处未提交改动
	writeExecutionDiffFile(t, dir, "keep.go", "one\nuser edit\n")
	baseline := executionWorkspaceBaseline(dir)
	// 执行期间：改了同一文件的其他行、新增一个文件、改了一个已提交文件
	writeExecutionDiffFile(t, dir, "keep.go", "one\nuser edit\nagent edit\n")
	writeExecutionDiffFile(t, dir, "fresh.go", "brand new\n")
	writeExecutionDiffFile(t, dir, "clean.go", "changed\n")
	writeExecutionDiffFile(t, dir, ".gitignore", "ignored/\n")
	writeExecutionDiffFile(t, dir, "ignored/log.txt", "noise\n")
	diff := collectExecutionWorkspaceDiff(dir, baseline)
	if diff.Scope != "git-worktree" {
		t.Fatalf("unexpected scope: %+v", diff)
	}
	if !reflect.DeepEqual(diff.Files, []string{"A .gitignore", "M clean.go", "A fresh.go", "M keep.go"}) {
		t.Fatalf("unexpected files: %+v", diff.Files)
	}
	if strings.Contains(diff.Patch, "+user edit") || !strings.Contains(diff.Patch, "+agent edit") {
		t.Fatalf("patch should only contain this execution's edits: %s", diff.Patch)
	}
	if !strings.Contains(diff.Patch, "+brand new") || strings.Contains(diff.Patch, "noise") {
		t.Fatalf("unexpected patch content: %s", diff.Patch)
	}
}
