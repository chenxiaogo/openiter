package service

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"openiter/internal/model"
)

const (
	executionDiffMaxPatch        = 16000
	executionDiffMaxFiles        = 60
	executionSnapshotMaxFiles    = 3000
	executionSnapshotMaxFileSize = 64 << 10
)

type executionWorkspaceSnapshot map[string]string

var executionSnapshotSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, ".cache": true,
	".next": true, "dist": true, "build": true, "target": true,
	".playwright-cli": true,
}

// executionWorkspaceBaseline 记录执行开始前的工作区状态。
// Git 仓库里是用 diff HEAD 采集的，用户原本就未提交的改动也会被算进来，
// 所以同时记一份现状，结束时做差，只留下本次执行真正改动的文件和片段。
func executionWorkspaceBaseline(directory string) executionWorkspaceSnapshot {
	return snapshotExecutionWorkspace(directory)
}

type executionDiffState struct {
	directory string
	baseline  executionWorkspaceSnapshot
}

// ChatExecutionLiveDiff 给执行中的任务算一份当前工作区改动，让前端边跑边看到像 git 一样的差异；
// 执行结束（或在别处保存过）后以落库的 diff 为准，这里返回 nil。
func (a *Service) ChatExecutionLiveDiff(user User, key string) *model.ChatExecutionDiff {
	execution, err := a.ChatExecution(user, key)
	if err != nil || !execution.Finished.IsZero() || execution.Status != "running" {
		return nil
	}
	state, ok := a.executionDiffs.Load(key)
	if !ok {
		return nil
	}
	snapshot, _ := state.(executionDiffState)
	return collectExecutionWorkspaceDiff(snapshot.directory, snapshot.baseline)
}

func isExecutionGitWorktree(directory string) bool {
	inside, err := gitOutput(directory, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(inside) == "true"
}

// collectExecutionWorkspaceDiff 在 Git 仓库中采集 git diff，在普通目录中比较执行前后快照。
func collectExecutionWorkspaceDiff(directory string, baseline executionWorkspaceSnapshot) *model.ChatExecutionDiff {
	dir := strings.TrimSpace(directory)
	if dir == "" {
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	if isExecutionGitWorktree(dir) {
		if baseline == nil {
			return collectGitWorkspaceDiff(dir)
		}
		return collectGitExecutionDiff(dir, baseline)
	}
	if baseline == nil {
		return &model.ChatExecutionDiff{Error: "无法读取原 Git 工作区的改动"}
	}
	return collectSnapshotWorkspaceDiff(dir, baseline)
}

func documentationOnlyDiff(diff *model.ChatExecutionDiff) bool {
	if diff == nil || diff.Error != "" || len(diff.Files) == 0 || len(diff.Files) >= executionDiffMaxFiles {
		return false
	}
	for _, file := range diff.Files {
		status, path, ok := strings.Cut(file, " ")
		if !ok || (status != "A" && status != "M" && status != "D") {
			return false
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".md", ".markdown", ".rst", ".adoc":
		default:
			return false
		}
	}
	return true
}

func collectGitWorkspaceDiff(dir string) *model.ChatExecutionDiff {
	result := &model.ChatExecutionDiff{Scope: "git-worktree"}
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		result.Error = "无法读取 Git 工作区根目录"
		return result
	}
	projectPaths := []string{"--", ".", ":(exclude,glob)**/.playwright-cli/**"}
	stat, err := gitOutput(dir, append([]string{"diff", "HEAD", "--stat"}, projectPaths...)...)
	if err != nil {
		stat, _ = gitOutput(dir, append([]string{"diff", "--stat"}, projectPaths...)...)
	}
	patch, err := gitOutput(dir, append([]string{"diff", "HEAD", "--unified=3"}, projectPaths...)...)
	if err != nil {
		patch, _ = gitOutput(dir, append([]string{"diff", "--unified=3"}, projectPaths...)...)
	}
	status, statusErr := gitOutput(dir, append([]string{"--no-optional-locks", "status", "--porcelain=v2", "-z", "--untracked-files=all"}, projectPaths...)...)
	if statusErr != nil {
		result.Error = "无法读取完整的 Git 文件状态"
		status = ""
	}
	var extra strings.Builder
	for status != "" && len(result.Files) < executionDiffMaxFiles {
		var line string
		line, status, _ = strings.Cut(status, "\x00")
		kind, rest, _ := strings.Cut(line, " ")
		var code, path string
		switch kind {
		case "?":
			code, path = "??", rest
		case "1", "2", "u":
			fieldCount := 9
			if kind == "2" {
				fieldCount = 10
				_, status, _ = strings.Cut(status, "\x00")
			} else if kind == "u" {
				fieldCount = 11
			}
			fields := strings.SplitN(line, " ", fieldCount)
			if len(fields) != fieldCount {
				continue
			}
			code, path = strings.ReplaceAll(fields[1], ".", ""), fields[fieldCount-1]
		default:
			continue
		}
		result.Files = append(result.Files, code+" "+path)
		if !strings.Contains(code, "?") || len(patch)+extra.Len() >= executionDiffMaxPatch {
			continue
		}
		full := filepath.Join(root, path)
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() || info.Size() > executionSnapshotMaxFileSize {
			continue
		}
		content, err := os.ReadFile(full)
		if err != nil || !isTextContent(content) {
			continue
		}
		fmt.Fprintf(&extra, "\ndiff --git a/%s b/%s\nnew file\n--- /dev/null\n+++ b/%s\n", path, path, path)
		for _, text := range strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n") {
			extra.WriteByte('+')
			extra.WriteString(text)
			extra.WriteByte('\n')
		}
	}
	result.Stat = truncateExecutionDiff(stat, 2000)
	result.Patch = truncateExecutionDiff(patch+extra.String(), executionDiffMaxPatch)
	return result
}

