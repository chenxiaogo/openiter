package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"openiter/internal/model"
)

// 并行工作树（对齐 Orca）：同一 Issue 可以派生多个 worker，各自跑在独立的
// Git worktree + 独立分支上，互不覆盖；结果以 diff 形式回传评审。
// 服务端只依赖本机 git，不引入额外运行时。

// WorktreeInput 是派生 worker 的入参。
type WorktreeInput struct {
	Executor  string   `json:"executor"`
	Executors []string `json:"executors,omitempty"`
	// WorkspaceID 指定项目目录；留空沿用 Issue 上登记的项目。
	WorkspaceID string `json:"workspaceId"`
	// Question 是给这个 worker 的补充指令，留空用 Issue 标题与描述。
	Question string `json:"question"`
	// Variant 是方案名（如「保守修复」「重构版」），用于对比多个 worker 的结果。
	Variant string `json:"variant"`
	// Count 一次派生几个 worker：同一任务让多个 Agent 并行试方案（Orca 式对比）。
	Count int `json:"count"`
}

// WorktreeCompare 是多方案对比结果：每个 worker 一行，便于挑一个合并。
type WorktreeCompare struct {
	WorktreeID string `json:"worktreeId"`
	Variant    string `json:"variant,omitempty"`
	Executor   string `json:"executor"`
	Branch     string `json:"branch"`
	Status     string `json:"status"`
	Files      int    `json:"files"`
	Additions  int    `json:"additions"`
	Deletions  int    `json:"deletions"`
	// Seconds / Cost 让对比表能横向比「耗时、成本」，而不只是改动量。
	Seconds float64 `json:"seconds"`
	Cost    float64 `json:"cost"`
	Summary string  `json:"summary,omitempty"`
	Error   string  `json:"error,omitempty"`
}

// WorktreeDiff 是工作树相对基准提交的改动，用于评审。
type WorktreeDiff struct {
	WorktreeID string `json:"worktreeId"`
	Branch     string `json:"branch"`
	Stat       string `json:"stat"`
	Patch      string `json:"patch"`
	Files      int    `json:"files"`
}

// WorkWorktrees 返回某个 Issue 下的工作树，按创建时间排序。
func (a *Service) WorkWorktrees(user model.User, issueID string) ([]model.WorkWorktree, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	issue, exists := data.WorkIssues[issueID]
	if !exists || !workIssueVisible(issue, user) {
		return nil, ErrWorkIssueNotFound
	}
	list := make([]model.WorkWorktree, 0, 4)
	for _, tree := range data.WorkWorktrees {
		if tree.IssueID == issueID {
			list = append(list, tree)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.Before(list[j].Created) })
	return list, nil
}

// CreateWorktree 为 Issue 派生一个 worker：建分支、建工作树、起执行。
// 多个 worker 可以并行，彼此看不到对方的改动。
func (a *Service) CreateWorktree(ctx context.Context, user model.User, issueID string, in WorktreeInput) (model.WorkWorktree, error) {
	issue, _, err := a.WorkIssue(user, issueID)
	if err != nil {
		return model.WorkWorktree{}, err
	}
	if issue.State == model.IssueDone {
		return model.WorkWorktree{}, errors.New("任务已关闭，请先重新打开")
	}
	executor := strings.TrimSpace(in.Executor)
	if executor == "" {
		data, err := a.Data()
		if err != nil {
			return model.WorkWorktree{}, err
		}
		executor, _, _ = resolveIssueAssignment(&data, issue.Assignee, issueAgentIDs(issue, &data))
	}
	if executor == "" {
		return model.WorkWorktree{}, errors.New("请选择要派生的执行器")
	}
	if !ChatExecutorNeedsProject(executor) {
		return model.WorkWorktree{}, errors.New("并行工作树需要 CLI 执行器")
	}
	workspaceID := strings.TrimSpace(in.WorkspaceID)
	if workspaceID == "" {
		workspaceID = issue.WorkspaceID
	}
	project, err := a.SelectedChatProject(user, workspaceID)
	if err != nil {
		return model.WorkWorktree{}, err
	}
	if project.ProjectDir == "" {
		return model.WorkWorktree{}, errors.New("请先给任务选择项目目录")
	}
	if _, err := gitOutput(project.ProjectDir, "rev-parse", "--is-inside-work-tree"); err != nil {
		return model.WorkWorktree{}, errors.New("项目目录不是 Git 仓库，无法派生并行工作树")
	}
	base, err := gitOutput(project.ProjectDir, "rev-parse", "HEAD")
	if err != nil {
		return model.WorkWorktree{}, errors.New("项目还没有提交，无法派生并行工作树")
	}
	return a.createWorktree(ctx, user, issue, executor, workspaceID, project.ProjectDir, strings.TrimSpace(base), in)
}

