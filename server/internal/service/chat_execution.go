package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"openiter/internal/model"
)

type ChatExecutionRequest struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionId"`
	Executor  string `json:"executor"`
	// Model 非空时透传给本机执行器的 --model；留空用执行器默认模型。
	Model       string `json:"model,omitempty"`
	WorkspaceID string `json:"workspaceId"`
	Question    string `json:"question"`
	Permission  string `json:"permission"`
	// Images 是用户随需求发送的图片附件（dataURL），执行时落盘为临时文件并把路径交给 CLI。
	Images []string `json:"images"`
	// WorktreeID 非空时，本次执行跑在该 Issue 的独立工作树里（并行 worker 隔离）。
	WorktreeID string `json:"worktreeId"`
	// WorkIssueID 非空表示对话式执行关联了看板任务（如「让助手接手」进来）：
	// 仅用于把任务上下文（验收标准、评论）注入 prompt 并触发自动化测试闭环，
	// 不走正式派发的状态流转——那由 startChatExecution 的 issueID 参数负责。
	WorkIssueID          string   `json:"workIssueId,omitempty"`
	ApproveTests         bool     `json:"approveTests,omitempty"`
	TestCommand          []string `json:"testCommand,omitempty"`
	visualToolDisabled   bool
	requiresProjectTests bool
	approvalUser         User
	profileID            string
	profileUser          model.User
	profileSetupErr      error
}

var ErrChatExecutionNotFound = errors.New("执行任务不存在")

func ChatExecutionVisible(data model.Data, execution model.ChatExecution, user User) bool {
	session, exists := data.Sessions[execution.SessionID]
	return exists && execution.Owner == user.Name && session.Space == user.Space && session.OrgID == user.OrgID
}

func (a *Service) ChatExecution(user User, key string) (model.ChatExecution, error) {
	data, err := a.Data()
	if err != nil {
		return model.ChatExecution{}, err
	}
	execution, exists := data.ChatExecutions[key]
	if !exists || !ChatExecutionVisible(data, execution, user) {
		return model.ChatExecution{}, ErrChatExecutionNotFound
	}
	return execution, nil
}

func (a *Service) StartChatExecution(ctx context.Context, user User, req ChatExecutionRequest) (model.ChatExecution, error) {
	return a.startChatExecution(ctx, user, req, "")
}

// resolveExecutionContextIssue 决定执行器 prompt/测试闭环使用哪个任务作上下文。
// 派发的 issueID 优先；只有它为空（对话式执行）时才用请求里携带的 WorkIssueID。
func resolveExecutionContextIssue(dispatchIssueID, requestIssueID string) string {
	if id := strings.TrimSpace(dispatchIssueID); id != "" {
		return id
	}
	return strings.TrimSpace(requestIssueID)
}

// chatSessionTitle 决定新会话显示名：看板任务派发的问题正文是一整段验收要求，
// 截前 24 字只剩「请按任务描述和验收…」，用户认不出是哪件事；有可见关联任务时用任务名。
func chatSessionTitle(data *Data, contextIssueID string, user User, question string) string {
	title := []rune(question)
	if contextIssueID != "" {
		if issue, exists := data.WorkIssues[contextIssueID]; exists && workIssueVisible(issue, user) && strings.TrimSpace(issue.Title) != "" {
			title = []rune(issue.Title)
		}
	}
	return string(title[:min(len(title), 24)])
}

