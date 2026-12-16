package service

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 人工审批中心：原样移植自 k8s 平台运维助手（ops_assistant_approval.go）。
// 工具调用 goroutine 阻塞在 done channel 上，审批决定经 HTTP resolve 写回 channel；
// SSE 断开 / 超时按拒绝处理。审批不落库——请求方挂在聊天流上，流断了审批也就没有意义。

const assistantApprovalWaitTTL = 5 * time.Minute

type chatApprovalRequest struct {
	ID     uint   `json:"id"`
	Tool   string `json:"tool"`
	Args   string `json:"args"`
	Reason string `json:"reason"`
	Hint   string `json:"hint"`
}

type assistantApproval struct {
	ID        uint
	SessionID string
	User      User
	Tool      string
	Args      string
	Reason    string
	done      chan bool
}

type assistantApprovalBroker struct {
	mu      sync.Mutex
	seq     uint
	pending map[uint]*assistantApproval
}

// request 登记一条审批、推给前端并阻塞等待决定。
// 返回：是否放行；拒绝原因（超时 / 会话结束）非空时前端展示它。
func (b *assistantApprovalBroker) request(ctx context.Context, sessionID string, user User, tool, args, reason string, notify func(chatApprovalRequest)) (bool, string) {
	b.mu.Lock()
	b.seq++
	item := &assistantApproval{
		ID: b.seq, SessionID: sessionID, User: user,
		Tool: tool, Args: args, Reason: reason, done: make(chan bool, 1),
	}
	b.pending[item.ID] = item
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.pending, item.ID)
		b.mu.Unlock()
	}()

	notify(chatApprovalRequest{
		ID: item.ID, Tool: tool, Args: args, Reason: reason,
		Hint: "请在聊天窗口点击「允许 / 拒绝」，5 分钟未处理将跳过本次操作。",
	})

	select {
	case approved := <-item.done:
		return approved, ""
	case <-time.After(assistantApprovalWaitTTL):
		return false, "审批超时（5 分钟未处理，已按拒绝执行）"
	case <-ctx.Done():
		return false, "会话已结束"
	}
}

// resolve 写回人工决定；返回是否存在该审批（不存在说明已超时/已处理）。
func (b *assistantApprovalBroker) resolve(id uint, user User, approved bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	item := b.pending[id]
	if item == nil || item.User.Name != user.Name || item.User.Space != user.Space || item.User.OrgID != user.OrgID {
		return false
	}
	delete(b.pending, id)
	item.done <- approved
	return true
}

// ResolveApproval 供 handler 调用，写回审批决定。
func (a *Service) ResolveApproval(id uint, user User, approved bool) bool {
	return a.approvals.resolve(id, user, approved)
}

// RequestApproval 登记一条审批并阻塞等待决定（与 k8s 的 approvals.request 同口径）。
func (a *Service) RequestApproval(ctx context.Context, sessionID string, user User, tool, args, reason string, emit func(string, any)) (bool, string) {
	return a.approvals.request(ctx, sessionID, user, tool, args, reason, func(request chatApprovalRequest) {
		emit("approval_request", request)
	})
}

// AssessToolCall 与 k8s 的 opsAssessToolCall 同口径：
// critical 命中红线直接拒绝；high 副作用工具需人工确认；空表示只读放行。
func AssessToolCall(tool string, args map[string]any) (string, string) {
	return assessToolCallWithServers(tool, args, nil)
}

// dangerPatterns 灾难性命令红线，移植自 k8s 运维助手 opsDangerPatterns。
// 与 k8s 的差异：openiter 的内置工具没有 exec_command，但 MCP 工具可能把任意命令
// 透传给远端，因此这里对全部工具参数做扫描，命中即 critical（人工确认也不能放行）。
// 用字符串而非 MustCompile：单条规则写错只让它失效，不能在包初始化时 panic 拖垮平台。
var dangerPatterns = []struct {
	pattern string
	reason  string
}{
	{`(?i)\brm\s+-[a-z]*r[a-z]*f[a-z]*\s+/\s*(\*|$|[;&|])`, "禁止删除根目录（rm -rf /）"},
	{`(?i)\brm\s+-[a-z]*f[a-z]*r[a-z]*\s+/\s*(\*|$|[;&|])`, "禁止删除根目录（rm -rf /）"},
	{`(?i)\bmkfs(\.\w+)?\b`, "禁止格式化磁盘（mkfs）"},
	{`(?i)\bdd\s+if=.*\bof=/dev/(sd|nvme|vd|xvd)`, "禁止直接写块设备（dd of=/dev/...）"},
	{`(?i)>\s*/dev/(sd|nvme|vd|xvd)[a-z0-9]*`, "禁止重定向覆盖块设备"},
	{`(?i)\bshred\b.*\s/dev/`, "禁止擦除块设备（shred）"},
	{`(?i)\bchmod\s+-R\s+777\s+/\s*($|[;&|])`, "禁止递归开放根目录权限"},
	{`(?i)\biptables\s+-F\b`, "禁止清空防火墙规则（iptables -F）"},
	{`(?i)\b(reboot|shutdown\s+-[rh]|poweroff)\b`, "禁止直接重启/关机，请在终端人工执行"},
	{`(?i)\bkill\s+-9\s+-1\b`, "禁止 kill -9 -1（杀掉全部进程）"},
	{`:\s*\(\s*\)\s*\{\s*:\s*\|\s*:&`, "禁止 fork 炸弹"},
}

