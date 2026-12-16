package service

import (
	"errors"
	"path/filepath"
	"strings"

	"openiter/internal/model"
)

// 会话级执行范围收敛（对齐 k8s 运维助手的 approvals 口径）。
//
// 设计原则，按优先级从高到低：
//  1. 红线不可越：危险命令永远拒绝，任何档位都不放行。
//  2. 只收不放：用户选的档位只能比自身权限更严，不能更宽。
//     放宽到 full_access 需要管理员身份或全局配置已允许，与 ChatApprovalMode 同口径。
//  3. 目录可收敛：选了分组就把读写限制在该项目目录内，越界按档位处理。
//
// 换句话说：前端传什么都不能突破服务端算出来的上限。

// PipelineScope 是一次流水线执行的实际边界，由服务端算好后传给各阶段。
type PipelineScope struct {
	// ApprovalMode 实际生效的审批策略：manual / full_access。
	ApprovalMode string
	// WriteRoot 允许写入的根目录（分组对应的本地项目目录）；空表示未限定。
	WriteRoot string
	// ReadRoot 允许读取的根目录，当前与 WriteRoot 一致。
	ReadRoot string
	// WorkspaceID 生效的分组 ID，便于审计追溯。
	WorkspaceID string
}

// ResolvePipelineScope 把前端请求的档位收敛成服务端认可的实际边界。
//
// 收敛规则：
//   - 请求 manual → 一律 manual（收紧永远允许）
//   - 请求 full_access → 需管理员角色或全局配置已允许，否则降级为 manual
//   - 未指定 → 跟随全局配置，默认 manual
//
// 分组只影响目录边界，不影响审批策略：选了目录也不会因此放宽审批。
func ResolvePipelineScope(req PipelineRequest, data model.Data, workspaces []model.LocalProject) PipelineScope {
	role := req.User.Role
	configured := data.Assistant.ApprovalMode

	scope := PipelineScope{
		ApprovalMode: resolveApprovalMode(req.Permission, configured, role, req.User),
		WorkspaceID:  strings.TrimSpace(req.WorkspaceID),
	}

	// 分组必须命中已登记的项目才生效，避免前端传任意路径把写范围放到全盘。
	if scope.WorkspaceID != "" {
		for _, project := range workspaces {
			if project.ID != scope.WorkspaceID {
				continue
			}
			root := strings.TrimSpace(project.ProjectDir)
			if root != "" {
				scope.WriteRoot = filepath.Clean(root)
				scope.ReadRoot = scope.WriteRoot
			}
			break
		}
		if scope.WriteRoot == "" {
			// 分组不存在或没配目录：清掉 ID，避免下游误以为已限定范围。
			scope.WorkspaceID = ""
		}
	}
	return scope
}

// resolveApprovalMode 与 model.ChatApprovalMode 同口径，额外支持平台管理者。
// 平台管理者等价于全局 full_access，避免超管反而被降级。
func resolveApprovalMode(requested, configured, role string, user model.User) string {
	if user.IsPlatformAdmin() || user.IsSystemAdmin {
		// 超管仍需能主动收紧：显式请求 manual 时尊重请求。
		if requested == "manual" {
			return "manual"
		}
		return "full_access"
	}
	return model.ChatApprovalMode(requested, configured, role)
}

// normalizePermissionLabel 把前端的档位标签映射成统一口径，便于回传与日志。
func normalizePermissionLabel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "full", "full_access":
		return "full"
	default:
		return "sandbox"
	}
}

// localProjectList 把登记表摊平成切片，保持稳定顺序便于测试与审计。
// SelectedChatProject resolves a selected project through the same visibility rules as the project list.
func (a *Service) SelectedChatProject(user model.User, id string) (model.LocalProject, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return model.LocalProject{}, nil
	}
	if !user.IsConsumer() {
		projects, err := a.LocalProjects(user)
		if err != nil {
			return model.LocalProject{}, err
		}
		for _, project := range projects {
			if project.ID == id && project.Reachable {
				return project.LocalProject, nil
			}
		}
	}
	return model.LocalProject{}, errors.New("所选项目不可用，请重新选择项目或清除项目选择")
}

// Prompt 把执行边界写成给模型看的一段约束，追加在阶段提示词末尾。
// 只讲「能做什么 / 不能做什么」，不暴露内部权限码，避免模型据此推测系统结构。
func (s PipelineScope) Prompt() string {
	var b strings.Builder
	if s.WriteRoot != "" {
		b.WriteString("\n【本次执行范围】\n")
		b.WriteString("只允许在 ")
		b.WriteString(s.WriteRoot)
		b.WriteString(" 目录内读写文件；该目录以外的文件一律不要改动。")
	}
	if s.ApprovalMode != "full_access" {
		if b.Len() == 0 {
			b.WriteString("\n【本次执行范围】\n")
		} else {
			b.WriteString("\n")
		}
		b.WriteString("涉及删除、覆盖、批量修改或执行命令的操作，先说明意图并等待确认，不要直接执行。")
	}
	return strings.TrimSpace(b.String())
}

// PathAllowed 判断某个路径是否落在允许的根目录内。
// 用 filepath.Rel 而不是字符串前缀：前缀比较会让 /a/bc 通过 /a/b 的检查。
func PathAllowed(root, target string) bool {
	if root == "" {
		return true // 未限定根目录时不额外拦截，由审批策略兜底
	}
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	// rel 以 .. 开头说明目标在根目录之外。
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