// collectGitExecutionDiff 先看 git 工作区里有哪些文件的 HEAD 对比结果变了，
// 再把执行前后的文件内容差成统一的 patch（新增文件没有 HEAD 版本，只能这样得到内容）。
func collectGitExecutionDiff(dir string, baseline executionWorkspaceSnapshot) *model.ChatExecutionDiff {
	after := snapshotExecutionWorkspace(dir)
	result := &model.ChatExecutionDiff{Scope: "git-worktree"}
	if len(baseline) == 0 && len(after) == 0 {
		result.Error = "无法读取工作区文件内容，Git 改动无法按文件展示"
		return result
	}
	paths := make([]string, 0, len(baseline)+len(after))
	seen := make(map[string]bool, len(baseline)+len(after))
	for path := range baseline {
		seen[path] = true
		paths = append(paths, path)
	}
	for path := range after {
		if !seen[path] {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	var patch strings.Builder
	var stat strings.Builder
	var statuses map[string]bool
	for _, path := range paths {
		if len(result.Files) >= executionDiffMaxFiles {
			break
		}
		oldText, hadBefore := baseline[path]
		newText, hasAfter := after[path]
		if hadBefore && hasAfter && oldText == newText {
			continue
		}
		if hasAfter {
			if statuses == nil {
				statuses = gitWorkspaceFiles(dir)
			}
			if !statuses[path] {
				// 既不在 .gitignore 里，也不是 git 跟踪或新增的文件，不算工作区改动。
				continue
			}
		}
		status := "M"
		switch {
		case !hadBefore:
			status = "A"
		case !hasAfter:
			status = "D"
		}
		result.Files = append(result.Files, status+" "+path)
		if patch.Len() >= executionDiffMaxPatch {
			continue
		}
		fmt.Fprintf(&patch, "diff --git a/%s b/%s\n", path, path)
		if status == "A" {
			patch.WriteString("new file\n--- /dev/null\n")
		} else {
			fmt.Fprintf(&patch, "--- a/%s\n", path)
		}
		if status == "D" {
			patch.WriteString("+++ /dev/null\n")
		} else {
			fmt.Fprintf(&patch, "+++ b/%s\n", path)
		}
		writeLineDiff(&patch, oldText, newText)
		added, deleted := countSnapshotLines(oldText, newText, hadBefore && status != "A", hasAfter && status != "D")
		fmt.Fprintf(&stat, " %s | %d %s\n", path, added+deleted, strings.Repeat("+", cappedCount(added))+strings.Repeat("-", cappedCount(deleted)))
	}
	if len(result.Files) > 0 {
		result.Stat = truncateExecutionDiff(strings.TrimSpace(stat.String()), 2000)
	}
	result.Patch = truncateExecutionDiff(patch.String(), executionDiffMaxPatch)
	return result
}

// gitWorkspaceFiles 列出 git 眼中的工作区文件（跟踪的、新增的、未被忽略的），键是仓库相对路径。
// 列表只用来过滤被 .gitignore 忽略的文件，不关心每个文件的具体状态。
func gitWorkspaceFiles(dir string) map[string]bool {
	files := make(map[string]bool)
	status, err := gitOutput(dir, "--no-optional-locks", "status", "--porcelain=v2", "-z", "--untracked-files=all")
	if err != nil {
		return files
	}
	for status != "" {
		var line string
		line, status, _ = strings.Cut(status, "\x00")
		kind, rest, _ := strings.Cut(line, " ")
		var path string
		switch kind {
		case "?":
			path = rest
		case "1", "2", "u":
			fieldCount := 9
			if kind == "2" {
				fieldCount = 10
				_, status, _ = strings.Cut(status, "\x00")
			} else if kind == "u" {
				fieldCount = 11
			}
			fields := strings.SplitN(line, " ", fieldCount)
			if len(fields) != fieldCount {
				continue
			}
			path = fields[fieldCount-1]
		default:
			continue
		}
		files[path] = true
	}
	return files
}

// writeLineDiff 用最长公共子序列算出执行前后的逐行差异，未动的行保持上下文，
// 这样看到的是本次执行真正改了哪几行，而不是整个文件的新旧对比。
func writeLineDiff(out *strings.Builder, oldText, newText string) {
	splitLines := func(text string) []string {
		return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	}
	oldLines, newLines := splitLines(oldText), splitLines(newText)
	const maxDiffCells = 4_000_000
	if uint64(len(oldLines))*uint64(len(newLines)) > maxDiffCells {
		writeSnapshotLines(out, oldText, newText, true, true)
		return
	}
	// lcs[i][j] = oldLines[i:] 与 newLines[j:] 的最长公共子序列长度
	lcs := make([][]int, len(oldLines)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(newLines)+1)
	}
	for i := len(oldLines) - 1; i >= 0; i-- {
		for j := len(newLines) - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	changed := make([]string, 0, len(oldLines)+len(newLines))
	for i, j := 0, 0; i < len(oldLines) || j < len(newLines); {
		switch {
		case i < len(oldLines) && j < len(newLines) && oldLines[i] == newLines[j]:
			changed = append(changed, " "+oldLines[i])
			i, j = i+1, j+1
		case j < len(newLines) && (i == len(oldLines) || lcs[i][j+1] >= lcs[i+1][j]):
			changed = append(changed, "+"+newLines[j])
			j++
		default:
			changed = append(changed, "-"+oldLines[i])
			i++
		}
	}
	out.WriteString("@@\n")
	for _, line := range trimDiffContext(changed) {
		out.WriteString(line)
		out.WriteByte('\n')
	}
}

// trimDiffContext 去掉改动块两端各 3 行以外的上下文，与 git 默认的 -U3 一致。
func trimDiffContext(lines []string) []string {
	keep := make([]bool, len(lines))
	for i, line := range lines {
		if !strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "-") {
			continue
		}
		for j := i - 3; j <= i+3; j++ {
			if j >= 0 && j < len(lines) {
				keep[j] = true
			}
		}
	}
	trimmed := make([]string, 0, len(lines))
	skipped := false
	for i, line := range lines {
		if keep[i] {
			trimmed = append(trimmed, line)
			skipped = false
			continue
		}
		if !skipped {
			trimmed = append(trimmed, " …")
			skipped = true
		}
	}
	return trimmed
}

func cappedCount(n int) int {
	if n > 20 {
		return 20
	}
	return n
}

func countSnapshotLines(oldText, newText string, hadBefore, hasAfter bool) (int, int) {
	added, deleted := 0, 0
	if hadBefore {
		deleted = strings.Count(strings.ReplaceAll(oldText, "\r\n", "\n"), "\n") + 1
	}
	if hasAfter {
		added = strings.Count(strings.ReplaceAll(newText, "\r\n", "\n"), "\n") + 1
	}
	return added, deleted
}

func snapshotExecutionWorkspace(directory string) executionWorkspaceSnapshot {
	directory = filepath.Clean(directory)
	snapshot := make(executionWorkspaceSnapshot)
	count := 0
	_ = filepath.WalkDir(directory, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			if path != directory {
				if executionSnapshotSkipDirs[entry.Name()] {
					return filepath.SkipDir
				}
				if _, err := os.Lstat(filepath.Join(path, ".git")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		count++
		if count > executionSnapshotMaxFiles {
			return filepath.SkipAll
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > executionSnapshotMaxFileSize {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil || !isTextContent(content) {
			return nil
		}
		rel, err := filepath.Rel(directory, path)
		if err == nil {
			snapshot[filepath.ToSlash(rel)] = string(content)
		}
		return nil
	})
	return snapshot
}

func collectSnapshotWorkspaceDiff(directory string, before executionWorkspaceSnapshot) *model.ChatExecutionDiff {
	after := snapshotExecutionWorkspace(directory)
	paths := make([]string, 0, len(before)+len(after))
	seen := make(map[string]bool, len(before)+len(after))
	for path := range before {
		seen[path] = true
		paths = append(paths, path)
	}
	for path := range after {
		if !seen[path] {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	result := &model.ChatExecutionDiff{Scope: "directory-snapshot"}
	var patch strings.Builder
	added, modified, deleted := 0, 0, 0
	for _, path := range paths {
		oldText, hadBefore := before[path]
		newText, hasAfter := after[path]
		if hadBefore && hasAfter && oldText == newText {
			continue
		}
		if len(result.Files) >= executionDiffMaxFiles {
			break
		}
		status := "M"
		switch {
		case !hadBefore:
			status, added = "A", added+1
		case !hasAfter:
			// An existing file may be omitted by the snapshot limits or a read failure.
			if _, err := os.Lstat(filepath.Join(directory, filepath.FromSlash(path))); !os.IsNotExist(err) {
				continue
			}
			status, deleted = "D", deleted+1
		default:
			modified++
		}
		result.Files = append(result.Files, status+" "+path)
		if patch.Len() >= executionDiffMaxPatch {
			continue
		}
		fmt.Fprintf(&patch, "diff --file a/%s b/%s\n", path, path)
		if hadBefore {
			fmt.Fprintf(&patch, "--- a/%s\n", path)
		} else {
			patch.WriteString("--- /dev/null\n")
		}
		if hasAfter {
			fmt.Fprintf(&patch, "+++ b/%s\n", path)
		} else {
			patch.WriteString("+++ /dev/null\n")
		}
		writeSnapshotLines(&patch, oldText, newText, hadBefore, hasAfter)
	}
	if len(result.Files) > 0 {
		result.Stat = fmt.Sprintf("%d 个文件有改动（新增 %d，修改 %d，删除 %d）", len(result.Files), added, modified, deleted)
	}
	result.Patch = truncateExecutionDiff(patch.String(), executionDiffMaxPatch)
	return result
}

func writeSnapshotLines(out *strings.Builder, oldText, newText string, hadBefore, hasAfter bool) {
	if hadBefore {
		for _, line := range strings.Split(strings.ReplaceAll(oldText, "\r\n", "\n"), "\n") {
			out.WriteByte('-')
			out.WriteString(line)
			out.WriteByte('\n')
		}
	}
	if hasAfter {
		for _, line := range strings.Split(strings.ReplaceAll(newText, "\r\n", "\n"), "\n") {
			out.WriteByte('+')
			out.WriteString(line)
			out.WriteByte('\n')
		}
	}
}

func isTextContent(content []byte) bool {
	return !strings.ContainsRune(string(content), '\x00')
}

func truncateExecutionDiff(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "\n…（改动过长，已截断）"
}