func (a *Service) startChatExecution(ctx context.Context, user User, req ChatExecutionRequest, issueID string) (model.ChatExecution, error) {
	// 上下文任务 ID：正式派发走 issueID 参数（含状态流转与前置校验）；
	// 对话式执行（如「让助手接手」）走 req.WorkIssueID，只注入任务上下文与触发测试，不改派发状态。
	contextIssueID := resolveExecutionContextIssue(issueID, req.WorkIssueID)
	if req.ID == "" {
		req.ID = "exec-" + id()
	}
	if !model.ValidID.MatchString(req.ID) {
		return model.ChatExecution{}, errors.New("执行任务 ID 无效")
	}
	if existing, err := a.ChatExecution(user, req.ID); err == nil {
		return existing, nil
	} else if !errors.Is(err, ErrChatExecutionNotFound) {
		return model.ChatExecution{}, err
	}
	images := SanitizeImages(req.Images)
	req.Question = strings.TrimSpace(req.Question)
	if req.Question == "" && len(images) > 0 {
		req.Question = "请参考我发送的图片附件完成任务"
	}
	if req.Question == "" || len(req.Question) > 16000 {
		return model.ChatExecution{}, errors.New("请输入有效的任务描述")
	}
	if !ChatExecutorNeedsProject(req.Executor) || strings.TrimSpace(req.WorkspaceID) == "" {
		return model.ChatExecution{}, errors.New("请先选择 CLI 执行器和项目")
	}
	project, err := a.SelectedChatProject(user, req.WorkspaceID)
	if err != nil {
		return model.ChatExecution{}, err
	}
	if project.DeviceID != "" {
		return model.ChatExecution{}, errors.New("请选择登记在平台主机上的项目")
	}
	if err := ctx.Err(); err != nil {
		return model.ChatExecution{}, err
	}
	info, ok := resolveChatExecutor(req.Executor)
	if !ok || !info.Available {
		return model.ChatExecution{}, errors.New("执行器不可用，请检查安装状态")
	}
	if req.Permission != "full" || !user.IsPlatformAdmin() {
		req.Permission = "sandbox"
	}
	// 项目配置的测试命令随执行请求携带；看板缺陷在代码修改后由平台实际运行并校验。
	req.TestCommand = append([]string(nil), project.TestCommand...)
	if contextIssueID != "" {
		if issue, _, issueErr := a.WorkIssue(user, contextIssueID); issueErr == nil {
			req.requiresProjectTests = strings.Contains(strings.Join(issue.Labels, ","), "TB")
		}
		if req.requiresProjectTests && len(req.TestCommand) == 0 {
			return model.ChatExecution{}, errors.New("TB 缺陷项目未配置自动化测试命令，不能启动自动修复")
		}
	}
	// 并行工作树：派生 worker 时把执行目录切到该工作树的独立副本，
	// 否则多个 worker 会在同一主目录里互相覆盖，隔离形同虚设。
	directory := project.ProjectDir
	if req.WorktreeID != "" {
		data, err := a.Data()
		if err != nil {
			return model.ChatExecution{}, err
		}
		tree, err := pendingWorktree(&data, user, req.WorktreeID, req.Executor)
		if err != nil {
			return model.ChatExecution{}, err
		}
		if stat, err := os.Stat(tree.Path); err != nil || !stat.IsDir() {
			return model.ChatExecution{}, errors.New("并行工作树目录不可用，请重新派生")
		}
		directory = tree.Path
	}

	a.chatExecutionMu.Lock()
	defer a.chatExecutionMu.Unlock()
	var result model.ChatExecution
	var started bool
	var history []ChatMessage
	var execSession model.ChatSession
	err = a.Update(func(data *Data) error {
		if existing, exists := data.ChatExecutions[req.ID]; exists {
			if !ChatExecutionVisible(*data, existing, user) {
				return ErrChatExecutionNotFound
			}
			result = existing
			return nil
		}
		now := time.Now().UTC()
		session := data.Sessions[req.SessionID]
		if req.SessionID == "" {
			session = ChatSession{ID: "chat-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Title: chatSessionTitle(data, contextIssueID, user, req.Question), Created: now, WorkIssueID: contextIssueID}
		} else if session.ID == "" || session.Space != user.Space || session.OrgID != user.OrgID || session.Owner != user.Name || session.ConversationID != "" {
			return errors.New("请选择自己拥有的对话会话，或新建会话")
		}
		// 普通会话同一时刻只允许一个执行；并行工作树 worker 各自独立分支，
		// 允许同一 Issue 会话下多个 worker 同时跑，否则第二个派生会被挡下。
		if req.WorktreeID == "" {
			for _, execution := range data.ChatExecutions {
				if execution.SessionID == session.ID && execution.Status == "running" {
					return errors.New("当前会话已有执行中的任务")
				}
			}
		}
		// 对话式执行（如「让助手接手」）：把会话绑定到看板任务，让后续对话持续带上任务上下文。
		// 只设 WorkIssueID、不设 ExecutionID——后者是对照派发状态机的锚点，
		// 对话式执行不该触发执行结束后的状态回写（等待评审）。
		if issueID == "" && contextIssueID != "" && session.WorkIssueID == "" {
			if issue, exists := data.WorkIssues[contextIssueID]; exists && workIssueVisible(issue, user) {
				session.WorkIssueID = contextIssueID
			}
		}
		session.Updated = now
		data.Sessions[session.ID] = session
		execSession = session
		// 当前这条用户消息下面才落库，先把历史复制出来供 prompt 携带。
		// 本机 CLI 是无状态单次调用，"继续/同上" 全靠这里带上文。
		history = append([]ChatMessage(nil), data.Messages[session.ID]...)
		result = model.ChatExecution{ID: req.ID, SessionID: session.ID, Owner: user.Name, Executor: info.Name, Status: "running", Started: now}
		if issueID != "" {
			issue, exists := data.WorkIssues[issueID]
			if !exists || !workIssueVisible(issue, user) {
				return ErrWorkIssueNotFound
			}
			if issue.State == model.IssueReview || issue.State == model.IssueCancelled {
				return errors.New("任务当前不可派发，请先处理评审或重新打开任务")
			}
			assigneeMatches := issue.Assignee == req.Executor
			if agentIDs := issueAgentIDs(issue, data); len(agentIDs) > 0 {
				expectedExecutor, _, _ := resolveIssueAssignment(data, issue.Assignee, agentIDs)
				assigneeMatches = expectedExecutor == req.Executor
			}
			if issue.Triage || issue.State == model.IssueRunning || issue.State == model.IssueDone || issue.SessionID != req.SessionID || !assigneeMatches || issue.WorkspaceID != req.WorkspaceID {
				return errors.New("任务当前不可派发，请刷新任务后重试")
			}
			for _, blockerID := range issue.BlockedBy {
				if data.WorkIssues[blockerID].State != model.IssueDone {
					return errors.New("任务仍有未完成的前置任务")
				}
			}
			issue.SessionID, issue.ExecutionID = session.ID, result.ID
			issue.State, issue.Updated = model.IssueRunning, now
			issue.Attempts++
			issue.Error = ""
			data.WorkIssues[issueID] = issue
			commentID := "comment-" + id()
			data.WorkComments[commentID] = model.WorkComment{ID: commentID, IssueID: issueID, Author: result.Executor, Role: "agent", Content: "已领取任务，开始执行。", At: now}
		}
		if req.WorktreeID != "" {
			tree, err := pendingWorktree(data, user, req.WorktreeID, req.Executor)
			if err != nil {
				return err
			}
			tree.Status, tree.ExecutionID, tree.Updated = "running", req.ID, now
			data.WorkWorktrees[tree.ID] = tree
		}
		data.ChatExecutions[req.ID] = result
		data.Messages[session.ID] = append(data.Messages[session.ID], ChatMessage{ID: id(), SessionID: session.ID, Role: "user", Content: req.Question, Images: MarshalImages(images), At: now})
		started = true
		return nil
	})
	if err == nil && started {
		runCtx, cancel := context.WithCancel(a.Shutdown)
		if a.chatExecutionCancels == nil {
			a.chatExecutionCancels = make(map[string]context.CancelFunc)
		}
		a.chatExecutionCancels[result.ID] = cancel
		progress := &chatProgressBuffer{}
		progress.appendText("正在准备项目上下文…\n")
		a.chatExecutionProgress.Store(result.ID, progress)
		go func() {
			// 探测当前模型的上下文窗口，让前端执行中就能显示「已用 / 窗口」百分比；
			// 放在 goroutine 内避免阻塞受理响应；失败不阻断（窗口为 0 时只显示已用 token）。
			if window := probeExecutorModelWindow(runCtx, info.ID, info.Path, req.Model); window > 0 {
				progress.setContext(0, window)
			}
			playbook, used := a.WorkSkillPrompt(user, req.Executor)
			if playbook != "" {
				a.bumpWorkSkillUses(used)
			}
			contextData, dataErr := a.Data()
			if dataErr != nil {
				contextData = Data{}
			}
			prompt := a.executorContextPrompt(contextData, user, execSession, project, req.Question, contextIssueID, playbook, history)
			req.profileUser = user
			if issue, ok := contextData.WorkIssues[contextIssueID]; ok {
				req.profileID = issue.ProfileID
				if profile, exists := contextData.Configs[issue.ProfileID]; exists && profile.CLIProfile {
					prompt += fmt.Sprintf("\n\n## CLI 能力模板：%s\n平台会按当前 CLI 格式把模板绑定的 Skills 与 MCP 配置安装到项目目录。\n", profile.Name)
					if strings.TrimSpace(profile.Instruction) != "" {
						prompt += "\n## 模板执行规则\n" + strings.TrimSpace(profile.Instruction) + "\n"
					}
					req.profileSetupErr = a.InstallCLIProfileCapabilities(user, issue.ProfileID, info.ID, directory)
				}
				if agentIDs := issueAgentIDs(issue, &contextData); len(agentIDs) > 0 {
					names := make([]string, 0, len(agentIDs))
					for _, agentID := range agentIDs {
						if agent, exists := contextData.Configs[agentID]; exists {
							names = append(names, agent.Name)
						}
					}
					prompt += fmt.Sprintf("\n\n## Agent 能力：%s\n平台仅合并这些 Agent 绑定且已启用的 MCP 与 Skills，不使用 Agent Prompt 或 Model。\n", strings.Join(names, "、"))
					req.profileSetupErr = a.InstallAgentCapabilitiesForIssue(user, agentIDs, info.ID, directory)
					seenSkills := map[string]bool{}
					for _, agentID := range agentIDs {
						if agent, exists := contextData.Configs[agentID]; exists {
							for _, skill := range agent.Skills {
								content := strings.TrimSpace(skill.Content)
								key := skill.Name + "\x00" + content
								if skill.Enabled && content != "" && !seenSkills[key] {
									prompt += "\n\n## Agent Skill：" + skill.Name + "\n" + content
									seenSkills[key] = true
								}
							}
						}
					}
				}
			}
			if req.ApproveTests {
				req.approvalUser = user
				prompt += "\n本轮项目测试由平台在执行器结束后向用户申请审批。请将该测试交给平台，提交改动总结时说明测试待审批。\n"
			}
			req.visualToolDisabled = contextData.Assistant.ToolDisabled(ProjectToolPlaywright)
			req.Images = images
			if len(req.Images) == 0 {
				req.Images = referencedChatImages(req.Question, history)
				if len(req.Images) > 0 {
					prompt += "\n本轮引用的是当前会话上一组用户参考图。按原始顺序读取图片。\n"
				}
			}
			baseline := executionWorkspaceBaseline(directory)
			a.executionDiffs.Store(result.ID, executionDiffState{directory: directory, baseline: baseline})
			defer a.executionDiffs.Delete(result.ID)
			a.finishChatExecution(runCtx, cancel, result, info.ID, directory, prompt, req, progress, contextIssueID, baseline)
		}()
	}
	return result, err
}

func (a *Service) finishChatExecution(ctx context.Context, cancel context.CancelFunc, execution model.ChatExecution, executorID, directory, prompt string, req ChatExecutionRequest, progress *chatProgressBuffer, issueID string, baseline executionWorkspaceSnapshot) {
	defer cancel()
	defer a.chatExecutionProgress.Delete(execution.ID)
	defer progress.finish()
	// 图片附件：视觉模型直接用 Read 工具看落盘原图；纯文本模型才先转成文字。
	// 执行结束即清理临时附件，不污染用户项目；任一步失败都不阻断执行。
	if len(SanitizeImages(req.Images)) > 0 {
		if ModelSupportsVision(req.Model) {
			progress.appendText("已附带图片原图，执行器将直接看图…\n")
		} else {
			progress.appendText("正在识别用户发送的图片…\n")
		}
	}
	briefCtx, stopBrief := context.WithTimeout(ctx, 20*time.Second)
	brief := a.PrepareExecutorImageBrief(briefCtx, req.Images, req.Model)
	stopBrief()
	if brief != "" {
		prompt += "\n\n" + brief
	}
	prompt, cleanupImages, imageErr := PrepareExecutorImages(directory, prompt, req.Images, req.Model)
	if imageErr != nil {
		prompt += "\n\n（注意：图片附件保存失败：" + imageErr.Error() + "，请提示用户改用文字描述。）"
	}
	visualCheck := chatVisualRequested(req.Question, len(req.Images) > 0)
	if visualCheck && !req.visualToolDisabled {
		prompt += "\n\n## 界面验收\n" + chatVisualInstructions
	}
	output := ""
	runErr := req.profileSetupErr
	if runErr != nil {
		output = "CLI 能力下发失败，执行器未启动：" + runErr.Error()
	} else {
		// 所选 CLI 卡死（例如连不上模型）时自动切换到下一个可用 CLI，并记录实际使用的执行器。
		var usedExecutor string
		output, usedExecutor, runErr = runChatExecutorAuto(ctx, executorID, directory, prompt, req.Permission, progress, req.Model)
		if usedExecutor != "" && usedExecutor != normalizeChatExecutorID(executorID) {
			if name := executorDisplayName(usedExecutor); name != "" {
				execution.Executor = name
			}
		}
	}
	var previewURL string
	if visualCheck {
		output, previewURL = chatPreviewFromOutput(output)
	}
	if runErr == nil && req.ApproveTests {
		execution.TestStatus, execution.TestOutput, runErr = a.runApprovedProjectTests(ctx, execution, req, directory, progress)
	} else if runErr == nil && issueID != "" {
		if !req.requiresProjectTests && baseline != nil && documentationOnlyDiff(collectExecutionWorkspaceDiff(directory, baseline)) {
			execution.TestStatus = "skipped"
			execution.TestOutput = "本次仅修改文档，已跳过项目自动化测试。"
		} else if len(req.TestCommand) == 0 {
			execution.TestStatus = "not_configured"
		} else {
			for attempt := 0; attempt < 3; attempt++ {
				testOutput, testErr := runProjectTests(ctx, directory, req.TestCommand)
				execution.TestOutput = testOutput
				if testErr == nil {
					execution.TestStatus = "passed"
					output += "\n\n自动化测试通过：\n" + testOutput
					break
				}
				execution.TestStatus = "failed"
				if attempt == 2 {
					runErr = fmt.Errorf("自动化测试失败：%w", testErr)
					output += "\n\n自动化测试失败：\n" + testOutput
					break
				}
				fixPrompt := "刚才的代码修改未通过项目自动化测试。请根据以下真实测试输出修复代码，并不要修改测试来规避缺陷：\n\n" + testOutput + "\n\n修复完成后说明改动。平台会再次运行同一测试命令。"
				if visualCheck && !req.visualToolDisabled {
					fixPrompt += "\n平台将在测试通过后截图。沿用原预览地址；仅在地址变动或首次就绪时，在最后一行返回 OPENITER_PREVIEW_URL=实际地址。"
				}
				fixOutput, fixErr := runChatExecutor(ctx, executorID, directory, fixPrompt, req.Permission, progress, req.Model)
				if visualCheck {
					var nextPreview string
					fixOutput, nextPreview = chatPreviewFromOutput(fixOutput)
					if validChatPreviewURL(nextPreview) {
						previewURL = nextPreview
					}
				}
				output += "\n\n测试失败后的修复尝试：\n" + fixOutput
				if fixErr != nil {
					runErr = fixErr
					break
				}
			}
		}
	}
	var visualStatus, visualDetail, visualImage string
	if visualCheck {
		visualStatus, visualDetail = "not_run", "执行器未返回可用的本机项目预览地址。"
		if req.visualToolDisabled {
			visualDetail = "平台已停用 Playwright 页面检查。"
		} else if runErr == nil && previewURL != "" {
			progress.tool("platform-playwright", "Playwright 页面检查", "running", "正在打开项目预览并截图")
			var visualErr error
			visualImage, visualErr = captureChatPreview(ctx, previewURL)
			if visualErr != nil {
				visualStatus, visualDetail = "failed", visualErr.Error()
				progress.tool("platform-playwright", "", "failed", visualDetail)
			} else {
				visualStatus, visualDetail = "captured", "已在 Chromium 打开项目页面并截取 1440 × 900 的实际预览。"
				progress.tool("platform-playwright", "", "completed", visualDetail)
			}
		} else if runErr != nil {
			visualDetail = "执行未完成，未运行浏览器检查。"
		}
	}
	if imageErr == nil {
		cleanupImages()
	}
	diff := collectExecutionWorkspaceDiff(directory, baseline)
	a.chatExecutionMu.Lock()
	defer a.chatExecutionMu.Unlock()
	defer delete(a.chatExecutionCancels, execution.ID)
	if runErr == nil && ctx.Err() != nil {
		runErr = ctx.Err()
	}
	execution.Status, execution.Finished = "completed", time.Now().UTC()
	if runErr != nil {
		execution.Status = "failed"
		switch {
		case errors.Is(runErr, context.Canceled):
			execution.Status, execution.Error = "cancelled", "执行已停止"
		case errors.Is(runErr, context.DeadlineExceeded):
			execution.Error = "执行超时"
		default:
			execution.Error = runErr.Error()
		}
		output = strings.TrimSpace(execution.Error + "\n\n" + output)
	}
	steps, _ := a.ChatExecutionProgress(execution.ID)
	for i := range steps.Tools {
		if steps.Tools[i].Status == "running" {
			steps.Tools[i].Status = "interrupted"
		}
	}
	// 工具调用落成可回放日志：谁、在哪个任务、调了什么、结果如何。
	if issueID := a.workIssueByExecution(execution.ID); issueID != "" {
		for _, tool := range steps.Tools {
			a.AppendWorkRunLog(model.WorkRunLog{IssueID: issueID, ExecutionID: execution.ID, Executor: execution.Executor, Kind: "tool", Name: tool.Name, Detail: tool.Detail, Status: tool.Status, At: execution.Finished})
		}
	}
	if err := a.Update(func(data *Data) error {
		session, exists := data.Sessions[execution.SessionID]
		if !exists {
			delete(data.ChatExecutions, execution.ID)
			return nil
		}
		now := time.Now().UTC()
		session.Updated = now
		data.Sessions[session.ID] = session
		data.ChatExecutions[execution.ID] = execution
		var usage *model.ChatExecutionUsage
		if steps.PromptTokens > 0 || steps.OutputTokens > 0 || steps.ContextTokens > 0 || steps.ContextWindow > 0 || (!execution.Finished.IsZero() && execution.Finished.After(execution.Started)) {
			total := steps.PromptTokens + steps.OutputTokens
			durationMs := int64(0)
			if !execution.Finished.IsZero() && execution.Finished.After(execution.Started) {
				durationMs = execution.Finished.Sub(execution.Started).Milliseconds()
			}
			// 成本口径与用量页一致：执行器无单价时按耗时折算，1 元 = 100 积分。
			cost := workCost(float64(durationMs) / 1000)
			usage = &model.ChatExecutionUsage{
				PromptTokens: steps.PromptTokens, OutputTokens: steps.OutputTokens, TotalTokens: total,
				Cost: cost, Points: cost * 100, DurationMs: durationMs,
				ContextTokens: steps.ContextTokens, ContextWindow: steps.ContextWindow,
			}
		}
		data.Messages[session.ID] = append(data.Messages[session.ID], ChatMessage{
			ID: model.ChatExecutionReplyID(execution.ID), SessionID: session.ID, Role: "assistant", Agent: execution.Executor, Content: output, At: now,
			ExecutionStatus: execution.Status, ExecutionTools: steps.Tools, ExecutionDiff: diff, ExecutionUsage: usage,
			TestStatus: execution.TestStatus, TestOutput: execution.TestOutput,
			VisualStatus: visualStatus, VisualDetail: visualDetail, VisualImage: visualImage,
		})
		return nil
	}); err != nil {
		log.Printf("保存执行结果 %s: %v", execution.ID, err)
	} else {
		progress.finish()
	}
	// 看板联动：执行结束把结果回写到 Issue（成功进评审，失败带原因退回）。
	a.SyncWorkIssueExecution(execution, output)
	// 对话式执行（「让助手接手」）：会话绑定的任务没有 ExecutionID 锚点，SyncWorkIssueExecution
	// 匹配不到它。这里单独回写状态，并把新状态贴到本次回复消息上，用户能在对话里直接看到。
	a.SyncConversationalWorkIssueExecution(execution, output, issueID)
	// 并行工作树联动：worker 跑完进入待评审，失败则丢弃。
	a.SyncWorktreeExecution(execution, output)
	// 真实 token 成本：执行器上报了 usage 才记，缺失时由耗时折算兜底。
	a.RecordExecutionUsage(execution, steps.PromptTokens, steps.OutputTokens)
}

func (a *Service) runApprovedProjectTests(ctx context.Context, execution model.ChatExecution, req ChatExecutionRequest, directory string, progress *chatProgressBuffer) (string, string, error) {
	if len(req.TestCommand) == 0 {
		return "not_configured", "项目未登记测试命令。", nil
	}
	if blocked, reason := assessDangerousCommand(strings.Join(req.TestCommand, " ")); blocked {
		return "skipped", reason, nil
	}
	args, err := json.MarshalIndent(struct {
		Directory string   `json:"目录"`
		Command   []string `json:"命令参数"`
	}{Directory: directory, Command: req.TestCommand}, "", "  ")
	if err != nil {
		return "failed", "无法生成测试审批。", err
	}
	approved, reason := a.approvals.request(ctx, execution.SessionID, req.approvalUser, "project_test", string(args), "在本次执行的目录中运行一次项目登记的测试命令。", func(request chatApprovalRequest) {
		progress.setApproval(&request)
	})
	progress.setApproval(nil)
	if !approved {
		if reason == "" {
			reason = "已拒绝本次测试申请。"
		}
		return "skipped", reason, nil
	}
	progress.tool("project-test", "项目测试", "running", "审批已通过，正在运行测试")
	output, err := runProjectTests(ctx, directory, req.TestCommand)
	if err != nil {
		progress.tool("project-test", "", "failed", "测试执行失败")
		return "failed", output, fmt.Errorf("自动化测试失败：%w", err)
	}
	progress.tool("project-test", "", "completed", "测试通过")
	return "passed", output, nil
}

// runProjectTests 直接执行项目登记的参数数组，不经过 shell，限制时长和输出大小。
func runProjectTests(parent context.Context, directory string, command []string) (string, error) {
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return "", errors.New("项目未配置测试命令")
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = directory
	cmd.Env = append(executorEnv(), "CI=1")
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr limitedOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	output := strings.TrimSpace(stdout.String() + "\n" + stderr.String())
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		if output == "" {
			output = err.Error()
		}
		return output, err
	}
	if output == "" {
		output = "测试命令成功退出（无输出）"
	}
	return output, nil
}

// workIssueByExecution 反查执行所属的 Issue，用于把工具调用写进任务日志。
// 并行工作树 worker 不会回写 issue.ExecutionID，因此额外通过工作树回溯。
func (a *Service) workIssueByExecution(executionID string) string {
	data, err := a.Data()
	if err != nil {
		return ""
	}
	for key, issue := range data.WorkIssues {
		if issue.ExecutionID == executionID {
			return key
		}
	}
	for _, tree := range data.WorkWorktrees {
		if tree.ExecutionID == executionID {
			return tree.IssueID
		}
	}
	return ""
}

func (a *Service) StopChatExecution(user User, key string) error {
	a.chatExecutionMu.Lock()
	defer a.chatExecutionMu.Unlock()
	job, err := a.ChatExecution(user, key)
	if err != nil || job.Status != "running" {
		return err
	}
	if cancel := a.chatExecutionCancels[key]; cancel != nil {
		cancel()
		return nil
	}
	return fmt.Errorf("执行状态暂不可用")
}
