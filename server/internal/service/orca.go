package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"openiter/internal/model"
)

// Orca 能力接入：Automations（定时/事件/webhook/一次性等待）、Artifacts（产物分享）、
// Design Mode（元素抓取）、Split Anything（分屏布局）、diff 行内批注。
// 与 Multica 的团队语义互补：这里只负责「怎么并行试、怎么审、怎么分享」。

var (
	ErrAutomationNotFound = errors.New("自动化不存在")
	ErrArtifactNotFound   = errors.New("产物不存在")
	ErrElementNotFound    = errors.New("页面元素不存在")
	ErrLayoutNotFound     = errors.New("分屏布局不存在")
)

// 自动化触发方式。
const (
	AutomationTriggerSchedule = "schedule"
	AutomationTriggerEvent    = "event"
	AutomationTriggerWebhook  = "webhook"
	AutomationTriggerOnce     = "once"
)

// 自动化运行状态（对齐 Orca AutomationRunStatus）。
const (
	AutomationRunPending        = "pending"
	AutomationRunDispatched     = "dispatched"
	AutomationRunCompleted      = "completed"
	AutomationRunSkippedPre     = "skipped_precheck"
	AutomationRunSkippedMissed  = "skipped_missed"
	AutomationRunDispatchFailed = "dispatch_failed"
	AutomationRunCancelled      = "cancelled"
)

// 产物只允许这两种内容类型，避免上传可执行内容。
var artifactContentTypes = map[string]bool{"text/html": true, "text/markdown": true}

// 计算样式白名单（对齐 Orca BrowserGrabComputedStyles）。
var elementStyleAllowList = []string{
	"display", "position", "width", "height", "margin", "padding", "color",
	"backgroundColor", "border", "borderRadius", "fontFamily", "fontSize",
	"fontWeight", "lineHeight", "textAlign", "zIndex",
}

// 敏感字段名：抓取元素时一律丢弃，避免把 token 带进对话。
var elementSecretKeys = []string{"token", "password", "secret", "authorization", "cookie", "session"}

// ---------- Automations ----------

// automationVisible 判断当前用户是否可见某条自动化。
// Space / OrgID 为空表示全局（内置示例种子按全局注入），否则严格匹配。
// 列表、删除、运行历史、触发四处都用同一口径，避免「看得到却删不掉/跑不了」。
func automationVisible(item model.WorkAutomation, user model.User) bool {
	return (item.Space == "" || item.Space == user.Space) && (item.OrgID == "" || item.OrgID == user.OrgID)
}

// WorkAutomations 返回当前空间的自动化。
func (a *Service) WorkAutomations(user model.User) ([]model.WorkAutomation, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]model.WorkAutomation, 0, len(data.WorkAutomations))
	for _, item := range data.WorkAutomations {
		if automationVisible(item, user) {
			list = append(list, item)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Updated.After(list[j].Updated) })
	return list, nil
}

