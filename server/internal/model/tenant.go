package model

import (
	"strings"
	"time"
)

// 用户类型是权限的第一层边界：平台管理者看全域，企业管理员/成员只能看本企业，
// C 端用户只能访问对外发布的 Agent。
const (
	UserTypePlatformAdmin    = "platform_admin"
	UserTypeEnterpriseAdmin  = "enterprise_admin"
	UserTypeEnterpriseMember = "enterprise_member"
	UserTypeConsumer         = "consumer"
)

var UserTypes = []string{
	UserTypePlatformAdmin,
	UserTypeEnterpriseAdmin,
	UserTypeEnterpriseMember,
	UserTypeConsumer,
}

var UserTypeNames = map[string]string{
	UserTypePlatformAdmin:    "平台管理者",
	UserTypeEnterpriseAdmin:  "客户管理员",
	UserTypeEnterpriseMember: "客户成员",
	UserTypeConsumer:         "C 端用户",
}

// 租户类型：平台自营、企业客户、C 端个人。三者在同一层，但可见性不同：
// 平台租户只有平台管理者能看到，个人租户只在 C 端自己的视角出现。
const (
	OrgTypePlatform   = "platform"
	OrgTypeEnterprise = "enterprise"
	OrgTypePersonal   = "personal"
)

var OrgTypes = []string{OrgTypePlatform, OrgTypeEnterprise, OrgTypePersonal}

var OrgTypeNames = map[string]string{
	OrgTypePlatform:   "平台租户",
	OrgTypeEnterprise: "客户租户",
	OrgTypePersonal:   "个人租户",
}

// 组织内角色，独立于岗位角色（lead/developer…），决定能不能管成员与配置。
const (
	OrgRoleOwner  = "owner"
	OrgRoleAdmin  = "admin"
	OrgRoleMember = "member"
	OrgRoleViewer = "viewer"
)

var OrgRoles = []string{OrgRoleOwner, OrgRoleAdmin, OrgRoleMember, OrgRoleViewer}

// OrgRoleNames 与 RoleNames 保持一致：租户内角色就是权限角色，不再维护两套名词。
var OrgRoleNames = map[string]string{
	OrgRoleOwner:  "负责人",
	OrgRoleAdmin:  "管理员",
	OrgRoleMember: "成员",
	OrgRoleViewer: "只读成员",
}

// Organization 是租户容器：Agent、业务线、运行记录、会话都挂在组织下。
type Organization struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Code        string    `json:"code,omitempty"`
	Type        string    `json:"type"`
	Status      string    `json:"status"`
	Owner       string    `json:"owner,omitempty"`
	Description string    `json:"description,omitempty"`
	Created     time.Time `json:"created"`
}

func NewOrganization(id, name, kind, owner string) Organization {
	if kind != OrgTypePersonal && kind != OrgTypePlatform {
		kind = OrgTypeEnterprise
	}
	return Organization{
		ID:      id,
		Name:    strings.TrimSpace(name),
		Type:    kind,
		Status:  "active",
		Owner:   owner,
		Created: time.Now().UTC(),
	}
}

// OrgMember 记录「谁属于哪个组织、在组织里是什么角色」，一人可属多个组织。
type OrgMember struct {
	OrgID    string    `json:"orgId"`
	UserName string    `json:"userName"`
	Role     string    `json:"role"`
	Status   string    `json:"status"`
	Joined   time.Time `json:"joined"`
}

func OrgMemberKey(orgID, userName string) string { return orgID + "|" + userName }

// UserType 返回归一化后的用户类型；空串表示尚未纳入类型体系的历史账号，
// 这类账号继续按岗位角色（Role）鉴权，保证既有数据与测试不受影响。
func (u User) UserType() string {
	switch u.Type {
	case UserTypePlatformAdmin, UserTypeEnterpriseAdmin, UserTypeEnterpriseMember, UserTypeConsumer:
		return u.Type
	}
	if u.IsSystemAdmin || u.Role == "admin" {
		return UserTypePlatformAdmin
	}
	if u.OrgID != "" {
		return UserTypeEnterpriseMember
	}
	return ""
}

func (u User) IsPlatformAdmin() bool { return u.UserType() == UserTypePlatformAdmin }

func (u User) IsConsumer() bool { return u.UserType() == UserTypeConsumer }

