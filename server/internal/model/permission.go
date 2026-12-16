package model

import (
	"time"
)

// PermissionRule 是策略中的一条 allow/deny 规则，对齐 k8s PermissionRule。
type PermissionRule struct {
	ID             string `json:"id"`
	PermissionCode string `json:"permissionCode"`
	Effect         string `json:"effect"` // allow / deny
}

// PermissionPolicy 对齐 k8s PermissionPolicy：按主体（用户/部门）与优先级叠加。
type PermissionPolicy struct {
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	SubjectType  string           `json:"subjectType"` // user / department
	DepartmentID string           `json:"departmentId,omitempty"`
	UserID       string           `json:"userId,omitempty"`
	Priority     int              `json:"priority"`
	Status       string           `json:"status"`
	Remark       string           `json:"remark,omitempty"`
	Rules        []PermissionRule `json:"rules"`
	Created      time.Time        `json:"created"`
	Updated      time.Time        `json:"updated"`
}

func PolicyApplies(policy PermissionPolicy, user User) bool {
	switch policy.SubjectType {
	case "user":
		return policy.UserID != "" && policy.UserID == user.Name
	case "org":
		return policy.DepartmentID != "" && user.OrgID != "" && policy.DepartmentID == user.OrgID
	case "department":
		// 历史口径按空间（Space）匹配；升级后同时接受组织 ID，避免老策略失效。
		return policy.DepartmentID != "" && (policy.DepartmentID == user.Space || (user.OrgID != "" && policy.DepartmentID == user.OrgID))
	}
	return false
}

// permissionCatalog 对齐 k8s 的权限目录：权限码 + 中文名 + 所属模块。
// 前端按 group 渲染分组权限树，后端校验只认 code，二者共用同一份目录。
var permissionCatalog = []Permission{
	{Code: "work:create", Name: "创建工作项", Group: "交付流程"},
	{Code: "work:view", Name: "查看工作项", Group: "交付流程"},
	{Code: "work:retry", Name: "重试失败节点", Group: "交付流程"},
	{Code: "work:approve", Name: "审批工作项", Group: "交付流程"},
	{Code: "work:release", Name: "发布与回滚", Group: "交付流程"},
	{Code: "gate:edit", Name: "编辑闸门策略", Group: "交付流程"},
	{Code: "agent:view", Name: "查看智能体", Group: "智能体与框架"},
	{Code: "agent:use", Name: "使用已发布智能体", Group: "智能体与框架"},
	{Code: "chat:use", Name: "使用 AI 助手对话", Group: "智能体与框架"},
	{Code: "agent:edit", Name: "编辑智能体与 AI 配置", Group: "智能体与框架"},
	{Code: "framework:view", Name: "查看框架", Group: "智能体与框架"},
	{Code: "framework:edit", Name: "编辑框架与配置", Group: "智能体与框架"},
	{Code: "template:edit", Name: "编辑工作流模板", Group: "智能体与框架"},
	{Code: "integration:view", Name: "查看集成", Group: "集成与环境"},
	{Code: "integration:edit", Name: "编辑集成与通知", Group: "集成与环境"},
	{Code: "environment:view", Name: "查看环境", Group: "集成与环境"},
	{Code: "environment:edit", Name: "编辑环境", Group: "集成与环境"},
	{Code: "gateway:view", Name: "查看网关", Group: "集成与环境"},
	{Code: "gateway:edit", Name: "编辑网关", Group: "集成与环境"},
	{Code: "pr:review", Name: "评审草稿 PR / MR", Group: "评审与观测"},
	{Code: "pr:merge", Name: "合并 PR / MR", Group: "评审与观测"},
	{Code: "metrics:view", Name: "查看效能看板", Group: "评审与观测"},
	{Code: "report:view", Name: "查看归档报告", Group: "评审与观测"},
	{Code: "audit:view", Name: "查看审计记录", Group: "安全与权限"},
	{Code: "rbac:user:view", Name: "查看用户", Group: "安全与权限"},
	{Code: "rbac:user:edit", Name: "管理用户", Group: "安全与权限"},
	{Code: "rbac:policy:view", Name: "查看角色与策略", Group: "安全与权限"},
	{Code: "rbac:policy:edit", Name: "管理角色与策略", Group: "安全与权限"},
	{Code: "org:view", Name: "查看组织", Group: "组织与成员"},
	{Code: "org:edit", Name: "管理组织", Group: "组织与成员"},
	{Code: "member:view", Name: "查看成员", Group: "组织与成员"},
	{Code: "member:edit", Name: "管理成员", Group: "组织与成员"},
}

func AllPermissions() []Permission { return append([]Permission(nil), permissionCatalog...) }

// DefaultRolePermissions 是通用角色的默认权限：
// 平台管理员全权；负责人管理租户内一切；管理员少一个租户资料编辑；
// 成员做日常协作；只读成员只能看。
func DefaultRolePermissions() []RolePermission {
	return []RolePermission{
		{Role: "superadmin", Codes: []string{"*"}},
		{Role: "owner", Codes: []string{
			"work:create", "work:view", "work:retry", "work:approve", "work:release", "gate:edit",
			"agent:view", "agent:use", "agent:edit", "framework:view", "framework:edit", "template:edit",
			"integration:view", "integration:edit", "environment:view", "environment:edit",
			"gateway:view", "gateway:edit", "pr:review", "pr:merge",
			"metrics:view", "report:view", "audit:view", "chat:use",
			"org:view", "org:edit", "member:view", "member:edit",
		}},
		{Role: "admin", Codes: []string{
			"work:create", "work:view", "work:retry", "work:approve", "work:release", "gate:edit",
			"agent:view", "agent:use", "agent:edit", "framework:view", "framework:edit", "template:edit",
			"integration:view", "integration:edit", "environment:view", "environment:edit",
			"gateway:view", "gateway:edit", "pr:review", "pr:merge",
			"metrics:view", "report:view", "audit:view", "chat:use",
			"org:view", "member:view", "member:edit",
		}},
		{Role: "member", Codes: []string{
			"work:create", "work:view", "work:retry", "agent:view", "agent:use",
			"framework:view", "integration:view", "pr:review",
			"metrics:view", "report:view", "chat:use", "org:view", "member:view",
		}},
		{Role: "viewer", Codes: []string{
			"work:view", "agent:view", "metrics:view", "report:view", "chat:use", "org:view",
		}},
	}
}