// SaveWorkAutomation 新建或更新自动化，并算出下次触发时间。
func (a *Service) SaveWorkAutomation(user model.User, key string, in model.WorkAutomation) (model.WorkAutomation, error) {
	in.Name, in.Prompt = strings.TrimSpace(in.Name), strings.TrimSpace(in.Prompt)
	if in.Name == "" || in.Prompt == "" {
		return model.WorkAutomation{}, errors.New("请填写自动化名称与指令")
	}
	switch in.Trigger {
	case AutomationTriggerSchedule:
		if _, err := parseCron(in.RRule); err != nil {
			return model.WorkAutomation{}, err
		}
	case AutomationTriggerEvent:
		if len(in.Events) == 0 {
			return model.WorkAutomation{}, errors.New("事件触发至少需要一个事件，例如 github:pr_opened")
		}
		for _, event := range in.Events {
			if !strings.Contains(event, ":") {
				return model.WorkAutomation{}, errors.New("事件格式应为 source:event")
			}
		}
	case AutomationTriggerWebhook:
		if in.WebhookKey == "" {
			in.WebhookKey = orcaToken(24)
		}
	case AutomationTriggerOnce:
		if in.OnceBy != "" {
			if _, err := time.Parse(time.RFC3339, in.OnceBy); err != nil {
				return model.WorkAutomation{}, errors.New("一次性等待的截止时间格式应为 RFC3339")
			}
		}
	default:
		return model.WorkAutomation{}, errors.New("触发方式无效")
	}
	var result model.WorkAutomation
	err := a.Update(func(data *Data) error {
		now := time.Now().UTC()
		current, exists := data.WorkAutomations[key]
		if key != "" && !exists {
			return ErrAutomationNotFound
		}
		if !exists {
			current = model.WorkAutomation{ID: "auto-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Created: now}
		}
		current.Name, current.Prompt, current.Enabled = in.Name, in.Prompt, in.Enabled
		current.Trigger, current.RRule, current.Events = in.Trigger, in.RRule, in.Events
		current.WebhookKey, current.OnceBy, current.Precheck = in.WebhookKey, in.OnceBy, in.Precheck
		current.Executor, current.WorkspaceID = in.Executor, in.WorkspaceID
		current.ReuseSession, current.SessionID = in.ReuseSession, in.SessionID
		current.NextRunAt = automationNextRun(current, now)
		current.Updated = now
		data.WorkAutomations[current.ID] = current
		result = current
		return nil
	})
	return result, err
}

func (a *Service) DeleteWorkAutomation(user model.User, key string) error {
	return a.Update(func(data *Data) error {
		item, exists := data.WorkAutomations[key]
		if !exists || !automationVisible(item, user) {
			return ErrAutomationNotFound
		}
		delete(data.WorkAutomations, key)
		return nil
	})
}

// automationNextRun 计算下次触发时间：schedule 用 cron，once 用截止时间，事件/webhook 为空。
func automationNextRun(item model.WorkAutomation, now time.Time) string {
	switch item.Trigger {
	case AutomationTriggerSchedule:
		return nextCronTime(item.RRule, now)
	case AutomationTriggerOnce:
		if item.OnceBy != "" {
			return item.OnceBy
		}
		// 未指定截止时间：7 天后过期（对齐 Orca WAIT_EXPIRY_MS）。
		return now.Add(7 * 24 * time.Hour).Format(time.RFC3339)
	}
	return ""
}

// WorkAutomationRuns 返回某个自动化的运行历史。
func (a *Service) WorkAutomationRuns(user model.User, automationID string) ([]model.WorkAutomationRun, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	if automationID != "" {
		item, exists := data.WorkAutomations[automationID]
		if !exists || !automationVisible(item, user) {
			return nil, ErrAutomationNotFound
		}
	}
	list := make([]model.WorkAutomationRun, 0, 16)
	for _, run := range data.WorkAutomationRuns {
		if automationID != "" && run.Automation != automationID {
			continue
		}
		list = append(list, run)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At.After(list[j].At) })
	if len(list) > 100 {
		list = list[:100]
	}
	return list, nil
}

// TriggerWorkAutomation 手动/事件/webhook 触发一次自动化：预检 → 建任务 → 派发。
// automationPrecheck 在自动化配置的工作区（未配置时为当前目录）执行预检。
// 优先判断该目录是否落在某个 Git 仓库内（服务目录可能是仓库的子目录），
// 无法判定时再显式做 rev-parse，避免服务不在仓库根目录时预检恒失败。
func automationPrecheck(item model.WorkAutomation) error {
	dir := strings.TrimSpace(item.WorkspaceID)
	if dir == "" {
		dir = "."
	}
	if withinGitTree(dir) {
		return nil
	}
	if _, err := gitOutput(dir, "rev-parse", "--is-inside-work-tree"); err != nil {
		return err
	}
	return nil
}

