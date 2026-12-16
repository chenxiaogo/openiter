package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"openiter/internal/model"
)

// runInScope 判断运行记录是否落在指定作用域内。
func runInScope(run Run, scope ChatScope) bool {
	switch scope.Kind {
	case "workflow":
		return run.Workflow == scope.ID
	case "environment":
		return run.Environment == scope.ID
	case "run":
		return run.ID == scope.ID
	default:
		return true
	}
}

// CallTool 不带作用域（外部 MCP 调用沿用全部可见范围）。
func (a *Service) CallTool(user User, name string, args map[string]any) (string, error) {
	return a.CallToolScoped(user, name, args, ChatScope{ID: "all", Kind: "all"})
}

// writeTools 是「会产生副作用」的工具白名单，只读模式据此一刀切拦截。
// 集中维护的原因：过去用一长串 || 判断，新增工具时漏登记就等于把写能力暴露给
// 只读的外部 MCP 客户端。新增写工具时**必须**在这里登记。
var writeTools = map[string]bool{
	"openiter_create_work_item": true,
	"openiter_start_run":        true,
	"openiter_decide":           true,
	"openiter_create_issue":     true,
	"openiter_update_issue":     true,
	"openiter_move_issue":       true,
	"openiter_comment_issue":    true,
	"openiter_split_issue":      true,
	"openiter_distill_issue":    true,
	"openiter_dispatch_issue":   true,
	"openiter_review_issue":     true,
	"openiter_save_squad":       true,
	"openiter_route_issue":      true,
	"openiter_save_autopilot":   true,
	"openiter_save_skill":       true,
}