// CreateWorktreeGroup 一次派生多个 worker：同一任务让多个 Agent 并行试方案，结果可横向对比。
// 每个 worker 独立分支、独立目录，互不覆盖；返回全部工作树。
func (a *Service) CreateWorktreeGroup(ctx context.Context, user model.User, issueID string, in WorktreeInput) ([]model.WorkWorktree, error) {
	count := min(max(in.Count, 1), 4)
	selected := make([]string, 0, len(in.Executors))
	seen := make(map[string]bool, len(in.Executors))
	for _, raw := range in.Executors {
		id := normalizeChatExecutorID(raw)
		if seen[id] {
			continue
		}
		info, ok := resolveChatExecutor(id)
		if !ok || info.Kind != "cli" || !info.Available {
			return nil, fmt.Errorf("执行器 %q 未安装或不支持并行工作树", raw)
		}
		seen[id] = true
		selected = append(selected, id)
		if len(selected) > 4 {
			return nil, errors.New("最多选择 4 个并行执行器")
		}
	}
	if len(selected) > 0 {
		count = len(selected)
	}
	list := make([]model.WorkWorktree, 0, count)
	for index := 0; index < count; index++ {
		current := in
		if len(selected) > 0 {
			current.Executor = selected[index]
		}
		// 多方案时按序号区分方案名，便于在对比表里挑一个合并。
		if count > 1 {
			label := strings.TrimSpace(in.Variant)
			if label == "" {
				label = "方案"
			}
			current.Variant = fmt.Sprintf("%s %d", label, index+1)
		}
		tree, err := a.CreateWorktree(ctx, user, issueID, current)
		if err != nil {
			// 已经派生成功的 worker 保留，失败的如实返回，避免整体回滚丢掉并行成果。
			if len(list) == 0 {
				return nil, err
			}
			return list, fmt.Errorf("第 %d 个 worker 派生失败：%w", index+1, err)
		}
		list = append(list, tree)
	}
	return list, nil
}

// CompareWorktrees 横向对比同一任务的多个 worker：文件数、增删行数、耗时、成本、状态。
func (a *Service) CompareWorktrees(user model.User, issueID string) ([]WorktreeCompare, error) {
	trees, err := a.WorkWorktrees(user, issueID)
	if err != nil {
		return nil, err
	}
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	// 按执行 ID 索引耗时与真实 token 成本，让对比表能横向比「谁快、谁省」。
	type execStat struct {
		seconds float64
		cost    float64
	}
	stats := map[string]execStat{}
	for _, execution := range data.ChatExecutions {
		end := execution.Finished
		if end.IsZero() {
			end = time.Now().UTC()
		}
		seconds := 0.0
		if !execution.Started.IsZero() && end.After(execution.Started) {
			seconds = end.Sub(execution.Started).Seconds()
		}
		cost := 0.0
		for _, usage := range data.AIUsage {
			if usage.Detail == execution.ID {
				cost += usage.Cost
			}
		}
		if cost == 0 {
			cost = workCost(seconds)
		}
		stats[execution.ID] = execStat{seconds, cost}
	}
	list := make([]WorktreeCompare, 0, len(trees))
	for _, tree := range trees {
		row := WorktreeCompare{WorktreeID: tree.ID, Variant: tree.Variant, Executor: tree.Executor, Branch: tree.Branch, Status: tree.Status, Summary: tree.Summary, Error: tree.Error}
		if stat, ok := stats[tree.ExecutionID]; ok {
			row.Seconds, row.Cost = stat.seconds, stat.cost
		}
		if tree.Status == "ready" || tree.Status == "merged" {
			if diff, err := a.WorktreeDiff(user, tree.ID); err == nil {
				row.Files = diff.Files
				row.Additions, row.Deletions = diffCounts(diff.Patch)
			}
		}
		list = append(list, row)
	}
	return list, nil
}

