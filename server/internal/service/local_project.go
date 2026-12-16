package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"openiter/internal/model"
)

// LocalProjectInput 是界面登记本机项目的入参。
type LocalProjectInput struct {
	ID               string   `json:"id,omitempty"`
	Name             string   `json:"name"`
	ProjectDir       string   `json:"projectDir"`
	TestCommand      []string `json:"testCommand,omitempty"`
	PlaywrightConfig string   `json:"playwrightConfig,omitempty"`
	Aliases          []string `json:"aliases,omitempty"`
	DeviceID         string   `json:"deviceId,omitempty"`
	OrgID            string   `json:"orgId,omitempty"`
	Space            string   `json:"space,omitempty"`
}

// LocalProjectView 是下发给界面的项目视图，附带探测到的测试命令与可用性。
type LocalProjectView struct {
	model.LocalProject
	Test      string `json:"test"`
	Git       bool   `json:"git"`
	Reachable bool   `json:"reachable"`
	Reason    string `json:"reason,omitempty"`
}

// DetectTestCommand 猜测项目的测试命令：优先 package.json 脚本，其次常见语言入口。
func DetectTestCommand(projectDir string) []string {
	if hasFile(projectDir, "package.json") {
		for _, script := range []string{"test", "test:unit", "vitest"} {
			if hasNPMScript(projectDir, script) {
				if hasFile(projectDir, "pnpm-lock.yaml") {
					return []string{"pnpm", "run", script}
				}
				if hasFile(projectDir, "yarn.lock") {
					return []string{"yarn", script}
				}
				return []string{"npm", "run", script}
			}
		}
	}
	if hasFile(projectDir, "go.mod") {
		return []string{"go", "test", "./..."}
	}
	if hasFile(projectDir, "pytest.ini") || hasFile(projectDir, "pyproject.toml") || hasFile(projectDir, "setup.py") {
		return []string{"python3", "-m", "pytest"}
	}
	if hasFile(projectDir, "Cargo.toml") {
		return []string{"cargo", "test"}
	}
	if hasFile(projectDir, "pom.xml") {
		return []string{"mvn", "-q", "test"}
	}
	if hasFile(projectDir, "build.gradle") || hasFile(projectDir, "build.gradle.kts") {
		return []string{"gradle", "test"}
	}
	if hasFile(projectDir, "Makefile") {
		return []string{"make", "test"}
	}
	return nil
}

func hasFile(dir, name string) bool {
	info, err := os.Stat(filepath.Join(dir, name))
	return err == nil && !info.IsDir()
}

func hasNPMScript(dir, script string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return false
	}
	return strings.Contains(string(raw), `"`+script+`"`)
}

// LocalDirEntry 是目录选择器里的一行：只下发目录名、绝对路径与是否 Git 工作树。
type LocalDirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Git  bool   `json:"git"`
}