// withinGitTree 从 dir 逐级向上查找 .git（目录或文件），找到即认为在仓库内。
func withinGitTree(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	for {
		if _, err := os.Stat(filepath.Join(abs, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return false
		}
		abs = parent
	}
}

func (a *Service) TriggerWorkAutomation(ctx context.Context, user model.User, automationID, trigger, event string) (model.WorkAutomationRun, error) {
	data, err := a.Data()
	if err != nil {
		return model.WorkAutomationRun{}, err
	}
	item, exists := data.WorkAutomations[automationID]
	if !exists || !automationVisible(item, user) {
		return model.WorkAutomationRun{}, ErrAutomationNotFound
	}
	if !item.Enabled && trigger != "manual" {
		return model.WorkAutomationRun{}, errors.New("自动化已停用")
	}
	now := time.Now().UTC()
	run := model.WorkAutomationRun{
		ID: "autorun-" + id(), Automation: automationID, Trigger: trigger,
		Status: AutomationRunPending, Event: event, ScheduledFor: now.Format(time.RFC3339),
		StartedAt: now.Format(time.RFC3339), At: now,
	}
	// 预检失败直接跳过本次运行，不消耗执行器（对齐 Orca precheck）。
	if strings.TrimSpace(item.Precheck) != "" {
		if err := automationPrecheck(item); err != nil {
			run.Status, run.Error, run.FinishedAt = AutomationRunSkippedPre, "预检失败："+err.Error(), time.Now().UTC().Format(time.RFC3339)
			a.saveAutomationRun(run)
			return run, nil
		}
	}
	issue, err := a.SaveWorkIssue(user, "", WorkIssueInput{
		Title: item.Name, Body: item.Prompt, Assignee: item.Executor,
		WorkspaceID: item.WorkspaceID, Labels: []string{"automation", automationID},
	})
	if err != nil {
		run.Status, run.Error, run.FinishedAt = AutomationRunDispatchFailed, err.Error(), time.Now().UTC().Format(time.RFC3339)
		a.saveAutomationRun(run)
		return run, nil
	}
	run.IssueID, run.Status = issue.ID, AutomationRunDispatched
	if item.Executor != "" {
		if _, err := a.DispatchWorkIssue(ctx, user, issue.ID); err != nil {
			run.Status, run.Error = AutomationRunDispatchFailed, err.Error()
		}
	}
	run.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	a.saveAutomationRun(run)
	_ = a.Update(func(data *Data) error {
		current := data.WorkAutomations[automationID]
		current.LastRunAt, current.Runs = now.Format(time.RFC3339), current.Runs+1
		current.NextRunAt = automationNextRun(current, now)
		// 一次性等待触发后即删除，避免重复运行。
		if current.Trigger == AutomationTriggerOnce {
			current.Enabled = false
		}
		data.WorkAutomations[automationID] = current
		return nil
	})
	return run, nil
}

func (a *Service) saveAutomationRun(run model.WorkAutomationRun) {
	_ = a.Update(func(data *Data) error {
		data.WorkAutomationRuns[run.ID] = run
		return nil
	})
}

// TriggerWorkAutomationWebhook 由外部调用触发：密钥必须匹配，避免任意人触发。
func (a *Service) TriggerWorkAutomationWebhook(ctx context.Context, automationID, key, payload string) (model.WorkAutomationRun, error) {
	data, err := a.Data()
	if err != nil {
		return model.WorkAutomationRun{}, err
	}
	item, exists := data.WorkAutomations[automationID]
	if !exists {
		return model.WorkAutomationRun{}, ErrAutomationNotFound
	}
	if item.Trigger != AutomationTriggerWebhook || item.WebhookKey == "" || item.WebhookKey != key {
		return model.WorkAutomationRun{}, errors.New("webhook 密钥不正确")
	}
	owner := model.User{Name: item.Owner, Space: item.Space, OrgID: item.OrgID, Role: "member"}
	event := "webhook:" + truncate(payload, 200)
	return a.TriggerWorkAutomation(ctx, owner, automationID, "webhook", event)
}

// RunDueAutomations 由后台 ticker 调用：到点的 schedule / once 自动化各触发一次。
func (a *Service) RunDueAutomations(ctx context.Context) {
	data, err := a.Data()
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, item := range data.WorkAutomations {
		if !item.Enabled || item.NextRunAt == "" {
			continue
		}
		due, err := time.Parse(time.RFC3339, item.NextRunAt)
		if err != nil || due.After(now) {
			continue
		}
		owner := model.User{Name: item.Owner, Space: item.Space, OrgID: item.OrgID, Role: "member"}
		trigger := "scheduled"
		if item.Trigger == AutomationTriggerOnce {
			trigger = "once"
		}
		_, _ = a.TriggerWorkAutomation(ctx, owner, item.ID, trigger, "")
	}
}

// ---------- Artifacts ----------

// WorkArtifacts 返回产物列表；issueID 非空时只返回该任务的。
func (a *Service) WorkArtifacts(user model.User, issueID string) ([]model.WorkArtifact, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]model.WorkArtifact, 0, 8)
	for _, item := range data.WorkArtifacts {
		if item.Space != user.Space || (item.OrgID != "" && item.OrgID != user.OrgID) {
			continue
		}
		if issueID != "" && item.IssueID != issueID {
			continue
		}
		// 列表不带正文，避免一次拉太多内容。
		item.Content = ""
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Updated.After(list[j].Updated) })
	return list, nil
}