// diffCounts 统计 patch 里的新增与删除行数（忽略文件头）。
func diffCounts(patch string) (int, int) {
	added, removed := 0, 0
	for _, line := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
			continue
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}

func (a *Service) createWorktree(ctx context.Context, user model.User, issue model.WorkIssue, executor, workspaceID, projectDir, base string, in WorktreeInput) (model.WorkWorktree, error) {
	key := "wt-" + id()
	branch := "openiter/" + key
	root := worktreeRoot(projectDir)
	path := filepath.Join(root, key)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return model.WorkWorktree{}, fmt.Errorf("无法创建工作树目录：%w", err)
	}
	if _, err := gitOutput(projectDir, "worktree", "add", "-b", branch, path, "HEAD"); err != nil {
		return model.WorkWorktree{}, fmt.Errorf("创建并行工作树失败：%w", err)
	}
	now := time.Now().UTC()
	tree := model.WorkWorktree{
		ID: key, IssueID: issue.ID, Executor: executor, Branch: branch, Path: path,
		Base: base, Variant: in.Variant, Status: "pending", Owner: user.Name,
		Space: user.Space, OrgID: user.OrgID, Created: now, Updated: now,
	}
	if err := a.Update(func(data *Data) error {
		data.WorkWorktrees[key] = tree
		return nil
	}); err != nil {
		_, _ = gitOutput(projectDir, "worktree", "remove", "--force", path)
		return model.WorkWorktree{}, err
	}
	// 起执行：worker 在自己的工作树里干活，执行器看到的就是这份隔离副本。
	question := strings.TrimSpace(in.Question)
	if question == "" {
		question = issue.Title
		if body := strings.TrimSpace(issue.Body); body != "" {
			question += "\n\n" + body
		}
	}
	execution, err := a.StartChatExecution(ctx, user, ChatExecutionRequest{
		SessionID: issue.SessionID, Executor: executor, WorkspaceID: workspaceID,
		Question: question, WorktreeID: key,
	})
	if err != nil {
		_ = a.Update(func(data *Data) error {
			current := data.WorkWorktrees[key]
			current.Status, current.Error, current.Updated = "discarded", err.Error(), time.Now().UTC()
			data.WorkWorktrees[key] = current
			return nil
		})
		return model.WorkWorktree{}, err
	}
	tree.Status, tree.ExecutionID = "running", execution.ID
	return tree, nil
}

// pendingWorktree 校验当前用户能否启动指定工作树。
func pendingWorktree(data *Data, user model.User, key, executor string) (model.WorkWorktree, error) {
	tree, exists := data.WorkWorktrees[key]
	issue := data.WorkIssues[tree.IssueID]
	if !exists || tree.Owner != user.Name || !workIssueVisible(issue, user) {
		return model.WorkWorktree{}, errors.New("并行工作树不存在")
	}
	if tree.Status != "pending" || tree.Executor != executor {
		return model.WorkWorktree{}, errors.New("并行工作树不可启动或执行器已变更")
	}
	if issue.State == model.IssueDone || issue.Triage {
		return model.WorkWorktree{}, errors.New("当前任务不可派生并行方案")
	}
	for _, blockerID := range issue.BlockedBy {
		if data.WorkIssues[blockerID].State != model.IssueDone {
			return model.WorkWorktree{}, errors.New("任务仍有未完成的前置任务")
		}
	}
	return tree, nil
}