// LocalDirListing 是「选择项目路径」接口的返回体，供前端逐层点选目录。
type LocalDirListing struct {
	Path      string          `json:"path"`
	Parent    string          `json:"parent,omitempty"`
	Git       bool            `json:"git"`
	Roots     []LocalDirEntry `json:"roots"`
	Entries   []LocalDirEntry `json:"entries"`
	Truncated bool            `json:"truncated,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// localBrowseLimit 限制单层目录返回数量，避免超大目录把界面和响应撑爆。
const localBrowseLimit = 400

// localBrowseRoots 返回允许浏览的根目录。显式配置 OPENITER_LOCAL_BROWSE_ROOTS
// （逗号分隔的绝对路径）时只认它，避免运维收紧范围后仍能浏览主目录；
// 未配置时回落到用户主目录与服务工作目录。
func localBrowseRoots() []string {
	candidates := make([]string, 0, 4)
	if raw := strings.TrimSpace(os.Getenv("OPENITER_LOCAL_BROWSE_ROOTS")); raw != "" {
		for _, item := range strings.Split(raw, ",") {
			if item = strings.TrimSpace(item); item != "" && filepath.IsAbs(item) {
				candidates = append(candidates, filepath.Clean(item))
			}
		}
	} else {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			candidates = append(candidates, filepath.Clean(home))
		}
		if cwd, err := os.Getwd(); err == nil {
			candidates = append(candidates, filepath.Clean(cwd))
		}
	}
	seen := make(map[string]bool, len(candidates))
	roots := make([]string, 0, len(candidates))
	for _, root := range candidates {
		if seen[root] {
			continue
		}
		seen[root] = true
		roots = append(roots, root)
	}
	return roots
}

func withinBrowseRoots(path string, roots []string) bool {
	for _, root := range roots {
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func isGitRoot(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

func browseRootName(path string) string {
	parts := strings.Split(strings.Trim(path, string(filepath.Separator)), string(filepath.Separator))
	if len(parts) == 0 || parts[len(parts)-1] == "" {
		return path
	}
	return parts[len(parts)-1]
}

// BrowseLocalDir 列出服务所在主机的目录，让界面像 WorkBuddy 一样点选项目路径，
// 而不是让用户手打绝对路径。path 为空时返回第一个根目录。
func BrowseLocalDir(raw string) (LocalDirListing, error) {
	roots := localBrowseRoots()
	listing := LocalDirListing{Roots: make([]LocalDirEntry, 0, len(roots)), Entries: []LocalDirEntry{}}
	for _, root := range roots {
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			continue
		}
		listing.Roots = append(listing.Roots, LocalDirEntry{Name: browseRootName(root), Path: root, Git: isGitRoot(root)})
	}
	target := strings.TrimSpace(raw)
	if target == "" {
		if len(listing.Roots) == 0 {
			return listing, errors.New("服务所在主机没有可浏览的目录")
		}
		target = listing.Roots[0].Path
	}
	if !filepath.IsAbs(target) {
		return listing, errors.New("请提供目录的绝对路径")
	}
	target = filepath.Clean(target)
	if !withinBrowseRoots(target, roots) {
		return listing, fmt.Errorf("只能浏览 %s 下的目录", strings.Join(roots, "、"))
	}
	info, err := os.Stat(target)
	if err != nil {
		return listing, fmt.Errorf("无法访问目录 %s", target)
	}
	if !info.IsDir() {
		return listing, errors.New("只能选择目录")
	}
	listing.Path = target
	listing.Git = isGitRoot(target)
	if parent := filepath.Dir(target); parent != target && withinBrowseRoots(parent, roots) {
		listing.Parent = parent
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		listing.Error = "无法读取该目录：" + err.Error()
		return listing, nil
	}
	for _, entry := range entries {
		name := entry.Name()
		// 隐藏目录（.git/.cache 等）对选择项目没有帮助，直接略过。
		if strings.HasPrefix(name, ".") {
			continue
		}
		child := filepath.Join(target, name)
		if entry.Type()&os.ModeSymlink != 0 {
			// 软链目录也要能进：IsDir() 对软链返回 false，需要跟随一次 Stat。
			if linked, err := os.Stat(child); err != nil || !linked.IsDir() {
				continue
			}
		} else if !entry.IsDir() {
			continue
		}
		if len(listing.Entries) >= localBrowseLimit {
			listing.Truncated = true
			break
		}
		listing.Entries = append(listing.Entries, LocalDirEntry{Name: name, Path: child, Git: isGitRoot(child)})
	}
	return listing, nil
}

// DetectPlaywrightConfig 在项目内查找 Playwright 配置，返回相对路径。
func DetectPlaywrightConfig(projectDir string) string {
	for _, name := range []string{"playwright.config.ts", "playwright.config.js", "playwright.config.mjs", "playwright.config.cjs"} {
		if hasFile(projectDir, name) {
			return name
		}
	}
	return ""
}

// LocalProjects 返回当前用户可见的本机项目列表，并标注可用性。
func (a *Service) LocalProjects(user model.User) ([]LocalProjectView, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	items := make([]LocalProjectView, 0, len(data.LocalProjects))
	for _, project := range data.LocalProjects {
		if !visibleProject(project, user) {
			continue
		}
		view := LocalProjectView{LocalProject: project}
		view.Test = strings.Join(project.TestCommand, " ")
		if view.Test == "" {
			view.Test = "未配置测试"
		}
		view.Git, view.Reachable, view.Reason = probeProject(project)
		items = append(items, view)
	}
	// 环境变量登记的工作区只读展示，保证老部署仍能在界面看到项目。
	if env, err := configuredLocalWorkspaces(); err == nil {
		for _, target := range env {
			if !target.accessible(user.Space, user.OrgID) {
				continue
			}
			if _, exists := data.LocalProjects[target.ID]; exists {
				continue
			}
			project := model.LocalProject{ID: target.ID, Name: target.Name, ProjectDir: target.ProjectDir,
				TestCommand: target.TestCommand, PlaywrightConfig: target.PlaywrightConfig, Aliases: target.Aliases}
			view := LocalProjectView{LocalProject: project, Test: target.testLabel()}
			view.Git, view.Reachable, view.Reason = probeProject(project)
			items = append(items, view)
		}
	}
	return items, nil
}

// ExportProject resolves the registered destination for a project visible in the current space.
func (a *Service) ExportProject(user model.User, projectID string) (model.LocalProject, error) {
	data, err := a.Data()
	if err != nil {
		return model.LocalProject{}, err
	}
	if project, exists := data.LocalProjects[projectID]; exists {
		if visibleProject(project, user) && project.ProjectDir != "" {
			return project, nil
		}
	} else if workspaces, err := configuredLocalWorkspaces(); err == nil {
		for _, target := range workspaces {
			if target.ID == projectID && target.ProjectDir != "" && target.accessible(user.Space, user.OrgID) {
				return model.LocalProject{ID: target.ID, Name: target.Name, ProjectDir: target.ProjectDir}, nil
			}
		}
	}
	return model.LocalProject{}, errors.New("当前空间找不到这个研发项目")
}

func visibleProject(project model.LocalProject, user model.User) bool {
	if project.Space != "" && project.Space != user.Space {
		return false
	}
	if project.OrgID != "" && project.OrgID != user.OrgID && !user.IsPlatformAdmin() {
		return false
	}
	return true
}

// probeProject 检查目录是否可用，并标注是否是 Git 项目。
func probeProject(project model.LocalProject) (git, reachable bool, reason string) {
	if !filepath.IsAbs(project.ProjectDir) {
		return false, false, "请填写研发机上的绝对路径"
	}
	info, err := os.Stat(project.ProjectDir)
	if err != nil || !info.IsDir() {
		return false, false, "目录不存在、不可访问或不是文件夹"
	}
	return isGitRoot(project.ProjectDir), true, ""
}

// SaveLocalProject 登记或更新本机项目；测试命令缺省时按项目类型自动探测。
func (a *Service) SaveLocalProject(user model.User, input LocalProjectInput) (model.LocalProject, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.ProjectDir = strings.TrimSpace(input.ProjectDir)
	if input.Name == "" || len([]rune(input.Name)) > 64 {
		return model.LocalProject{}, errors.New("请填写 1 至 64 字的项目名称")
	}
	if !filepath.IsAbs(input.ProjectDir) {
		return model.LocalProject{}, errors.New("请填写研发机上的项目绝对路径")
	}
	projectDir := filepath.Clean(input.ProjectDir)
	if _, reachable, reason := probeProject(model.LocalProject{ProjectDir: projectDir}); !reachable {
		return model.LocalProject{}, errors.New(reason)
	}
	projectID := strings.TrimSpace(input.ID)
	if projectID == "" {
		projectID = "local-" + id()
	}
	if !ValidID.MatchString(projectID) {
		return model.LocalProject{}, errors.New("项目 ID 只能包含字母、数字、下划线和连字符")
	}
	testCommand := normalizeCommand(input.TestCommand)
	if len(testCommand) == 0 {
		testCommand = DetectTestCommand(projectDir)
	}
	if len(testCommand) > 0 {
		if _, err := exec.LookPath(testCommand[0]); err != nil {
			return model.LocalProject{}, fmt.Errorf("找不到测试执行器 %s，请先安装", testCommand[0])
		}
	}
	playwright := strings.TrimSpace(input.PlaywrightConfig)
	if playwright == "" {
		playwright = DetectPlaywrightConfig(projectDir)
	}
	if playwright != "" && !filepath.IsLocal(playwright) {
		return model.LocalProject{}, errors.New("Playwright 配置须为项目内的相对路径")
	}
	now := time.Now().UTC()
	project := model.LocalProject{
		ID: projectID, Name: input.Name, ProjectDir: projectDir, TestCommand: testCommand,
		PlaywrightConfig: playwright, Aliases: normalizeAliases(input.Aliases), DeviceID: strings.TrimSpace(input.DeviceID),
		OrgID: input.OrgID, Space: input.Space, Owner: user.Name, Updated: now,
	}
	if project.Space == "" {
		project.Space = user.Space
	}
	if project.OrgID == "" {
		project.OrgID = user.OrgID
	}
	err := a.Update(func(d *Data) error {
		if existing, exists := d.LocalProjects[projectID]; exists {
			if existing.Space != "" && existing.Space != user.Space {
				return errors.New("该项目属于其它空间，无权修改")
			}
			project.Created = existing.Created
		}
		if project.Created.IsZero() {
			project.Created = now
		}
		d.LocalProjects[projectID] = project
		return nil
	})
	if err != nil {
		return model.LocalProject{}, err
	}
	a.Audit(user.Name, "local_project.save", project.ID, project.ProjectDir, project.Space)
	return project, nil
}

// DeleteLocalProject 移除本机项目登记，不影响研发机上的实际目录。
func (a *Service) DeleteLocalProject(user model.User, projectID string) error {
	err := a.Update(func(d *Data) error {
		project, exists := d.LocalProjects[projectID]
		if !exists {
			return errors.New("项目不存在")
		}
		if project.Space != "" && project.Space != user.Space {
			return errors.New("该项目属于其它空间，无权删除")
		}
		delete(d.LocalProjects, projectID)
		return nil
	})
	if err != nil {
		return err
	}
	a.Audit(user.Name, "local_project.delete", projectID, "", user.Space)
	return nil
}

// SyncLocalProjects 探测研发机上的项目目录并登记，供 host-agent 场景批量导入。
func (a *Service) SyncLocalProjects(ctx context.Context, user model.User, deviceID string, dirs []string) ([]model.LocalProject, error) {
	saved := make([]model.LocalProject, 0, len(dirs))
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			continue
		}
		project, err := a.SaveLocalProject(user, LocalProjectInput{
			Name: filepath.Base(dir), ProjectDir: dir, DeviceID: deviceID,
		})
		if err != nil {
			continue
		}
		saved = append(saved, project)
	}
	if len(saved) == 0 {
		return nil, errors.New("没有发现可登记的 Git 项目")
	}
	return saved, nil
}

func normalizeCommand(command []string) []string {
	result := make([]string, 0, len(command))
	for _, part := range command {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}

func normalizeAliases(aliases []string) []string {
	result := make([]string, 0, len(aliases))
	seen := make(map[string]bool, len(aliases))
	for _, alias := range aliases {
		alias = strings.TrimSpace(alias)
		if alias == "" || seen[alias] || len([]rune(alias)) > 64 {
			continue
		}
		seen[alias] = true
		result = append(result, alias)
	}
	return result
}
