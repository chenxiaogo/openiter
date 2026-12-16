package model

import (
	"slices"
	"sort"
	"strings"
	"time"
)

// RoleNames 是内置岗位角色的展示名；自定义角色把自己的名字存在 RoleDef 里。
var RoleNames = map[string]string{
	"superadmin": "平台管理员",
	"owner":      "负责人",
	"admin":      "管理员",
	"member":     "成员",
	"viewer":     "只读成员",
}

// LegacyRoleMap 把历史研发岗位角色映射到通用角色，保证老账号与老数据平滑升级。
// 说明：历史 admin 保留为 admin（其平台级身份由用户类型推断），避免与新「管理员」冲突。
var LegacyRoleMap = map[string]string{
	"lead":      "admin",
	"product":   "member",
	"developer": "member",
	"qa":        "member",
	"ops":       "member",
}

// NormalizeRole 把旧岗位角色映射为通用角色；未知角色返回空串。
func NormalizeRole(role string) string {
	role = strings.TrimSpace(role)
	if mapped, exists := LegacyRoleMap[role]; exists {
		return mapped
	}
	for _, item := range Roles {
		if item == role {
			return role
		}
	}
	return ""
}

// RoleDef 是角色目录项：内置角色不可删除，自定义角色可增删改名。
type RoleDef struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Builtin     bool      `json:"builtin,omitempty"`
	Created     time.Time `json:"created"`
}

// DefaultRoles 返回内置岗位角色目录。
func DefaultRoles() map[string]RoleDef {
	roles := make(map[string]RoleDef, len(Roles))
	for _, id := range Roles {
		roles[id] = RoleDef{ID: id, Name: RoleNames[id], Builtin: true}
	}
	return roles
}

// SortedRoles 按「内置在前、名称升序」返回角色，供接口与前端稳定渲染。
func SortedRoles(roles map[string]RoleDef) []RoleDef {
	items := make([]RoleDef, 0, len(roles))
	for _, role := range roles {
		items = append(items, role)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Builtin != items[j].Builtin {
			return items[i].Builtin
		}
		return items[i].Name < items[j].Name
	})
	return items
}

// NormalizeRoles 幂等补齐角色目录与角色权限：内置角色始终存在，缺失的权限表补默认值。
func NormalizeRoles(d *Data) {
	if d.Roles == nil {
		d.Roles = map[string]RoleDef{}
	}
	if d.RolePerms == nil {
		d.RolePerms = map[string]RolePermission{}
	}
	for id, defaults := range DefaultRoles() {
		role, exists := d.Roles[id]
		if !exists {
			role = defaults
		}
		role.ID = id
		role.Builtin = true
		if role.Name == "" {
			role.Name = defaults.Name
		}
		if role.Created.IsZero() {
			role.Created = time.Now().UTC()
		}
		d.Roles[id] = role
	}
	for id, role := range d.Roles {
		if role.ID == "" {
			role.ID = id
		}
		if role.Name == "" {
			role.Name = id
		}
		if role.Created.IsZero() {
			role.Created = time.Now().UTC()
		}
		d.Roles[id] = role
	}
	// 清理历史内置角色（研发岗位已由通用角色替代）：只删无人使用的旧内置项，
	// 自定义角色与仍被账号引用的角色一律保留。
	for id, role := range d.Roles {
		if !role.Builtin || slices.Contains(Roles, id) {
			continue
		}
		if roleInUse(d, id) {
			continue
		}
		delete(d.Roles, id)
		delete(d.RolePerms, id)
	}
	// 历史账号档案里的研发岗位角色一次性映射为通用角色（幂等：新角色不在映射表里）。
	for name, profile := range d.UserProfiles {
		if mapped := NormalizeRole(profile.Role); mapped != "" && mapped != profile.Role {
			profile.Role = mapped
			d.UserProfiles[name] = profile
		}
	}
	// 内置角色权限：缺失时补默认清单；历史遗留的通配符（旧 admin=*）收敛为新默认，
	// 否则「管理员」会等价于平台管理员，与通用角色的语义不符。
	defaultsByRole := map[string]RolePermission{}
	for _, item := range DefaultRolePermissions() {
		defaultsByRole[item.Role] = item
	}
	for id, defaults := range defaultsByRole {
		current, exists := d.RolePerms[id]
		if !exists {
			d.RolePerms[id] = defaults
			continue
		}
		if slices.Contains(current.Codes, "*") && !slices.Contains(defaults.Codes, "*") {
			d.RolePerms[id] = defaults
		}
	}
	for id := range d.Roles {
		if _, exists := d.RolePerms[id]; !exists {
			d.RolePerms[id] = RolePermission{Role: id, Codes: []string{}}
		}
	}
}

// roleInUse 判断是否还有账号引用该角色（账号档案是唯一持久化的角色来源）。
func roleInUse(d *Data, id string) bool {
	for _, profile := range d.UserProfiles {
		if profile.Role == id {
			return true
		}
	}
	return false
}