func (u User) IsEnterpriseUser() bool {
	kind := u.UserType()
	return kind == UserTypeEnterpriseAdmin || kind == UserTypeEnterpriseMember
}

// InOrg 判断用户能否看到某个组织的数据。平台管理者跨组织；其余只能看本组织。
// 组织 ID 为空表示历史数据，历史账号（OrgID 也为空）仍然可见。
func (u User) InOrg(orgID string) bool {
	if u.IsPlatformAdmin() {
		return true
	}
	return u.OrgID == orgID
}

// SeesOrg 判断某租户是否出现在用户的组织视图里。
// 平台租户只对平台管理者可见；个人租户只在 C 端自己的视角出现；企业用户只看本企业。
func (u User) SeesOrg(org Organization) bool {
	if u.IsPlatformAdmin() {
		return true
	}
	switch org.Type {
	case OrgTypePlatform:
		return false
	case OrgTypePersonal:
		return u.IsConsumer() && u.OrgID == org.ID
	default:
		return u.IsEnterpriseUser() && u.OrgID != "" && u.OrgID == org.ID
	}
}

// CanAdminOrg 判断能否管理该租户（成员、业务线、配额）。
// 平台管理者全权；企业管理员只能管自己的企业租户，不能碰平台租户与个人租户。
func (u User) CanAdminOrg(org Organization) bool {
	if u.IsPlatformAdmin() {
		return true
	}
	if u.UserType() != UserTypeEnterpriseAdmin {
		return false
	}
	return org.Type == OrgTypeEnterprise && org.ID != "" && org.ID == u.OrgID
}

// CanSeeResource 判断用户能否看到某条租户资源（Agent、业务线、运行记录、会话）。
// 规则：平台管理者跨租户；OrgID 为空的资源视为平台预置/历史数据，登录用户均可读；
// 其余必须与用户所属组织一致。C 端用户另由 CanSeeConsumerResource 收紧到「已发布 + 公开」。
func (u User) CanSeeResource(orgID string) bool {
	if u.IsPlatformAdmin() {
		return true
	}
	if u.IsConsumer() {
		return false
	}
	if orgID == "" {
		return true
	}
	return u.OrgID != "" && orgID == u.OrgID
}

// CanSeeConsumerResource 是 C 端用户对 Agent 的可见性：必须已发布且可见性为 public。
func CanSeeConsumerResource(config Config) bool {
	return config.Kind == "agent" && config.Version > 0 && config.Visibility == "public"
}

// CanManageOrg 判断用户能否管理某个组织（成员、业务线、Agent 等）。
func (u User) CanManageOrg(orgID string) bool {
	if u.IsPlatformAdmin() {
		return true
	}
	return u.OrgID != "" && u.OrgID == orgID && u.UserType() == UserTypeEnterpriseAdmin
}

// DefaultTypePermissions 是用户类型基线权限；企业管理员可在此基础上叠加岗位角色，
// C 端用户只有对话与使用已发布 Agent 的能力。
func DefaultTypePermissions() map[string][]string {
	return map[string][]string{
		UserTypePlatformAdmin: {"*"},
		UserTypeEnterpriseAdmin: {
			"work:create", "work:view", "work:retry", "work:approve", "work:release",
			"gate:edit", "agent:view", "agent:edit", "agent:use",
			"framework:view", "framework:edit", "template:edit",
			"integration:view", "integration:edit", "environment:view", "environment:edit",
			"gateway:view", "gateway:edit", "pr:review", "pr:merge",
			"metrics:view", "report:view", "audit:view", "chat:use",
			"org:view", "org:edit", "member:view", "member:edit",
		},
		UserTypeEnterpriseMember: {
			"work:create", "work:view", "agent:view", "agent:use",
			"framework:view", "integration:view", "pr:review",
			"metrics:view", "report:view", "chat:use",
			"org:view", "member:view",
		},
		UserTypeConsumer: {"agent:view", "agent:use", "chat:use"},
	}
}

// TypePermissions 返回某个用户类型的基线权限，未登记的类型返回 nil。
func TypePermissions(kind string) []string {
	return DefaultTypePermissions()[kind]
}

