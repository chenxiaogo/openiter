package service

import (
	"fmt"
	"strings"

	"openiter/internal/model"
)

// executorContextPrompt 为交给本机 CLI 执行器的任务拼装结构化上下文。
//
// 本机 CLI 是**无状态单次调用**：每次执行都是一次全新的进程，没有会话记忆。
// 因此「继续刚才的」「按上面说的改」这类指代全靠这里把上下文补进 prompt。
// 拼装顺序按重要性从高到低：
//  1. 当前诉求（放在最前，避免被长上下文淹没）
//  2. 绑定任务（标题/描述/验收标准/历史评论）——执行器要知道自己在修什么
//  3. 会话历史摘要——支持「继续/同上」的指代
//  4. 已执行的工具调用——让执行器知道上次读过哪些文件、跑过什么命令，避免重复劳动
//  5. 项目与环境约束（目录、测试命令）
//  6. Playbook 经验——同类任务的沉淀做法
func (a *Service) executorContextPrompt(data Data, user model.User, session model.ChatSession, project model.LocalProject, question, issueID, playbook string, history []ChatMessage) string {
	var builder strings.Builder

	builder.WriteString("## 当前任务\n")
	builder.WriteString(strings.TrimSpace(question))
	builder.WriteString("\n")

	// 绑定任务：这是执行器最需要的锚点。任务可能已不可见（被删/越权），此时跳过。
	// 派发链路走 issueID 参数；从聊天页接着任务聊时 issueID 为空，回退到会话绑定。
	if issueID == "" {
		issueID = strings.TrimSpace(session.WorkIssueID)
	}
	if issueID != "" {
		if issue, exists := data.WorkIssues[issueID]; exists && workIssueVisible(issue, user) {
			builder.WriteString("\n## 关联看板任务\n")
			fmt.Fprintf(&builder, "- ID：%s\n- 标题：%s\n- 状态：%s\n", issue.ID, issue.Title, issue.State)
			if issue.Assignee != "" {
				fmt.Fprintf(&builder, "- 指派：%s\n", issue.Assignee)
			}
			if len(issue.BlockedBy) > 0 {
				fmt.Fprintf(&builder, "- 前置依赖：%s\n", strings.Join(issue.BlockedBy, "、"))
			}
			if body := strings.TrimSpace(issue.Body); body != "" {
				fmt.Fprintf(&builder, "\n任务描述：\n%s\n", body)
			}
			if acceptance := strings.TrimSpace(issue.Acceptance); acceptance != "" {
				fmt.Fprintf(&builder, "\n验收标准：\n%s\n", acceptance)
			}
			if len(issue.Labels) > 0 {
				fmt.Fprintf(&builder, "\n标签：%s\n", strings.Join(issue.Labels, "、"))
			}
			// 人工评论是最新的补充要求，比原始描述优先级更高。
			comments := make([]model.WorkComment, 0, 8)
			for _, comment := range data.WorkComments {
				if comment.IssueID == issue.ID {
					comments = append(comments, comment)
				}
			}
			if len(comments) > 0 {
				builder.WriteString("\n### 任务评论（越靠后越新，需优先满足）\n")
				start := 0
				if len(comments) > 10 {
					start = len(comments) - 10
				}
				for _, comment := range comments[start:] {
					fmt.Fprintf(&builder, "- [%s] %s\n", comment.Role, strings.TrimSpace(comment.Content))
				}
			}
		}
	}

	// 会话历史：只带最近若干轮，且只带 user/assistant 的正文。
	// 独立 tool 消息是平台内置助手的过程产物，对 CLI 执行器没有指导意义。
	if turns := recentConversationTurns(history, 6); len(turns) > 0 {
		builder.WriteString("\n## 最近的对话上下文（用于理解「继续」「按上面说的」这类指代）\n")
		for _, turn := range turns {
			fmt.Fprintf(&builder, "- %s：%s\n", turn.Role, turn.Content)
		}
	}

	// 本机执行器已跑过的工具调用：挂在 assistant 回复的 ExecutionTools 上（前端「工具调用 N 步」）。
	// 「继续」时必须知道上次读过哪些文件、改过哪里、跑过什么命令，否则会重复劳动或基于过时信息改错。
	if tools := recentExecutorTools(history); len(tools) > 0 {
		builder.WriteString("\n## 上次执行已调用的工具（避免重复读取，注意结果可能已过时）\n")
		for _, line := range tools {
			builder.WriteString(line)
			builder.WriteString("\n")
		}
	}

	// 项目与环境约束：执行器必须知道自己在哪个目录、改完跑什么测试。
	builder.WriteString("\n## 执行环境\n")
	if project.Name != "" {
		fmt.Fprintf(&builder, "- 项目：%s\n", project.Name)
	}
	if project.ProjectDir != "" {
		fmt.Fprintf(&builder, "- 目录：%s（所有文件读写与命令都在此目录内）\n", project.ProjectDir)
	}
	if len(project.TestCommand) > 0 {
		fmt.Fprintf(&builder, "- 自动化测试命令：%s（仅在本轮需要项目测试时使用，只有实际运行过才能报告测试结果）\n", strings.Join(project.TestCommand, " "))
		builder.WriteString(incrementalTestGuidance(project.TestCommand))
	} else {
		builder.WriteString("- 该项目未配置自动化测试命令\n")
	}

	// Playbook 经验放在最后：它是「怎么做」的建议，不应压过「做什么」。
	if strings.TrimSpace(playbook) != "" {
		builder.WriteString("\n## 同类任务的历史经验（Playbook）\n")
		builder.WriteString(strings.TrimSpace(playbook))
		builder.WriteString("\n")
	}

	builder.WriteString("\n## 工具使用约束\n")
	builder.WriteString("- 仅修改 README 等文档时，核对内容与仓库实际配置即可，无需运行项目自动化测试。只有本轮明确要求测试时才运行，不要把未跑项目测试列为剩余问题。\n")
	builder.WriteString("- 浏览器截图（Playwright）：仅当本次改动涉及页面/样式且需要核对渲染结果时按需调用一次；纯后端、配置、文档类改动不要启动浏览器，也不要为确认反复截图。\n")

	builder.WriteString("\n## 输出要求\n")
	builder.WriteString("直接修改代码完成任务，不要只给方案。最终回复需列出：改动文件、关键实现思路、未解决的问题。\n")

	return builder.String()
}