// SaveWorkArtifact 保存产物：只允许 HTML / Markdown，并限制大小。
func (a *Service) SaveWorkArtifact(user model.User, key string, in model.WorkArtifact) (model.WorkArtifact, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return model.WorkArtifact{}, errors.New("请填写产物名称")
	}
	if !artifactContentTypes[in.ContentType] {
		return model.WorkArtifact{}, errors.New("产物只支持 text/html 与 text/markdown")
	}
	if len(in.Content) > 512<<10 {
		return model.WorkArtifact{}, errors.New("产物内容不能超过 512KB")
	}
	var result model.WorkArtifact
	err := a.Update(func(data *Data) error {
		if in.IssueID != "" {
			issue, exists := data.WorkIssues[in.IssueID]
			if !exists || !workIssueVisible(issue, user) {
				return ErrWorkIssueNotFound
			}
		}
		now := time.Now().UTC()
		current, exists := data.WorkArtifacts[key]
		if key != "" && !exists {
			return ErrArtifactNotFound
		}
		if !exists {
			current = model.WorkArtifact{ID: "artifact-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Created: now}
		}
		current.Name, current.ContentType, current.Content = in.Name, in.ContentType, in.Content
		current.IssueID, current.ExecutionID, current.WorkflowRunID, current.Size = in.IssueID, in.ExecutionID, in.WorkflowRunID, len(in.Content)
		current.Updated = now
		data.WorkArtifacts[current.ID] = current
		result = current
		return nil
	})
	return result, err
}

// ShareWorkArtifact 生成分享链接：返回带 token 的路径，可匿名访问。
func (a *Service) ShareWorkArtifact(user model.User, key string, ttl time.Duration) (model.WorkArtifact, error) {
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	var result model.WorkArtifact
	err := a.Update(func(data *Data) error {
		current, exists := data.WorkArtifacts[key]
		if !exists || current.Space != user.Space {
			return ErrArtifactNotFound
		}
		if current.ShareToken == "" {
			current.ShareToken = orcaToken(20)
		}
		current.ShareExpires = time.Now().UTC().Add(ttl).Format(time.RFC3339)
		current.Updated = time.Now().UTC()
		data.WorkArtifacts[key] = current
		result = current
		return nil
	})
	return result, err
}

// PublicWorkArtifact 按分享 token 取产物，供匿名访问；过期即失效。
func (a *Service) PublicWorkArtifact(token string) (model.WorkArtifact, error) {
	data, err := a.Data()
	if err != nil {
		return model.WorkArtifact{}, err
	}
	for _, item := range data.WorkArtifacts {
		if item.ShareToken == "" || item.ShareToken != token {
			continue
		}
		if item.ShareExpires != "" {
			if expires, err := time.Parse(time.RFC3339, item.ShareExpires); err == nil && expires.Before(time.Now().UTC()) {
				return model.WorkArtifact{}, errors.New("分享链接已过期")
			}
		}
		return item, nil
	}
	return model.WorkArtifact{}, ErrArtifactNotFound
}

// ---------- Design Mode ----------

// SaveWorkElement 保存 Design Mode 抓取的元素：URL 去参数、样式白名单、文本截断。
func (a *Service) SaveWorkElement(user model.User, key string, in model.WorkElement) (model.WorkElement, error) {
	in.TagName = strings.TrimSpace(in.TagName)
	in.Selector = strings.TrimSpace(in.Selector)
	if in.TagName == "" || in.Selector == "" {
		return model.WorkElement{}, errors.New("请提供元素标签与选择器")
	}
	in.PageURL = sanitizePageURL(in.PageURL)
	in.PageTitle = truncate(in.PageTitle, 200)
	in.TextSnippet = truncate(in.TextSnippet, 2000)
	in.HTMLSnippet = truncate(in.HTMLSnippet, 4000)
	in.ElementPath = truncate(in.ElementPath, 500)
	in.FullPath = truncate(in.FullPath, 1000)
	in.CSSClasses = truncate(in.CSSClasses, 300)
	in.Styles = filterStyles(in.Styles)
	var result model.WorkElement
	err := a.Update(func(data *Data) error {
		now := time.Now().UTC()
		current, exists := data.WorkElements[key]
		if key != "" && !exists {
			return ErrElementNotFound
		}
		if !exists {
			current = model.WorkElement{ID: "element-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, At: now}
		}
		in.ID, in.Owner, in.Space, in.OrgID, in.At = current.ID, current.Owner, current.Space, current.OrgID, current.At
		data.WorkElements[current.ID] = in
		result = in
		return nil
	})
	return result, err
}

// WorkElements 返回某个任务下抓取的元素。
func (a *Service) WorkElements(user model.User, issueID string) ([]model.WorkElement, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]model.WorkElement, 0, 8)
	for _, item := range data.WorkElements {
		if item.Space != user.Space {
			continue
		}
		if issueID != "" && item.IssueID != issueID {
			continue
		}
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At.After(list[j].At) })
	return list, nil
}