// SyncWorktreeExecution 在执行结束后把工作树状态推进到待评审或失败。
// 多方案场景下 worker 不回写 issue.ExecutionID，这里负责把 Issue 推进到评审，
// 让用户能在对比表里挑一个方案合并。
func (a *Service) SyncWorktreeExecution(execution model.ChatExecution, output string) {
	var readyTree model.WorkWorktree
	var issueID string
	_ = a.Update(func(data *Data) error {
		for key, tree := range data.WorkWorktrees {
			if tree.ExecutionID != execution.ID {
				continue
			}
			tree.Updated = time.Now().UTC()
			switch execution.Status {
			case "completed":
				tree.Status, tree.Summary = "ready", strings.TrimSpace(output)
			case "failed", "cancelled":
				tree.Status, tree.Error = "discarded", execution.Error
			}
			data.WorkWorktrees[key] = tree
			issueID = tree.IssueID
			if tree.Status == "ready" && tree.Summary != "" {
				readyTree = tree
			}
			return nil
		}
		return nil
	})
	if issueID == "" {
		return
	}
	// 该 Issue 下只要还有 running/pending 的 worker 就先不进评审；全部结束后再推进。
	data, err := a.Data()
	if err != nil {
		return
	}
	// worker 产物自动归档（事务外执行：Update 持写锁，事务内嵌套 Update 会死锁）。
	if readyTree.Status == "ready" && readyTree.Summary != "" {
		owner := model.User{Name: readyTree.Owner, Space: readyTree.Space, OrgID: readyTree.OrgID, Role: "member"}
		_, _ = a.SaveWorkArtifact(owner, "", model.WorkArtifact{
			Name: "worker 摘要 · " + readyTree.Branch, ContentType: "text/markdown",
			Content: readyTree.Summary, IssueID: issueID, ExecutionID: execution.ID,
		})
	}
	running, ready := false, false
	for _, tree := range data.WorkWorktrees {
		if tree.IssueID != issueID {
			continue
		}
		switch tree.Status {
		case "running", "pending":
			running = true
		case "ready":
			ready = true
		}
	}
	if running || !ready {
		return
	}
	_ = a.Update(func(data *Data) error {
		issue, exists := data.WorkIssues[issueID]
		if !exists || issue.State == model.IssueDone || issue.State == model.IssueReview {
			return nil
		}
		now := time.Now().UTC()
		issue.State, issue.Updated = model.IssueReview, now
		data.WorkIssues[issueID] = issue
		a.pushWorkInbox(data, issue, "review", "多方案已就绪，等待挑选："+issue.Title, "并行 worker 已完成，横向对比后选一个方案合并。")
		return nil
	})
}

// WorktreeDiff 生成工作树相对基准提交的 diff，供评审逐行查看。
func (a *Service) WorktreeDiff(user model.User, key string) (WorktreeDiff, error) {
	data, err := a.Data()
	if err != nil {
		return WorktreeDiff{}, err
	}
	tree, exists := data.WorkWorktrees[key]
	if !exists || tree.ID == "" || tree.Space != user.Space || (tree.OrgID != "" && tree.OrgID != user.OrgID) {
		return WorktreeDiff{}, errors.New("并行工作树不存在")
	}
	if stat, err := os.Stat(tree.Path); err != nil || !stat.IsDir() {
		return WorktreeDiff{}, errors.New("并行工作树目录不可用")
	}
	if _, err := gitOutput(tree.Path, "add", "-A"); err != nil {
		return WorktreeDiff{}, err
	}
	stat, _ := gitOutput(tree.Path, "diff", "--cached", "--stat")
	patch, _ := gitOutput(tree.Path, "diff", "--cached", "--unified=3")
	files, _ := gitOutput(tree.Path, "diff", "--cached", "--name-only")
	return WorktreeDiff{
		WorktreeID: key, Branch: tree.Branch, Stat: stat, Patch: patch,
		Files: len(strings.Fields(files)),
	}, nil
}

