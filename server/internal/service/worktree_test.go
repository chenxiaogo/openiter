package service

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/store"
)

// 并行工作树：每个 worker 独立分支、独立目录，互不覆盖；diff 能反映各自改动。
func TestWorktreeIsolatesWorkers(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("未安装 git")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "user.email", "test@example.com"}, {"config", "user.name", "test"},
	} {
		if out, err := gitOutput(repo, args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := gitOutput(repo, "add", "-A"); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	if out, err := gitOutput(repo, "commit", "-q", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}

	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]model.User{}, true, nil, nil)
	user := model.User{Name: "demo-platform", Space: "OpenIter 平台团队", Role: "superadmin", IsSystemAdmin: true}
	project, err := svc.SaveLocalProject(user, LocalProjectInput{Name: "仓库", ProjectDir: repo})
	if err != nil {
		t.Fatal(err)
	}
	issue, err := svc.SaveWorkIssue(user, "", WorkIssueInput{Title: "并行改造", WorkspaceID: project.ID})
	if err != nil {
		t.Fatal(err)
	}

	// 直接建两条工作树（跳过执行器启动），验证目录与分支隔离。
	first, second := "wt-a", "wt-b"
	paths := map[string]string{}
	for _, key := range []string{first, second} {
		path := filepath.Join(worktreeRoot(repo), key)
		paths[key] = path
		if out, err := gitOutput(repo, "worktree", "add", "-b", "openiter/"+key, path, "HEAD"); err != nil {
			t.Fatalf("worktree add: %v %s", err, out)
		}
		if stat, err := os.Stat(path); err != nil || !stat.IsDir() {
			t.Fatalf("工作树目录未创建：%s %v", path, err)
		}
		if err := svc.Update(func(data *Data) error {
			data.WorkWorktrees[key] = model.WorkWorktree{ID: key, IssueID: issue.ID, Executor: "codex", Branch: "openiter/" + key, Path: path, Status: "ready", Space: user.Space, Owner: user.Name, Created: time.Now().UTC()}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	// 两个 worker 各改一个文件，互不影响。
	if err := os.WriteFile(filepath.Join(paths[first], "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths[second], "b.txt"), []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diffA, err := svc.WorktreeDiff(user, first)
	if err != nil {
		t.Fatal(err)
	}
	diffB, err := svc.WorktreeDiff(user, second)
	if err != nil {
		t.Fatal(err)
	}
	if diffA.Files != 1 || diffB.Files != 1 || diffA.Patch == diffB.Patch {
		t.Fatalf("两个工作树的改动应各自独立：%d/%d", diffA.Files, diffB.Files)
	}
	if _, err := os.Stat(filepath.Join(repo, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("worker 改动不应出现在主工作树")
	}

	trees, err := svc.WorkWorktrees(user, issue.ID)
	if err != nil || len(trees) != 2 {
		t.Fatalf("应列出两条工作树：%v %v", trees, err)
	}
	if _, err := svc.MergeWorktree(user, first); err != nil {
		t.Fatalf("合并应成功：%v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "a.txt")); err != nil {
		t.Fatal("合并后改动应出现在主工作树")
	}
	if err := svc.DiscardWorktree(user, second); err != nil {
		t.Fatalf("丢弃应成功：%v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "b.txt")); !os.IsNotExist(err) {
		t.Fatal("被丢弃的工作树改动不应进入主工作树")
	}
}

// 多方案端到端串联：派生两条工作树 → 横向对比 → 选一个方案 → 合并选中并自动丢弃其余。
// 覆盖 SelectWorktree / MergeSelectedWorktree / CompareWorktrees 的正向链路（隔离用例只单独验过 merge/discard）。
func TestWorktreeSelectMergeFlow(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("未安装 git")
	}
	repo := initGitRepo(t)

	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]model.User{}, true, nil, nil)
	user := model.User{Name: "demo-platform", Space: "OpenIter 平台团队", Role: "superadmin", IsSystemAdmin: true}
	project, err := svc.SaveLocalProject(user, LocalProjectInput{Name: "仓库", ProjectDir: repo})
	if err != nil {
		t.Fatal(err)
	}
	issue, err := svc.SaveWorkIssue(user, "", WorkIssueInput{Title: "多方案修复", WorkspaceID: project.ID})
	if err != nil {
		t.Fatal(err)
	}

	// 手工派生两条就绪工作树（跳过执行器），各改不同文件，模拟并行试方案。
	chosen, other := "wt-chosen", "wt-other"
	for key, file := range map[string]string{chosen: "chosen.txt", other: "other.txt"} {
		path := filepath.Join(worktreeRoot(repo), key)
		if out, err := gitOutput(repo, "worktree", "add", "-b", "openiter/"+key, path, "HEAD"); err != nil {
			t.Fatalf("worktree add: %v %s", err, out)
		}
		if err := os.WriteFile(filepath.Join(path, file), []byte("x\ny\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := svc.Update(func(data *Data) error {
			data.WorkWorktrees[key] = model.WorkWorktree{ID: key, IssueID: issue.ID, Executor: "codex", Branch: "openiter/" + key, Path: path, Status: "ready", Space: user.Space, Owner: user.Name, Created: time.Now().UTC()}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	// 推进到待评审：选方案要求 issue 处于 review 态。
	if _, err := svc.MoveWorkIssue(user, issue.ID, model.IssueReview); err != nil {
		t.Fatal(err)
	}

	// 横向对比：两行都就绪，各自算出文件数与新增行。
	rows, err := svc.CompareWorktrees(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("对比表应有两条方案：%+v", rows)
	}
	byID := map[string]WorktreeCompare{}
	for _, row := range rows {
		byID[row.WorktreeID] = row
	}
	for _, key := range []string{chosen, other} {
		row, ok := byID[key]
		if !ok || row.Status != "ready" || row.Files != 1 || row.Additions != 2 {
			t.Fatalf("方案 %s 对比结果异常：%+v", key, row)
		}
	}

	// 选方案：issue 记下选中项。
	if got, err := svc.SelectWorktree(user, issue.ID, chosen); err != nil || got.SelectedWorktree != chosen {
		t.Fatalf("选方案应记录选中项：%v %+v", err, got)
	}

	// 合并选中 + 自动丢弃其余：选中改动进主工作树，未选中的改动与分支都不残留。
	if got, err := svc.MergeSelectedWorktree(user, issue.ID); err != nil {
		t.Fatalf("合并选中方案应成功：%v", err)
	} else if got.State != model.IssueDone || got.Review != "approved" {
		t.Fatalf("合并后任务应关闭：%+v", got)
	}
	if _, err := os.Stat(filepath.Join(repo, "chosen.txt")); err != nil {
		t.Fatal("选中方案改动应合入主工作树")
	}
	if _, err := os.Stat(filepath.Join(repo, "other.txt")); !os.IsNotExist(err) {
		t.Fatal("未选中方案改动不应进入主工作树")
	}
	trees, err := svc.WorkWorktrees(user, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, tree := range trees {
		status[tree.ID] = tree.Status
	}
	if status[chosen] != "merged" || status[other] != "discarded" {
		t.Fatalf("选中应 merged、其余应 discarded：%+v", status)
	}
	// 未选中分支应被删除，不留垃圾分支。
	if out, err := gitOutput(repo, "branch", "--list", "openiter/"+other); err != nil {
		t.Fatalf("git branch: %v %s", err, out)
	} else if strings.TrimSpace(out) != "" {
		t.Fatalf("未选中分支应已删除，仍存在：%q", out)
	}
}

func TestWorktreeGroupUsesDistinctExecutors(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("未安装 git")
	}
	binary := filepath.Join(t.TempDir(), "worker")
	script := "#!/bin/sh\ncase \"$1\" in models|debug|--version) exit 0;; esac\nprintf 'worker output\\n' > worker.txt\nprintf '方案已完成\\n'\n"
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_OPENCODE_BIN", binary)
	t.Setenv("OPENITER_CODEX_BIN", binary)
	app := newTriggerTestApp(t)
	user := testTriggerUser()
	repo := initGitRepo(t)
	project, err := app.SaveLocalProject(user, LocalProjectInput{Name: "并行项目", ProjectDir: repo})
	if err != nil {
		t.Fatal(err)
	}
	issue, err := app.SaveWorkIssue(user, "", WorkIssueInput{Title: "比较两个方案", WorkspaceID: project.ID})
	if err != nil {
		t.Fatal(err)
	}
	workers, err := app.CreateWorktreeGroup(context.Background(), user, issue.ID, WorktreeInput{Executors: []string{"opencode", "codex"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(workers) != 2 || workers[0].Executor != "opencode" || workers[1].Executor != "codex" || workers[0].Path == workers[1].Path {
		t.Fatalf("应按选择派生两个隔离执行端：%+v", workers)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		trees, err := app.WorkWorktrees(user, issue.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(trees) == 2 && trees[0].Status == "ready" && trees[1].Status == "ready" {
			for _, tree := range trees {
				if _, err := os.Stat(filepath.Join(tree.Path, "worker.txt")); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(filepath.Join(repo, "worker.txt")); !os.IsNotExist(err) {
				t.Fatal("并行产物不应写入主工作区")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	trees, _ := app.WorkWorktrees(user, issue.ID)
	t.Fatalf("两个方案未完成：%+v", trees)
}

// initGitRepo 建一个带初始提交的临时仓库，供工作树用例复用。
func initGitRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "user.email", "test@example.com"}, {"config", "user.name", "test"},
	} {
		if out, err := gitOutput(repo, args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := gitOutput(repo, "add", "-A"); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	if out, err := gitOutput(repo, "commit", "-q", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
	return repo
}