// ElementPrompt 把抓取的元素渲染成给执行器的提示词片段（Design Mode 的核心价值）。
func ElementPrompt(elements []model.WorkElement) string {
	if len(elements) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("【页面元素上下文】以下是用户在页面上点选的元素，改动时请保持选择器与样式一致：\n")
	for index, element := range elements {
		b.WriteString("\n")
		b.WriteString(strings.Repeat("", 0))
		b.WriteString(itoa(index + 1))
		b.WriteString(". <" + element.TagName + "> " + element.Selector)
		if element.PageURL != "" {
			b.WriteString("  （页面 " + element.PageURL + "）")
		}
		b.WriteString("\n")
		if element.TextSnippet != "" {
			b.WriteString("   文本：" + element.TextSnippet + "\n")
		}
		if len(element.Styles) != 0 {
			keys := make([]string, 0, len(element.Styles))
			for key := range element.Styles {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, key := range keys {
				parts = append(parts, key+": "+element.Styles[key])
			}
			b.WriteString("   样式：" + strings.Join(parts, "; ") + "\n")
		}
		if element.Note != "" {
			b.WriteString("   批注：" + element.Note + "\n")
		}
	}
	return b.String()
}

// ---------- Split Anything ----------

// WorkLayouts 返回当前空间的分屏布局。
func (a *Service) WorkLayouts(user model.User, issueID string) ([]model.WorkLayout, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]model.WorkLayout, 0, 4)
	for _, item := range data.WorkLayouts {
		if item.Space != user.Space {
			continue
		}
		if issueID != "" && item.IssueID != issueID {
			continue
		}
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Updated.After(list[j].Updated) })
	return list, nil
}

// SaveWorkLayout 保存分屏布局：面板类型白名单，最多 6 个。
func (a *Service) SaveWorkLayout(user model.User, key string, in model.WorkLayout) (model.WorkLayout, error) {
	allowed := map[string]bool{"agent": true, "terminal": true, "diff": true, "browser": true, "artifact": true}
	if len(in.Panels) == 0 {
		return model.WorkLayout{}, errors.New("请至少添加一个面板")
	}
	if len(in.Panels) > 6 {
		return model.WorkLayout{}, errors.New("最多支持 6 个面板")
	}
	for _, panel := range in.Panels {
		if !allowed[panel.Kind] {
			return model.WorkLayout{}, errors.New("面板类型无效：" + panel.Kind)
		}
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = "默认布局"
	}
	var result model.WorkLayout
	err := a.Update(func(data *Data) error {
		current, exists := data.WorkLayouts[key]
		if key != "" && !exists {
			return ErrLayoutNotFound
		}
		if !exists {
			current = model.WorkLayout{ID: "layout-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID}
		}
		current.Name, current.Panels, current.IssueID = in.Name, in.Panels, in.IssueID
		current.Updated = time.Now().UTC()
		data.WorkLayouts[current.ID] = current
		result = current
		return nil
	})
	return result, err
}

func (a *Service) DeleteWorkLayout(user model.User, key string) error {
	return a.Update(func(data *Data) error {
		item, exists := data.WorkLayouts[key]
		if !exists || item.Space != user.Space {
			return ErrLayoutNotFound
		}
		delete(data.WorkLayouts, key)
		return nil
	})
}

// ---------- diff 行内批注 ----------

// WorkReviewComments 返回某个任务/工作树的行内批注。
func (a *Service) WorkReviewComments(user model.User, issueID, worktreeID string) ([]model.WorkReviewComment, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]model.WorkReviewComment, 0, 16)
	for _, item := range data.WorkReviewComments {
		if item.Space != user.Space {
			continue
		}
		if issueID != "" && item.IssueID != issueID {
			continue
		}
		if worktreeID != "" && item.WorktreeID != worktreeID {
			continue
		}
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].File != list[j].File {
			return list[i].File < list[j].File
		}
		return list[i].Line < list[j].Line
	})
	return list, nil
}