// NormalizeOrganizations 幂等修正组织与成员数据：补齐类型/状态，保证组织负责人一定是成员。
func NormalizeOrganizations(d *Data) {
	if d.Organizations == nil {
		d.Organizations = map[string]Organization{}
	}
	if d.OrgMembers == nil {
		d.OrgMembers = map[string]OrgMember{}
	}
	for id, org := range d.Organizations {
		if org.ID == "" {
			org.ID = id
		}
		if org.Name == "" {
			org.Name = id
		}
		if org.Type != OrgTypePersonal && org.Type != OrgTypePlatform {
			org.Type = OrgTypeEnterprise
		}
		if org.Status == "" {
			org.Status = "active"
		}
		d.Organizations[id] = org
		if org.Owner == "" {
			continue
		}
		key := OrgMemberKey(org.ID, org.Owner)
		member, exists := d.OrgMembers[key]
		if !exists {
			member = OrgMember{OrgID: org.ID, UserName: org.Owner, Joined: time.Now().UTC()}
		}
		member.Role = OrgRoleOwner
		if member.Status == "" {
			member.Status = "active"
		}
		d.OrgMembers[key] = member
	}
	for key, member := range d.OrgMembers {
		if member.OrgID == "" || member.UserName == "" {
			delete(d.OrgMembers, key)
			continue
		}
		if member.Role != OrgRoleOwner && member.Role != OrgRoleAdmin && member.Role != OrgRoleMember && member.Role != OrgRoleViewer {
			member.Role = OrgRoleMember
		}
		if member.Status == "" {
			member.Status = "active"
		}
		if member.Joined.IsZero() {
			member.Joined = time.Now().UTC()
		}
		d.OrgMembers[key] = member
	}
	ensurePlatformTenant(d)
}

// ensurePlatformTenant 保证平台租户唯一：历史库里平台团队被标成 enterprise，
// 这里幂等迁移为 platform；若完全缺失则补一个，避免"平台侧"没有落点。
func ensurePlatformTenant(d *Data) {
	var current *Organization
	for id, org := range d.Organizations {
		if org.Type != OrgTypePlatform {
			continue
		}
		if current == nil || org.Created.Before(current.Created) {
			copied := org
			copied.ID = id
			current = &copied
		}
	}
	if current != nil {
		// 只保留最早的一个平台租户，其余降级为企业租户，避免出现多个"平台全域"。
		for id, org := range d.Organizations {
			if org.Type == OrgTypePlatform && id != current.ID {
				org.Type = OrgTypeEnterprise
				d.Organizations[id] = org
			}
		}
		return
	}
	if org, exists := d.Organizations["org-openiter"]; exists {
		org.Type = OrgTypePlatform
		d.Organizations["org-openiter"] = org
		return
	}
	id := "org-platform"
	now := time.Now().UTC()
	d.Organizations[id] = Organization{ID: id, Name: "OpenIter 平台团队", Code: "openiter", Type: OrgTypePlatform, Status: "active", Description: "平台管理者与运营团队所在租户", Created: now}
}

// SeedOrganizations 给空库补三个可直接演示的租户（平台自营 + 一家企业 + C 端个人）。
func SeedOrganizations() (map[string]Organization, map[string]OrgMember) {
	now := time.Now().UTC()
	orgs := map[string]Organization{
		"org-openiter": {ID: "org-openiter", Name: "OpenIter 平台团队", Code: "openiter", Type: OrgTypePlatform, Status: "active", Owner: "admin", Description: "平台管理者与运营团队所在租户", Created: now},
		"org-xinghe":   {ID: "org-xinghe", Name: "星河科技", Code: "xinghe", Type: OrgTypeEnterprise, Status: "active", Owner: "orgadmin", Description: "示例企业客户：拥有独立的 Agent、业务线与运行记录", Created: now},
		"org-consumer": {ID: "org-consumer", Name: "C 端个人空间", Code: "consumer", Type: OrgTypePersonal, Status: "active", Owner: "", Description: "C 端用户的自助空间，只能访问对外发布的 Agent", Created: now},
	}
	members := map[string]OrgMember{
		OrgMemberKey("org-xinghe", "orgadmin"):  {OrgID: "org-xinghe", UserName: "orgadmin", Role: OrgRoleOwner, Status: "active", Joined: now},
		OrgMemberKey("org-xinghe", "orgmember"): {OrgID: "org-xinghe", UserName: "orgmember", Role: OrgRoleMember, Status: "active", Joined: now},
	}
	return orgs, members
}