func (a *Service) MCPTools() []MCPTool {
	return []MCPTool{
		{Name: "openiter_list_workflows", Description: "列出可用工作流模板", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}},
		{Name: "openiter_get_run", Description: "按运行 ID 查看节点状态和产物", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"runId": map[string]string{"type": "string"}}, "required": []string{"runId"}}},
		{Name: "openiter_list_runs", Description: "列出当前工作空间的运行记录", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}},
		{Name: "openiter_create_work_item", Description: "根据标题和验收标准创建并启动工作项（写操作）", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"title": map[string]string{"type": "string"}, "acceptance": map[string]string{"type": "string"}}, "required": []string{"title", "acceptance"}}},
		{Name: "openiter_start_run", Description: "按工作流与环境启动一次运行（写操作）", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"workflow": map[string]string{"type": "string"}, "environment": map[string]string{"type": "string"}, "title": map[string]string{"type": "string"}, "description": map[string]string{"type": "string"}}, "required": []string{"workflow", "environment", "title", "description"}}},
		{Name: "openiter_decide", Description: "通过或打回等待中的审批节点（写操作）", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"runId": map[string]string{"type": "string"}, "node": map[string]string{"type": "string"}, "decision": map[string]string{"type": "string"}, "reason": map[string]string{"type": "string"}}, "required": []string{"runId", "node", "decision"}}},
		{Name: "openiter_list_issues", Description: "列出工作看板任务（状态/指派/阻塞），可按状态过滤", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"state": map[string]string{"type": "string"}}}},
		{Name: "openiter_dispatch_issue", Description: "把看板任务派发给指派的执行器（写操作）", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"issueId": map[string]string{"type": "string"}}, "required": []string{"issueId"}}},
		{Name: "openiter_review_issue", Description: "评审看板任务：通过关闭或驳回退回（写操作）", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"issueId": map[string]string{"type": "string"}, "approved": map[string]string{"type": "string"}, "note": map[string]string{"type": "string"}}, "required": []string{"issueId", "approved"}}},
		// 以下四个工具补齐「AI 说了就要做到」的看板流程：改单、挪状态、评论交接、拆子任务。
		// 之前只有建单/派发/评审，助手说「我改一下描述」「拆成三步」时没有工具可用，
		// 只能口头答应而不落库——这正是用户反馈的断点。
		{Name: "openiter_update_issue", Description: "修改看板任务的标题/描述/验收标准/优先级/指派执行器/标签（写操作，只传要改的字段）", InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"issueId":    map[string]string{"type": "string", "description": "任务 ID"},
			"title":      map[string]string{"type": "string", "description": "新标题"},
			"body":       map[string]string{"type": "string", "description": "新描述"},
			"acceptance": map[string]string{"type": "string", "description": "新验收标准"},
			"priority":   map[string]string{"type": "string", "description": "P0/P1/P2/P3"},
			"assignee":   map[string]string{"type": "string", "description": "执行器 ID"},
			"labels":     map[string]string{"type": "string", "description": "逗号分隔的标签，传空串表示清空"},
		}, "required": []string{"issueId"}}},
		{Name: "openiter_move_issue", Description: "把看板任务移到指定状态：backlog/todo/running/review/done（写操作）", InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"issueId": map[string]string{"type": "string"},
			"state":   map[string]string{"type": "string", "description": "backlog 待规划 / todo 待领取 / running 执行中 / review 待评审 / done 已完成"},
		}, "required": []string{"issueId", "state"}}},
		{Name: "openiter_comment_issue", Description: "在看板任务下追加一条评论（写操作）；对已完成任务评论会自动唤醒并重新派发执行", InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"issueId": map[string]string{"type": "string"},
			"content": map[string]string{"type": "string", "description": "评论内容：补充要求、修改意见或交接说明"},
		}, "required": []string{"issueId", "content"}}},
		{Name: "openiter_split_issue", Description: "把任务拆成有序子任务（写操作）：同一 stage 并行，后一 stage 等前一 stage 全部完成", InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"issueId": map[string]string{"type": "string", "description": "父任务 ID"},
			"parts":   map[string]string{"type": "string", "description": "子任务标题列表，用换行分隔，按顺序即 stage 顺序"},
		}, "required": []string{"issueId", "parts"}}},
		{Name: "openiter_list_inbox", Description: "列出需要人决策的收件箱事项（待评审/被阻塞/执行失败/提及），只读", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}},
		{Name: "openiter_distill_issue", Description: "把已完成任务沉淀成 Playbook 经验（写操作），后续同类任务自动复用", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"issueId": map[string]string{"type": "string"}}, "required": []string{"issueId"}}},
		// 以下工具补齐「小队 / 定时任务 / Playbook / 用量 / 工作树 / 产物」这些此前 AI 完全无法触达的能力域。
		// 没有它们时，用户说「建个小队」「每天九点跑一次」「看看这个任务花了多少」助手都只能拒绝。
		{Name: "openiter_list_squads", Description: "列出小队（人与 Agent 混编团队）及成员，只读", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}},
		{Name: "openiter_save_squad", Description: "新建或更新小队（写操作）：指定成员与 leader", InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"squadId": map[string]string{"type": "string", "description": "更新时传；新建留空"},
			"name":    map[string]string{"type": "string", "description": "小队名称"},
			"purpose": map[string]string{"type": "string", "description": "这支小队负责什么"},
			"members": map[string]string{"type": "string", "description": "成员：执行器 ID 或成员账号，逗号分隔"},
			"leader":  map[string]string{"type": "string", "description": "leader，必须是成员之一"},
		}, "required": []string{"name", "members"}}},
		{Name: "openiter_route_issue", Description: "把任务交给所属小队，由 leader 按负载与成功率自动选一个 Agent 并派发（写操作）", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"issueId": map[string]string{"type": "string"}}, "required": []string{"issueId"}}},
		{Name: "openiter_list_autopilots", Description: "列出定时任务（cron）及其下次运行时间，只读", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}},
		{Name: "openiter_save_autopilot", Description: "新建或更新定时任务（写操作）：按 cron 定时生成任务并交给执行器", InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"autopilotId": map[string]string{"type": "string", "description": "更新时传；新建留空"},
			"name":        map[string]string{"type": "string", "description": "任务名称"},
			"schedule":    map[string]string{"type": "string", "description": "5 段 cron，如 0 9 * * 1-5 表示工作日 9 点"},
			"prompt":      map[string]string{"type": "string", "description": "交给执行器的指令"},
			"assignee":    map[string]string{"type": "string", "description": "执行器 ID，留空用平台助手"},
			"enabled":     map[string]string{"type": "string", "description": "true / false"},
		}, "required": []string{"name", "schedule", "prompt"}}},
		{Name: "openiter_list_skills", Description: "列出 Playbook（沉淀的团队经验），只读", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}},
		{Name: "openiter_save_skill", Description: "新建或更新 Playbook 经验（写操作），会被自动注入同类任务的执行提示词", InputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"skillId":     map[string]string{"type": "string", "description": "更新时传；新建留空"},
			"name":        map[string]string{"type": "string", "description": "经验名称"},
			"content":     map[string]string{"type": "string", "description": "经验正文：做法、坑、验证方式"},
			"description": map[string]string{"type": "string", "description": "一句话说明"},
			"tags":        map[string]string{"type": "string", "description": "逗号分隔标签，通常填执行器 ID"},
		}, "required": []string{"name", "content"}}},
		{Name: "openiter_issue_usage", Description: "查看某任务的运行次数、token 与成本，只读", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"issueId": map[string]string{"type": "string"}}, "required": []string{"issueId"}}},
		{Name: "openiter_issue_logs", Description: "回放某任务的执行日志（工具调用、命令、错误），只读", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"issueId": map[string]string{"type": "string"}}, "required": []string{"issueId"}}},
		{Name: "openiter_list_worktrees", Description: "列出任务的并行工作树（多方案并行执行），只读", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"issueId": map[string]string{"type": "string"}}, "required": []string{"issueId"}}},
		{Name: "openiter_list_artifacts", Description: "列出任务的产物（报告、补丁、文档），只读", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"issueId": map[string]string{"type": "string"}}}},
	}
}

