package handler

import (
	"net/http"
	"slices"
	"sort"
	"strings"
)

// accountList 返回可管理的账号；演示模式没有真实用户目录时，用四层演示身份兜底，
// 否则「组织与成员」页会因为没有候选用户而无法演示加成员。
func (a *Handler) accountList() []User {
	items := a.UserList()
	if len(items) == 0 && a.Demo {
		for _, identity := range demoIdentities {
			items = append(items, identity)
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	}
	return items
}

func (a *Handler) lookupAccount(name string) (User, bool) {
	if user, exists := a.LookupUser(name); exists {
		return user, true
	}
	if a.Demo {
		for _, identity := range demoIdentities {
			if identity.Name == name {
				return identity, true
			}
		}
	}
	return User{}, false
}

// tenantUserView 是「组织与成员」页需要的用户视图：账号本身 + 组织身份 + 生效权限。
type tenantUserView struct {
	Name        string   `json:"name"`
	Role        string   `json:"role"`
	Space       string   `json:"space"`
	Type        string   `json:"type"`
	OrgID       string   `json:"orgId,omitempty"`
	OrgRole     string   `json:"orgRole,omitempty"`
	SystemAdmin bool     `json:"isSystemAdmin,omitempty"`
	Active      bool     `json:"active,omitempty"`
	LastLogin   string   `json:"lastLogin,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	// PermSources 标注每个权限码的来源：identity / role / policy。
	PermSources map[string][]string `json:"permissionSources,omitempty"`
}

// tenantOverview 一次返回组织、成员、用户与类型基线权限，前端只打一个请求即可渲染整页。
func (a *Handler) tenantOverview(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	if !a.HasPermission(user, "org:view") {
		fail(w, 403, "缺少权限：org:view")
		return
	}
	orgs, err := a.ListOrganizations(user)
	if err != nil {
		fail(w, 500, "读取组织失败")
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取数据失败")
		return
	}
	members := make([]OrgMember, 0, len(data.OrgMembers))
	visible := map[string]bool{}
	for _, org := range orgs {
		visible[org.ID] = true
	}
	for _, member := range data.OrgMembers {
		if visible[member.OrgID] {
			members = append(members, member)
		}
	}
	users := make([]tenantUserView, 0)
	for _, item := range a.accountList() {
		resolved := a.ApplyUserProfile(item)
		if !user.IsPlatformAdmin() && resolved.OrgID != user.OrgID {
			continue
		}
		view := tenantUserView{
			Name:        resolved.Name,
			Role:        resolved.Role,
			Space:       resolved.Space,
			Type:        resolved.UserType(),
			OrgID:       resolved.OrgID,
			SystemAdmin: resolved.IsSystemAdmin,
			Active:      resolved.Active,
			LastLogin:   resolved.LastLogin,
			Permissions: a.Permissions.EffectiveCodes(resolved),
			PermSources: a.Permissions.Explain(resolved),
		}
		if member, exists := data.OrgMembers[OrgMemberKey(resolved.OrgID, resolved.Name)]; exists {
			view.OrgRole = member.Role
		}
		users = append(users, view)
	}
	counts, _ := a.TenantGroupCounts(user)
	send(w, 200, map[string]any{
		"organizations": orgs,
		"members":       members,
		"users":         users,
		"types":         UserTypes,
		"typeNames":     UserTypeNames,
		"orgRoles":      OrgRoles,
		"orgRoleNames":  OrgRoleNames,
		"orgTypes":      OrgTypes,
		"orgTypeNames":  OrgTypeNames,
		"counts":        counts,
		"typePerms":     TypePermissionsAll(),
		"scope": map[string]any{
			"type":     user.UserType(),
			"orgId":    user.OrgID,
			"canCross": user.IsPlatformAdmin(),
		},
	})
}

// TypePermissionsAll 返回全部用户类型的基线权限，供前端展示「这一层能做什么」。
func TypePermissionsAll() map[string][]string {
	result := map[string][]string{}
	for _, kind := range UserTypes {
		result[kind] = TypePermissions(kind)
	}
	return result
}

func (a *Handler) listOrganizations(w http.ResponseWriter, r *http.Request) {
	items, err := a.ListOrganizations(actor(r))
	if err != nil {
		fail(w, 500, "读取组织失败")
		return
	}
	send(w, 200, items)
}

func (a *Handler) createOrganization(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "org:edit") {
		return
	}
	var org Organization
	if !read(w, r, &org) {
		return
	}
	if !orgIDAllowed(org.ID) {
		fail(w, 400, "组织 ID 需以 org- 开头")
		return
	}
	created, err := a.CreateOrganization(actor(r), org)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "org.create", created.ID, created.Name, created.ID, r.Context())
	send(w, 200, created)
}

func (a *Handler) updateOrganization(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "org:edit") {
		return
	}
	var org Organization
	if !read(w, r, &org) {
		return
	}
	org.ID = r.PathValue("id")
	updated, err := a.UpdateOrganization(actor(r), org)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "org.update", updated.ID, updated.Name, updated.ID, r.Context())
	send(w, 200, updated)
}

func (a *Handler) deleteOrganization(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "org:edit") {
		return
	}
	id := r.PathValue("id")
	if err := a.DeleteOrganization(actor(r), id); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "org.delete", id, "", id, r.Context())
	send(w, 200, map[string]bool{"ok": true})
}

func (a *Handler) listOrgMembers(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "member:view") {
		return
	}
	items, err := a.ListOrgMembers(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 403, err.Error())
		return
	}
	send(w, 200, items)
}

func (a *Handler) saveOrgMember(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "member:edit") {
		return
	}
	var member OrgMember
	if !read(w, r, &member) {
		return
	}
	member.OrgID = r.PathValue("id")
	member.UserName = r.PathValue("name")
	saved, err := a.UpsertOrgMember(actor(r), member)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	// 成员入组即同步用户档案，登录后自动落到该租户。
	org, orgErr := a.GetOrganization(actor(r), saved.OrgID)
	if target, exists := a.lookupAccount(saved.UserName); exists {
		target.OrgID = saved.OrgID
		// 租户角色与权限角色统一：成员在组织里的角色就是他的权限角色。
		if slices.Contains(Roles, saved.Role) {
			target.Role = saved.Role
		}
		// 只有企业租户才把成员升级为企业身份；平台租户与个人租户保持原类型。
		if orgErr == nil && org.Type == OrgTypeEnterprise && (target.Type == "" || target.Type == UserTypeConsumer) {
			if saved.Role == OrgRoleOwner || saved.Role == OrgRoleAdmin {
				target.Type = UserTypeEnterpriseAdmin
			} else {
				target.Type = UserTypeEnterpriseMember
			}
		}
		if err := a.SaveUser(target); err != nil {
			fail(w, 400, err.Error())
			return
		}
	}
	a.Audit(actor(r).Name, "org.member.save", saved.OrgID, saved.UserName+"="+saved.Role, saved.OrgID, r.Context())
	send(w, 200, saved)
}

func (a *Handler) deleteOrgMember(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "member:edit") {
		return
	}
	orgID, name := r.PathValue("id"), r.PathValue("name")
	if err := a.RemoveOrgMember(actor(r), orgID, name); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "org.member.remove", orgID, name, orgID, r.Context())
	send(w, 200, map[string]bool{"ok": true})
}

// saveUser 调整账号的用户类型与归属组织。类型属于平台级身份，只有平台管理者能改；
// 企业管理员只能把本组织成员在「成员/只读」之间调整。
func (a *Handler) saveUser(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	if !a.requirePermission(w, r, "member:edit") && !user.IsPlatformAdmin() {
		return
	}
	var req struct {
		Type     string `json:"type"`
		OrgID    string `json:"orgId"`
		Role     string `json:"role"`
		Space    string `json:"space"`
		Password string `json:"password"`
		Active   *bool  `json:"active"`
	}
	if !read(w, r, &req) {
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	target, exists := a.lookupAccount(name)
	if !exists {
		fail(w, 404, "用户不存在")
		return
	}
	if !user.IsPlatformAdmin() {
		if req.Type != "" && req.Type != UserTypeEnterpriseMember {
			fail(w, 403, "只有平台管理者可以调整用户类型")
			return
		}
		if req.OrgID != "" && req.OrgID != user.OrgID {
			fail(w, 403, "只能管理本组织成员")
			return
		}
		if target.OrgID != user.OrgID {
			fail(w, 403, "只能管理本组织成员")
			return
		}
		req.OrgID = user.OrgID
	}
	if req.Type != "" {
		target.Type = req.Type
		if req.Type == UserTypePlatformAdmin || req.Type == UserTypeConsumer {
			target.OrgID = ""
		}
	}
	if req.OrgID != "" || req.Type == UserTypeConsumer || req.Type == UserTypePlatformAdmin {
		target.OrgID = req.OrgID
	}
	if req.Role != "" {
		target.Role = req.Role
	}
	if req.Space != "" {
		target.Space = req.Space
	}
	if req.Password != "" {
		target.Password = req.Password
	}
	if req.Active != nil {
		target.Active = *req.Active
	}
	if err := a.SaveUser(target); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if target.OrgID != "" {
		role := OrgRoleMember
		if target.Type == UserTypeEnterpriseAdmin {
			role = OrgRoleAdmin
		}
		if _, err := a.UpsertOrgMember(user, OrgMember{OrgID: target.OrgID, UserName: target.Name, Role: role}); err != nil && !user.IsPlatformAdmin() {
			fail(w, 400, err.Error())
			return
		}
	}
	a.Audit(user.Name, "user.save", target.Name, target.UserType()+"@"+target.OrgID, target.OrgID, r.Context())
	target.Password = ""
	send(w, 200, target)
}

// orgIDAllowed 只做格式预检，真正的唯一性与命名校验在 service 层。
func orgIDAllowed(id string) bool {
	return id == "" || strings.HasPrefix(id, "org-")
}

// createUser 邀请成员：平台内创建账号并直接归属租户。
// 平台管理者可建任意类型；企业管理员只能在自建租户里建企业成员/管理员。
func (a *Handler) createUser(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	if !user.IsPlatformAdmin() && user.UserType() != UserTypeEnterpriseAdmin {
		fail(w, 403, "只有平台管理者或客户管理员可以邀请成员")
		return
	}
	var req NewUserRequest
	if !read(w, r, &req) {
		return
	}
	if !user.IsPlatformAdmin() {
		if req.Type != "" && req.Type != UserTypeEnterpriseMember && req.Type != UserTypeEnterpriseAdmin {
			fail(w, 403, "只能邀请客户成员或客户管理员")
			return
		}
		req.OrgID = user.OrgID
		if req.Type == "" {
			req.Type = UserTypeEnterpriseMember
		}
		if req.Role == "" {
			req.Role = "member"
		}
	}
	if req.Role == "" {
		req.Role = "member"
	}
	created, err := a.CreateLocalUser(req)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if req.OrgID != "" {
		if _, err := a.UpsertOrgMember(user, OrgMember{OrgID: req.OrgID, UserName: created.Name, Role: req.Role}); err != nil {
			// 成员关系失败时回滚账号，避免出现"有账号但不在任何租户"的孤儿。
			_ = a.RemoveLocalUser(created.Name)
			fail(w, 400, err.Error())
			return
		}
	}
	a.Audit(user.Name, "user.invite", created.Name, created.UserType()+"@"+req.OrgID, req.OrgID, r.Context())
	created.Password = ""
	send(w, 200, created)
}

// deleteUser 删除平台内创建的账号；环境变量账号与租户负责人不可删。
func (a *Handler) deleteUser(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	if !user.IsPlatformAdmin() && user.UserType() != UserTypeEnterpriseAdmin {
		fail(w, 403, "只有平台管理者或客户管理员可以移除成员")
		return
	}
	name := r.PathValue("name")
	if name == user.Name {
		fail(w, 400, "不能删除自己的账号")
		return
	}
	if !user.IsPlatformAdmin() {
		target, exists := a.lookupAccount(name)
		if !exists || target.OrgID != user.OrgID {
			fail(w, 403, "只能移除本租户成员")
			return
		}
	}
	if err := a.RemoveLocalUser(name); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(user.Name, "user.remove", name, "", "", r.Context())
	send(w, 200, map[string]bool{"ok": true})
}