// AddWorkReviewComment 在 diff 的某一行留批注。
func (a *Service) AddWorkReviewComment(user model.User, issueID string, in model.WorkReviewComment) (model.WorkReviewComment, error) {
	in.File, in.Content = strings.TrimSpace(in.File), strings.TrimSpace(in.Content)
	if in.File == "" || in.Content == "" {
		return model.WorkReviewComment{}, errors.New("请填写文件与批注内容")
	}
	if in.Side != "old" {
		in.Side = "new"
	}
	if _, _, err := a.WorkIssue(user, issueID); err != nil {
		return model.WorkReviewComment{}, err
	}
	in.ID, in.IssueID, in.Author, in.Space, in.OrgID, in.At = "rc-"+id(), issueID, user.Name, user.Space, user.OrgID, time.Now().UTC()
	err := a.Update(func(data *Data) error {
		data.WorkReviewComments[in.ID] = in
		return nil
	})
	return in, err
}

// ResolveWorkReviewComment 标记批注已处理。
func (a *Service) ResolveWorkReviewComment(user model.User, key string) error {
	return a.Update(func(data *Data) error {
		item, exists := data.WorkReviewComments[key]
		if !exists || item.Space != user.Space {
			return errors.New("批注不存在")
		}
		item.Resolved = true
		data.WorkReviewComments[key] = item
		return nil
	})
}

// SendReviewCommentsToAgent 把未处理的批注回传给执行器：形成「审阅 → 修复」闭环。
func (a *Service) SendReviewCommentsToAgent(ctx context.Context, user model.User, issueID string) (model.WorkComment, error) {
	comments, err := a.WorkReviewComments(user, issueID, "")
	if err != nil {
		return model.WorkComment{}, err
	}
	pending := make([]model.WorkReviewComment, 0, len(comments))
	for _, item := range comments {
		if !item.Resolved && !item.SentToAgent {
			pending = append(pending, item)
		}
	}
	if len(pending) == 0 {
		return model.WorkComment{}, errors.New("没有待回传的批注")
	}
	var b strings.Builder
	b.WriteString("【评审批注】请按以下意见修改：\n")
	for _, item := range pending {
		b.WriteString("- " + item.File)
		if item.Line > 0 {
			b.WriteString(":" + itoa(item.Line))
		}
		b.WriteString(" — " + item.Content + "\n")
	}
	comment, err := a.AddWorkComment(user, issueID, user.Name, "human", b.String())
	if err != nil {
		return model.WorkComment{}, err
	}
	_ = a.Update(func(data *Data) error {
		for _, item := range pending {
			current := data.WorkReviewComments[item.ID]
			current.SentToAgent = true
			data.WorkReviewComments[item.ID] = current
		}
		return nil
	})
	// 闭环：任务不在运行中时，回传批注后自动派一轮修复执行；
	// 失败不阻塞批注本身，用户仍可手动重试。
	if issue, _, issueErr := a.WorkIssue(user, issueID); issueErr == nil &&
		issue.Assignee != "" && issue.State != model.IssueRunning {
		if _, dispatchErr := a.DispatchWorkIssue(ctx, user, issueID); dispatchErr == nil {
			comment.Content += "\n\n（批注已回传，已自动派发一轮修复执行）"
		}
	}
	return comment, nil
}

// ---------- 工具函数 ----------

// sanitizePageURL 去掉 query 与 fragment，只保留协议、主机与路径。
func sanitizePageURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	parsed.RawQuery, parsed.Fragment, parsed.User = "", "", nil
	return parsed.String()
}

// filterStyles 只保留白名单内的计算样式，并丢弃疑似密钥的值。
func filterStyles(styles map[string]string) map[string]string {
	if len(styles) == 0 {
		return nil
	}
	allowed := make(map[string]bool, len(elementStyleAllowList))
	for _, key := range elementStyleAllowList {
		allowed[key] = true
	}
	result := map[string]string{}
	for key, value := range styles {
		if !allowed[key] {
			continue
		}
		lower := strings.ToLower(value)
		secret := false
		for _, pattern := range elementSecretKeys {
			if strings.Contains(lower, pattern) {
				secret = true
				break
			}
		}
		if secret {
			continue
		}
		result[key] = truncate(value, 200)
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func truncate(text string, limit int) string {
	text = strings.TrimSpace(text)
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit]) + "…"
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 6)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

// orcaToken 生成指定字节长度的随机十六进制串（会话 token 用的是固定 32 字节版本）。
func orcaToken(size int) string {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		return id()
	}
	return hex.EncodeToString(buffer)
}