func (a *Service) MCPDispatch(req MCPRequest, readOnly bool, user User) (any, error) {
	switch req.Method {
	case "initialize":
		return map[string]any{"protocolVersion": "2024-11-05", "serverInfo": map[string]string{"name": "openiter-mcp", "version": "1.0.0"}, "capabilities": map[string]any{"tools": map[string]any{}}}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		tools := a.MCPTools()
		if readOnly {
			tools = tools[:3]
		}
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		name, _ := req.Params["name"].(string)
		args, _ := req.Params["arguments"].(map[string]any)
		// 只读闸门必须覆盖全部写工具：新增看板写工具后若漏登记，
		// 外部 MCP 客户端就能在只读模式修改任务。
		if readOnly && writeTools[name] {
			return nil, errors.New("只读模式禁止执行写操作工具 " + name)
		}
		text, err := a.CallTool(user, name, args)
		if err != nil {
			return map[string]any{"content": []map[string]string{{"type": "text", "text": err.Error()}}, "isError": true}, nil
		}
		return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "isError": false}, nil
	default:
		return nil, fmt.Errorf("未知方法 %s", req.Method)
	}
}

// CallToolScoped 与 CallTool 一致，但把对话作用域作为硬约束应用到工具结果：
// 作用域标识由服务端校验后传入，不信任模型生成的参数。
func (a *Service) CallToolScoped(user User, name string, args map[string]any, scope ChatScope) (string, error) {
	if scope.Kind == "run" && name == "openiter_create_work_item" {
		return "", errors.New("单条运行记录作用域下不允许创建新工作项")
	}
	data, err := a.Data()
	if err != nil {
		return "", err
	}
	switch name {
	case "openiter_list_workflows":
		if scope.Kind == "workflow" {
			flow, exists := data.Workflows[scope.ID]
			if !exists {
				return "", errors.New("工作流不存在")
			}
			return flow.ID + " " + flow.Name, nil
		}
		var lines []string
		for _, flow := range data.Workflows {
			lines = append(lines, flow.ID+" "+flow.Name)
		}
		sort.Strings(lines)
		return strings.Join(lines, "\n"), nil
	case "openiter_list_runs":
		var lines []string
		for _, run := range data.Runs {
			if run.Space != user.Space || !user.CanSeeResource(run.OrgID) || !runInScope(run, scope) {
				continue
			}
			lines = append(lines, run.ID+" ["+run.Status+"] "+run.Intent.Title)
		}
		sort.Strings(lines)
		return strings.Join(lines, "\n"), nil
	case "openiter_get_run":
		runID, _ := args["runId"].(string)
		run, exists := data.Runs[runID]
		if !exists || run.Space != user.Space || !user.CanSeeResource(run.OrgID) || !runInScope(run, scope) {
			return "", errors.New("运行不存在或不在当前作用域")
		}
		var text strings.Builder
		fmt.Fprintf(&text, "%s [%s]\n", run.Intent.Title, run.Status)
		for _, step := range run.Steps {
			fmt.Fprintf(&text, "- %s (%s) %s\n", step.Name, step.ID, step.Status)
			if step.Output != "" {
				fmt.Fprintf(&text, "%s\n", step.Output)
			}
		}
		return text.String(), nil
	case "openiter_create_work_item":
		title, _ := args["title"].(string)
		acceptance, _ := args["acceptance"].(string)
		if strings.TrimSpace(title) == "" || strings.TrimSpace(acceptance) == "" {
			return "", errors.New("缺少标题或验收标准")
		}
		flowID := "openspec-requirement"
		environment := "dev"
		if scope.Kind == "workflow" {
			flowID = scope.ID
		} else if scope.Kind == "environment" {
			environment = scope.ID
		}
		flow, exists := data.Workflows[flowID]
		if !exists {
			return "", errors.New("工作流不存在：" + flowID)
		}
		run := Run{ID: "run-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Environment: environment, Workflow: flow.ID, Intent: Intent{Title: title, Description: title, Type: "requirement", Priority: "P2", Acceptance: acceptance}, Status: "running", Mode: "live", Created: time.Now().UTC(), Events: []Event{}, Decisions: []Decision{}}
		if a.Demo {
			run.Mode = "demo"
		}
		err := a.Update(func(d *Data) error {
			resolved, resolveErr := ResolveNodes(flow.Nodes, d.Configs)
			if resolveErr != nil {
				return resolveErr
			}
			for _, node := range resolved {
				status := "pending"
				if node.Optional {
					status = "skipped"
				}
				run.Steps = append(run.Steps, Step{Node: node, Status: status})
			}
			if err := EnforceDeployment(&run, d.Configs); err != nil {
				return err
			}
			// Update 已持有写锁，这里直接用回调内的数据，避免二次读 Store 自锁。
			if err := BindWorkflowWorkspaceFrom(d, &run, ""); err != nil {
				return err
			}
			run.Record("", "由 MCP 创建工作项")
			d.Runs[run.ID] = run
			return nil
		})
		if err != nil {
			return "", err
		}
		go a.Advance(run.ID)
		return "已创建 " + run.ID, nil
	case "openiter_start_run":
		workflowID, _ := args["workflow"].(string)
		environment, _ := args["environment"].(string)
		title, _ := args["title"].(string)
		description, _ := args["description"].(string)
		if strings.TrimSpace(workflowID) == "" || strings.TrimSpace(environment) == "" || strings.TrimSpace(title) == "" || strings.TrimSpace(description) == "" {
			return "", errors.New("缺少 workflow、environment、title 或 description")
		}
		flow, exists := data.Workflows[workflowID]
		if !exists || data.Configs[environment].Kind != "environment" {
			return "", errors.New("工作流或目标环境不存在")
		}
		if flow.Type != "requirement" {
			return "", errors.New("该工作流类型为 " + flow.Type + "，工具只支持需求类交付")
		}
		if environment == "prod" && a.Demo {
			return "", errors.New("演示模式仅支持非生产环境")
		}
		// 验收标准用标题兜底，与自然语言入口同一口径。
		acceptance := "按描述完成实现，关键路径有自动化测试覆盖，且现有用例不回归：「" + title + "」"
		run := Run{ID: "run-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Environment: environment, Workflow: flow.ID, Intent: Intent{Title: title, Description: description, Type: "requirement", Priority: "P2", Acceptance: acceptance}, Status: "running", Mode: "live", ApprovalMode: model.RunModeManual, Created: time.Now().UTC(), Events: []Event{}, Decisions: []Decision{}}
		if a.Demo {
			run.Mode = "demo"
		}
		if err := a.Update(func(d *Data) error {
			resolved, resolveErr := ResolveNodes(flow.Nodes, d.Configs)
			if resolveErr != nil {
				return resolveErr
			}
			for _, node := range resolved {
				status := "pending"
				if node.Optional {
					status = "skipped"
				}
				run.Steps = append(run.Steps, Step{Node: node, Status: status})
			}
			if err := EnforceDeployment(&run, d.Configs); err != nil {
				return err
			}
			if err := BindWorkflowWorkspaceFrom(d, &run, ""); err != nil {
				return err
			}
			run.Record("", "由助手启动工作流运行")
			d.Runs[run.ID] = run
			return nil
		}); err != nil {
			return "", err
		}
		go a.Advance(run.ID)
		return "已启动 " + run.ID, nil
	case "openiter_decide":
		runID, _ := args["runId"].(string)
		node, _ := args["node"].(string)
		decision, _ := args["decision"].(string)
		reason, _ := args["reason"].(string)
		if decision != "approve" && decision != "reject" {
			return "", errors.New("decision 只能是 approve 或 reject")
		}
		if decision == "reject" && strings.TrimSpace(reason) == "" {
			return "", errors.New("打回时必须填写 reason")
		}
		if err := a.DecideToolRun(user, runID, node, decision, reason); err != nil {
			return "", err
		}
		return "已记录审批决定：" + decision, nil
	case "openiter_list_issues":
		state, _ := args["state"].(string)
		issues, listErr := a.WorkIssues(user)
		if listErr != nil {
			return "", listErr
		}
		var lines []string
		for _, issue := range issues {
			if state != "" && issue.State != state {
				continue
			}
			line := fmt.Sprintf("%s [%s] %s · %s", issue.ID, issue.State, issue.Title, issue.AssigneeLabel())
			if len(issue.BlockedBy) > 0 {
				line += " · 阻塞"
			}
			lines = append(lines, line)
		}
		sort.Strings(lines)
		if len(lines) == 0 {
			return "看板上没有" + map[string]string{"todo": "待领取", "running": "执行中", "review": "待评审", "done": "已完成", "backlog": "待规划"}[state] + "状态的任务", nil
		}
		return strings.Join(lines, "\n"), nil
	case "openiter_dispatch_issue":
		issueID, _ := args["issueId"].(string)
		if strings.TrimSpace(issueID) == "" {
			return "", errors.New("缺少 issueId")
		}
		dispatchCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		issue, dispatchErr := a.DispatchWorkIssue(dispatchCtx, user, issueID)
		if dispatchErr != nil {
			return "", dispatchErr
		}
		return "已派发 " + issue.ID + "（" + issue.State + "），执行器 " + issue.AssigneeLabel(), nil
	case "openiter_review_issue":
		issueID, _ := args["issueId"].(string)
		approved, _ := args["approved"].(string)
		note, _ := args["note"].(string)
		if strings.TrimSpace(issueID) == "" {
			return "", errors.New("缺少 issueId")
		}
		if approved != "true" && approved != "false" {
			return "", errors.New("approved 只能是 true 或 false")
		}
		issue, reviewErr := a.ReviewWorkIssue(user, issueID, approved == "true", note)
		if reviewErr != nil {
			return "", reviewErr
		}
		return "已评审 " + issue.ID + "：" + map[bool]string{true: "通过关闭", false: "驳回并关闭任务（需求不做）"}[approved == "true"], nil
	case "openiter_update_issue":
		// 只传要改的字段：缺省字段用现有值回填，避免把没提到的字段清空。
		// SaveWorkIssue 的语义是「整体覆盖」，所以这里必须先读出当前值。
		issueID, _ := args["issueId"].(string)
		if strings.TrimSpace(issueID) == "" {
			return "", errors.New("缺少 issueId")
		}
		current, _, lookupErr := a.WorkIssue(user, issueID)
		if lookupErr != nil {
			return "", lookupErr
		}
		in := WorkIssueInput{
			Title: current.Title, Body: current.Body, Priority: current.Priority,
			Assignee: current.Assignee, AgentIDs: current.AgentIDs, ExecutionMode: current.ExecutionMode,
			ProfileID: current.ProfileID, WorkflowID: current.WorkflowID, Environment: current.Environment,
			WorkspaceID: current.WorkspaceID, ProjectID: current.ProjectID, SquadID: current.SquadID, Labels: current.Labels,
		}
		acceptance := current.Acceptance
		in.Acceptance = &acceptance
		changed := []string{}
		if value, ok := args["title"].(string); ok && strings.TrimSpace(value) != "" {
			in.Title = value
			changed = append(changed, "标题")
		}
		if value, ok := args["body"].(string); ok {
			in.Body = value
			changed = append(changed, "描述")
		}
		if value, ok := args["acceptance"].(string); ok {
			in.Acceptance = &value
			changed = append(changed, "验收标准")
		}
		if value, ok := args["priority"].(string); ok && strings.TrimSpace(value) != "" {
			in.Priority = strings.ToUpper(strings.TrimSpace(value))
			changed = append(changed, "优先级")
		}
		if value, ok := args["assignee"].(string); ok && strings.TrimSpace(value) != "" {
			in.Assignee = strings.TrimSpace(value)
			changed = append(changed, "执行器")
		}
		// labels 允许显式清空：传空串是「清空」，不传是「不动」。
		if value, ok := args["labels"].(string); ok {
			var labels []string
			for _, item := range strings.Split(strings.ReplaceAll(value, "，", ","), ",") {
				if item = strings.TrimSpace(item); item != "" {
					labels = append(labels, item)
				}
			}
			in.Labels = labels
			changed = append(changed, "标签")
		}
		if len(changed) == 0 {
			return "", errors.New("没有要修改的字段：请至少提供 title/body/acceptance/priority/assignee/labels 之一")
		}
		updated, updateErr := a.SaveWorkIssue(user, issueID, in)
		if updateErr != nil {
			return "", updateErr
		}
		return "已更新 " + updated.ID + " 的" + strings.Join(changed, "、") + "，当前状态 " + updated.State, nil
	case "openiter_move_issue":
		issueID, _ := args["issueId"].(string)
		state, _ := args["state"].(string)
		if strings.TrimSpace(issueID) == "" || strings.TrimSpace(state) == "" {
			return "", errors.New("缺少 issueId 或 state")
		}
		moved, moveErr := a.MoveWorkIssue(user, issueID, strings.TrimSpace(state))
		if moveErr != nil {
			return "", moveErr
		}
		label := map[string]string{"backlog": "待规划", "todo": "待领取", "running": "执行中", "review": "待评审", "done": "已完成"}[moved.State]
		return "已把 " + moved.ID + " 移到「" + label + "」", nil
	case "openiter_comment_issue":
		issueID, _ := args["issueId"].(string)
		content, _ := args["content"].(string)
		if strings.TrimSpace(issueID) == "" || strings.TrimSpace(content) == "" {
			return "", errors.New("缺少 issueId 或 content")
		}
		comment, commentErr := a.AddWorkComment(user, issueID, user.Name, "human", content)
		if commentErr != nil {
			return "", commentErr
		}
		// AddWorkComment 对已完成任务会唤醒并重新派发，这里把结果如实告诉模型。
		latest, _, _ := a.WorkIssue(user, issueID)
		if latest.State == model.IssueRunning {
			return "已评论 " + issueID + "，任务已重新派发执行（状态：" + latest.State + "）", nil
		}
		return "已评论 " + issueID + "（评论 " + comment.ID + "），当前状态 " + latest.State, nil
	case "openiter_split_issue":
		issueID, _ := args["issueId"].(string)
		parts, _ := args["parts"].(string)
		if strings.TrimSpace(issueID) == "" || strings.TrimSpace(parts) == "" {
			return "", errors.New("缺少 issueId 或 parts")
		}
		var inputs []WorkIssueInput
		for _, line := range strings.Split(parts, "\n") {
			line = strings.TrimSpace(strings.TrimLeft(line, "-*0123456789. "))
			if line == "" {
				continue
			}
			inputs = append(inputs, WorkIssueInput{Title: line, Body: line, Priority: "P2"})
		}
		if len(inputs) == 0 {
			return "", errors.New("没有可用的子任务标题")
		}
		children, splitErr := a.SplitWorkIssue(user, issueID, inputs)
		if splitErr != nil {
			return "", splitErr
		}
		var lines []string
		for _, child := range children {
			lines = append(lines, fmt.Sprintf("%s（stage %d）%s", child.ID, child.Stage, child.Title))
		}
		return "已把 " + issueID + " 拆成 " + fmt.Sprint(len(children)) + " 个子任务：\n" + strings.Join(lines, "\n"), nil
	case "openiter_list_inbox":
		items, inboxErr := a.WorkInbox(user)
		if inboxErr != nil {
			return "", inboxErr
		}
		if len(items) == 0 {
			return "收件箱没有待处理事项", nil
		}
		var lines []string
		for _, item := range items {
			if item.Read {
				continue
			}
			line := "[" + item.Kind + "] " + item.Title
			if item.Detail != "" {
				line += " · " + item.Detail
			}
			if item.IssueID != "" {
				line += " · 任务 " + item.IssueID
			}
			lines = append(lines, line)
		}
		if len(lines) == 0 {
			return "收件箱没有未读事项", nil
		}
		return strings.Join(lines, "\n"), nil
	case "openiter_distill_issue":
		issueID, _ := args["issueId"].(string)
		if strings.TrimSpace(issueID) == "" {
			return "", errors.New("缺少 issueId")
		}
		skill, distillErr := a.DistillWorkIssue(user, issueID)
		if distillErr != nil {
			return "", distillErr
		}
		return "已沉淀 Playbook「" + skill.Name + "」（" + skill.ID + "），后续同类任务会自动复用", nil
	case "openiter_list_squads":
		squads, listErr := a.WorkSquads(user)
		if listErr != nil {
			return "", listErr
		}
		if len(squads) == 0 {
			return "还没有小队", nil
		}
		var lines []string
		for _, squad := range squads {
			lines = append(lines, fmt.Sprintf("%s %s · leader=%s · 成员=%s", squad.ID, squad.Name, squad.Leader, strings.Join(squad.Members, "、")))
		}
		return strings.Join(lines, "\n"), nil
	case "openiter_save_squad":
		name, _ := args["name"].(string)
		if strings.TrimSpace(name) == "" {
			return "", errors.New("缺少小队名称")
		}
		var members []string
		for _, item := range strings.Split(strings.ReplaceAll(argString(args, "members"), "，", ","), ",") {
			if item = strings.TrimSpace(item); item != "" {
				members = append(members, item)
			}
		}
		if len(members) == 0 {
			return "", errors.New("请至少指定一个成员")
		}
		squad, saveErr := a.SaveWorkSquad(user, argString(args, "squadId"), model.WorkSquad{
			Name: strings.TrimSpace(name), Purpose: argString(args, "purpose"),
			Leader: argString(args, "leader"), Members: members,
		})
		if saveErr != nil {
			return "", saveErr
		}
		return fmt.Sprintf("已保存小队「%s」（%s），%d 名成员，leader=%s", squad.Name, squad.ID, len(squad.Members), squad.Leader), nil
	case "openiter_route_issue":
		issueID, _ := args["issueId"].(string)
		if strings.TrimSpace(issueID) == "" {
			return "", errors.New("缺少 issueId")
		}
		routed, routeErr := a.AutoRouteAndDispatch(context.Background(), user, issueID)
		if routeErr != nil {
			return "", routeErr
		}
		return "已把 " + routed.ID + " 交给小队，路由到执行器 " + routed.AssigneeLabel() + "（状态：" + routed.State + "）", nil
	case "openiter_list_autopilots":
		jobs, listErr := a.WorkAutopilots(user)
		if listErr != nil {
			return "", listErr
		}
		if len(jobs) == 0 {
			return "还没有定时任务", nil
		}
		var lines []string
		for _, job := range jobs {
			state := "已暂停"
			if job.Enabled {
				state = "已启用"
			}
			line := fmt.Sprintf("%s %s · %s · %s · 已运行 %d 次", job.ID, job.Name, job.Schedule, state, job.Runs)
			if job.NextRun != "" {
				line += " · 下次 " + job.NextRun
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n"), nil
	case "openiter_save_autopilot":
		name, _ := args["name"].(string)
		schedule, _ := args["schedule"].(string)
		prompt, _ := args["prompt"].(string)
		if strings.TrimSpace(name) == "" || strings.TrimSpace(schedule) == "" || strings.TrimSpace(prompt) == "" {
			return "", errors.New("缺少 name、schedule 或 prompt")
		}
		enabled := true
		if value, ok := args["enabled"].(string); ok {
			enabled = strings.TrimSpace(strings.ToLower(value)) != "false"
		}
		job, saveErr := a.SaveWorkAutopilot(user, argString(args, "autopilotId"), model.WorkAutopilot{
			Name: strings.TrimSpace(name), Schedule: strings.TrimSpace(schedule),
			Prompt: prompt, Assignee: argString(args, "assignee"), Enabled: enabled,
		})
		if saveErr != nil {
			return "", saveErr
		}
		return fmt.Sprintf("已保存定时任务「%s」（%s），cron=%s，%s", job.Name, job.ID, job.Schedule, map[bool]string{true: "已启用", false: "已暂停"}[job.Enabled]), nil
	case "openiter_list_skills":
		skills, listErr := a.WorkSkills(user)
		if listErr != nil {
			return "", listErr
		}
		if len(skills) == 0 {
			return "还没有 Playbook 经验", nil
		}
		var lines []string
		for _, skill := range skills {
			lines = append(lines, fmt.Sprintf("%s %s · 复用 %d 次 · 标签 %s", skill.ID, skill.Name, skill.Uses, strings.Join(skill.Tags, "、")))
		}
		return strings.Join(lines, "\n"), nil
	case "openiter_save_skill":
		name, _ := args["name"].(string)
		content, _ := args["content"].(string)
		if strings.TrimSpace(name) == "" || strings.TrimSpace(content) == "" {
			return "", errors.New("缺少 name 或 content")
		}
		var tags []string
		for _, item := range strings.Split(strings.ReplaceAll(argString(args, "tags"), "，", ","), ",") {
			if item = strings.TrimSpace(item); item != "" {
				tags = append(tags, item)
			}
		}
		skill, saveErr := a.SaveWorkSkill(user, argString(args, "skillId"), model.WorkSkill{
			Name: strings.TrimSpace(name), Content: content,
			Description: argString(args, "description"), Tags: tags,
		})
		if saveErr != nil {
			return "", saveErr
		}
		return "已保存 Playbook「" + skill.Name + "」（" + skill.ID + "），后续同类任务会自动注入", nil
	case "openiter_issue_usage":
		issueID, _ := args["issueId"].(string)
		if strings.TrimSpace(issueID) == "" {
			return "", errors.New("缺少 issueId")
		}
		usage, usageErr := a.WorkIssueUsage(user, issueID)
		if usageErr != nil {
			return "", usageErr
		}
		return fmt.Sprintf("任务 %s：执行器 %s · 运行 %d 次 · 完成 %d · 失败 %d · 耗时 %.1f 秒 · 成本 %.4f",
			issueID, usage.Assignee, usage.Runs, usage.Completed, usage.Failed, usage.Seconds, usage.Cost), nil
	case "openiter_issue_logs":
		issueID, _ := args["issueId"].(string)
		if strings.TrimSpace(issueID) == "" {
			return "", errors.New("缺少 issueId")
		}
		logs, logErr := a.WorkRunLogs(user, issueID)
		if logErr != nil {
			return "", logErr
		}
		if len(logs) == 0 {
			return "该任务还没有执行日志", nil
		}
		start := 0
		if len(logs) > 40 {
			start = len(logs) - 40
		}
		var lines []string
		for _, entry := range logs[start:] {
			lines = append(lines, fmt.Sprintf("[%s] %s %s · %s", entry.At.Format("15:04:05"), entry.Kind, entry.Name, truncateText(entry.Detail, 200)))
		}
		return strings.Join(lines, "\n"), nil
	case "openiter_list_worktrees":
		issueID, _ := args["issueId"].(string)
		if strings.TrimSpace(issueID) == "" {
			return "", errors.New("缺少 issueId")
		}
		trees, treeErr := a.WorkWorktrees(user, issueID)
		if treeErr != nil {
			return "", treeErr
		}
		if len(trees) == 0 {
			return "该任务还没有并行工作树", nil
		}
		var lines []string
		for _, tree := range trees {
			line := fmt.Sprintf("%s %s · 执行器 %s · 状态 %s", tree.ID, tree.Branch, tree.Executor, tree.Status)
			if tree.Variant != "" {
				line += " · 方案 " + tree.Variant
			}
			if tree.Summary != "" {
				line += " · " + truncateText(tree.Summary, 120)
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n"), nil
	case "openiter_list_artifacts":
		issueID := argString(args, "issueId")
		items, artErr := a.WorkArtifacts(user, issueID)
		if artErr != nil {
			return "", artErr
		}
		if len(items) == 0 {
			return "还没有产物", nil
		}
		var lines []string
		for _, item := range items {
			lines = append(lines, fmt.Sprintf("%s %s · %s · %d 字", item.ID, item.Name, item.ContentType, len([]rune(item.Content))))
		}
		return strings.Join(lines, "\n"), nil
	default:
		return "", fmt.Errorf("未知工具 %s", name)
	}
}

// argString 读取字符串参数并去空格，避免每个分支重复断言。
func argString(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return strings.TrimSpace(value)
}

// truncateText 按字符截断，用于日志等长文本的摘要展示。
func truncateText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}

var MCPSessions = struct {
	sync.Mutex
	Clients map[string]chan []byte
}{Clients: map[string]chan []byte{}}

type externalMCPClient struct{ client *http.Client }

func (a *Service) ExternalMCPCall(ctx context.Context, server MCPServer, tool string, args map[string]any) (string, error) {
	if !server.Enabled || server.URLRef == "" {
		return "", errors.New("MCP 服务未启用")
	}
	address := os.Getenv(server.URLRef)
	if address == "" {
		return "", errors.New("MCP 端点未配置")
	}
	client := &externalMCPClient{client: a.Client}
	init, err := client.Call(ctx, address, os.Getenv(server.HeadersRef), MCPRequest{JSONRPC: "2.0", ID: 1, Method: "initialize", Params: map[string]any{"protocolVersion": "2024-11-05"}})
	if err != nil {
		return "", err
	}
	if init.Error != nil {
		return "", errors.New("MCP 初始化失败")
	}
	result, err := client.Call(ctx, address, os.Getenv(server.HeadersRef), MCPRequest{JSONRPC: "2.0", ID: 2, Method: "tools/call", Params: map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		return "", err
	}
	if result.Error != nil {
		return "", fmt.Errorf("MCP 调用失败：%v", result.Error)
	}
	payload, _ := json.Marshal(result.Result)
	return string(payload), nil
}