// MergeWorktree 把工作树改动落到主分支：只允许评审通过后合并。
func (a *Service) MergeWorktree(user model.User, key string) (model.WorkWorktree, error) {
	data, err := a.Data()
	if err != nil {
		return model.WorkWorktree{}, err
	}
	tree, exists := data.WorkWorktrees[key]
	if !exists || tree.ID == "" || tree.Space != user.Space || (tree.OrgID != "" && tree.OrgID != user.OrgID) {
		return model.WorkWorktree{}, errors.New("并行工作树不存在")
	}
	if tree.Status != "ready" {
		return model.WorkWorktree{}, errors.New("只有待评审的工作树可以合并")
	}
	if _, err := gitOutput(tree.Path, "add", "-A"); err != nil {
		return model.WorkWorktree{}, err
	}
	if _, err := gitOutput(tree.Path, "commit", "-m", "openiter: "+tree.Branch); err != nil {
		return model.WorkWorktree{}, fmt.Errorf("提交工作树改动失败：%w", err)
	}
	// 回到主工作树合并分支，冲突时保持工作树不动，交回人工处理。
	main, err := a.worktreeMainDir(tree)
	if err != nil {
		return model.WorkWorktree{}, err
	}
	if _, err := gitOutput(main, "merge", "--no-ff", "-m", "openiter: merge "+tree.Branch, tree.Branch); err != nil {
		return model.WorkWorktree{}, fmt.Errorf("合并失败（可能有冲突）：%w", err)
	}
	tree.Status, tree.Updated = "merged", time.Now().UTC()
	_ = a.Update(func(data *Data) error {
		data.WorkWorktrees[key] = tree
		return nil
	})
	return tree, nil
}

// DiscardWorktree 丢弃工作树：删目录、删分支，改动不再回传。
func (a *Service) DiscardWorktree(user model.User, key string) error {
	data, err := a.Data()
	if err != nil {
		return err
	}
	tree, exists := data.WorkWorktrees[key]
	if !exists || tree.ID == "" || tree.Space != user.Space || (tree.OrgID != "" && tree.OrgID != user.OrgID) {
		return errors.New("并行工作树不存在")
	}
	if tree.Status == "running" {
		return errors.New("worker 正在执行，请先停止执行")
	}
	if main, err := a.worktreeMainDir(tree); err == nil {
		_, _ = gitOutput(main, "worktree", "remove", "--force", tree.Path)
		_, _ = gitOutput(main, "branch", "-D", tree.Branch)
	}
	return a.Update(func(data *Data) error {
		current := data.WorkWorktrees[key]
		current.Status, current.Updated = "discarded", time.Now().UTC()
		data.WorkWorktrees[key] = current
		return nil
	})
}

// worktreeMainDir 通过 git worktree list 找到主工作树目录。
func (a *Service) worktreeMainDir(tree model.WorkWorktree) (string, error) {
	out, err := gitOutput(tree.Path, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok {
			return strings.TrimSpace(path), nil
		}
	}
	return "", errors.New("找不到主工作树")
}

// worktreeRoot 把工作树集中放在项目同级目录，避免污染仓库。
func worktreeRoot(projectDir string) string {
	clean := filepath.Clean(projectDir)
	return filepath.Join(filepath.Dir(clean), "."+filepath.Base(clean)+"-worktrees")
}

func gitOutput(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if text != "" {
			return text, fmt.Errorf("%s", strings.SplitN(text, "\n", 2)[0])
		}
		return text, err
	}
	return text, nil
}