// incrementalTestGuidance 让本机执行器在迭代阶段先跑「改动相关的包/用例」，
// 只有收尾才跑一次项目登记的全量测试命令。
//
// 背景：本机 CLI 是无状态单次调用，一轮任务里往往反复「改一处→跑一次测试」。
// 若每次都跑全量（如 make test = cd server && go test ./...），每轮都要重新编译
// 整个模块，十几轮下来大半时间花在重复的全量测试上。这里给出可执行的替代命令，
// 既保留「最后做全量回归」的正确性，又把中间迭代的成本降下来。
func incrementalTestGuidance(testCommand []string) string {
	joined := strings.ToLower(strings.Join(testCommand, " "))
	full := strings.Join(testCommand, " ")
	isGo := strings.Contains(joined, "go test") || strings.Contains(joined, "make test")
	if isGo {
		return "- 需要运行项目测试时，迭代中改完一处先用 `go test ./internal/<改动包> -run <用例名> -count=1` 只验证相关包（例如只改了 service 就跑 `cd server && go test ./internal/service -run TestXxx`）；全部改完、收尾时再跑一次全量 `" + full + "` 做回归。不要在每次小修改后都跑全量。\n"
	}
	return "- 需要运行项目测试时，迭代中先只跑与本次改动相关的测试子集，全部完成后再跑一次全量 `" + full + "` 做回归；不要在每次小修改后都跑全量。\n"
}

// recentConversationTurns 取最近 N 轮可读对话，跳过工具消息与空内容。
// 单条内容截断到 600 字：上下文要的是「用户要什么」，不是完整日志。
func recentConversationTurns(history []ChatMessage, limit int) []ChatMessage {
	if limit <= 0 || len(history) == 0 {
		return nil
	}
	turns := make([]ChatMessage, 0, limit)
	for index := len(history) - 1; index >= 0 && len(turns) < limit; index-- {
		message := history[index]
		if message.Role != "user" && message.Role != "assistant" {
			continue
		}
		content := strings.TrimSpace(message.Content)
		if content == "" {
			continue
		}
		if runes := []rune(content); len(runes) > 600 {
			content = string(runes[:600]) + "…"
		}
		message.Content = content
		turns = append(turns, message)
	}
	// 收集时是倒序，翻转回时间正序，读起来才符合对话直觉。
	for left, right := 0, len(turns)-1; left < right; left, right = left+1, right-1 {
		turns[left], turns[right] = turns[right], turns[left]
	}
	return turns
}

const (
	executorToolLines = 20
	executorToolRunes = 300
)

// recentExecutorTools 从历史 assistant 回复里提取最近执行的工具调用，
// 渲染成可读清单（前端「工具调用 N 步」的同一份数据）。只取最近若干次执行、
// 每条结果与详情截断，避免把完整日志/文件内容塞爆 prompt。
func recentExecutorTools(history []ChatMessage) []string {
	var lines []string
	for index := len(history) - 1; index >= 0 && len(lines) < executorToolLines; index-- {
		message := history[index]
		if message.Role != "assistant" || len(message.ExecutionTools) == 0 {
			continue
		}
		for t := len(message.ExecutionTools) - 1; t >= 0 && len(lines) < executorToolLines; t-- {
			tool := message.ExecutionTools[t]
			name := strings.TrimSpace(tool.Name)
			if name == "" {
				continue
			}
			detail := truncate(tool.Detail, executorToolRunes)
			line := "- " + name
			if detail != "" {
				line += "：" + detail
			}
			if tool.Status == "failed" || tool.Status == "interrupted" {
				line += "（" + tool.Status + "）"
			}
			lines = append(lines, line)
		}
	}
	// 收集时是倒序（最新的在前），翻转成时间正序。
	for left, right := 0, len(lines)-1; left < right; left, right = left+1, right-1 {
		lines[left], lines[right] = lines[right], lines[left]
	}
	return lines
}