// assessDangerousCommand 扫描命令文本是否命中红线，返回原因。
func assessDangerousCommand(text string) (bool, string) {
	for _, item := range dangerPatterns {
		if matched, err := regexp.MatchString(item.pattern, text); err == nil && matched {
			return true, item.reason
		}
	}
	return false, ""
}

// assessDangerousArgs 递归扫描工具参数里的每个字符串值。
// 不能直接扫 json.Marshal 的结果：序列化后字符串末尾多一个引号，
// 正则里的 `$` 锚点（rm -rf /$）永远匹配不上，红线会整体失效。
func assessDangerousArgs(args map[string]any) (bool, string) {
	var walk func(value any) (bool, string)
	walk = func(value any) (bool, string) {
		switch typed := value.(type) {
		case string:
			return assessDangerousCommand(typed)
		case []any:
			for _, item := range typed {
				if hit, reason := walk(item); hit {
					return true, reason
				}
			}
		case map[string]any:
			for _, item := range typed {
				if hit, reason := walk(item); hit {
					return true, reason
				}
			}
		}
		return false, ""
	}
	for _, value := range args {
		if hit, reason := walk(value); hit {
			return true, reason
		}
	}
	return false, ""
}

// AssessToolCallWithServers 在知道 MCP 服务器配置时做更精细的风险判定：
// 标记了 SkipApproval 的服务器，其工具按只读处理（红线仍然拦截）。
func AssessToolCallWithServers(tool string, args map[string]any, servers map[string]MCPServer) (string, string) {
	return assessToolCallWithServers(tool, args, servers)
}

func assessToolCallWithServers(tool string, args map[string]any, servers map[string]MCPServer) (string, string) {
	// 红线优先：任何工具的参数值里出现灾难命令都直接拒绝，不进人工审批。
	if hit, reason := assessDangerousArgs(args); hit {
		return "critical", reason
	}
	if strings.HasPrefix(tool, "mcp_") {
		// 工具名形如 mcp_<server>_<tool>，按前缀匹配到服务器配置。
		for _, srv := range servers {
			if !strings.HasPrefix(tool, mcpServerPrefix(srv.Name)) {
				continue
			}
			if srv.SkipApproval {
				return "", ""
			}
			return "high", "调用外部 MCP 工具「" + srv.Name + "」，可能对远端系统产生变更"
		}
		return "high", "调用外部 MCP 工具，可能对远端系统产生变更"
	}
	// 专家咨询只在当前业务线执行只读流水线并产生会话产物，不直接修改项目或看板。
	if tool == "openiter_list_experts" || tool == "openiter_consult_expert" {
		return "", ""
	}
	// 内置写操作工具：需要人工确认。
	switch tool {
	case "openiter_create_work_item":
		return "high", "创建并启动工作项，会改变交付状态"
	case "openiter_start_run":
		return "high", "启动工作项运行"
	case "openiter_decide":
		return "high", "通过或打回审批节点"
	case "openiter_create_issue":
		return "high", "在工作看板创建任务"
	case "openiter_run_orca":
		return "high", "调用本机 Orca 执行所选操作"
	case "openiter_prepare_orca":
		return "high", "可能安装 OpenCode 并写入用户级 MCP/Skills 配置"
	case "openiter_dispatch_issue":
		return "high", "派发任务给已指派的执行器"
	case "openiter_review_issue":
		return "high", "提交评审决定并更新任务状态"
	case "openiter_update_issue":
		return "high", "修改看板任务的标题、描述或执行器"
	case "openiter_move_issue":
		return "high", "改变看板任务的状态"
	case "openiter_comment_issue":
		return "high", "在任务下追加评论，已完成任务会被唤醒并重新派发"
	case "openiter_split_issue":
		return "high", "把任务拆成多个子任务"
	case "openiter_distill_issue":
		return "high", "把任务沉淀为 Playbook 经验"
	case "openiter_save_squad":
		return "high", "新建或修改小队成员与 leader"
	case "openiter_route_issue":
		return "high", "把任务交给小队并自动派发执行"
	case "openiter_save_autopilot":
		return "high", "新建或修改定时任务，到点会自动派发执行"
	case "openiter_save_skill":
		return "high", "写入 Playbook 经验，会影响后续同类任务的提示词"
	case ProjectToolWriteFile, AssistantHostWriteFileTool:
		return "high", "写入目标主机上的文件，会改变代码、配置或文档"
	case ProjectToolPlaywright:
		return "high", "打开所选项目的本机预览，并把截图保存到当前会话"
	case ProjectToolRunScript, AssistantHostExecTool:
		return "high", "执行 shell 命令，会在目标主机产生影响"
	}
	return "", ""
}
