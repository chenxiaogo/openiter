package handler

import (
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
)

func (a *Handler) requirePermission(w http.ResponseWriter, r *http.Request, code string) bool {
	if !a.HasPermission(actor(r), code) {
		fail(w, 403, "缺少权限："+code)
		return false
	}
	return true
}

// apiPermission 把受管接口映射到权限码，鉴权中间件统一调用（对齐 k8s 的 RequirePermission）。
// 读接口与登录、引导、对话等基础链路不设卡；只拦截会产生副作用的管理/审批接口。
func apiPermission(r *http.Request) string {
	path, method := r.URL.Path, r.Method
	switch {
	case strings.HasPrefix(path, "/api/ai/") && method != http.MethodGet:
		return "agent:edit"
	case strings.HasPrefix(path, "/api/configs/") && method == http.MethodPut:
		return "framework:edit"
	case strings.HasPrefix(path, "/api/workflows/") && method == http.MethodPut:
		return "work:create"
	case strings.HasPrefix(path, "/api/workflow-trial") && method != http.MethodGet:
		return "work:create"
	case strings.HasPrefix(path, "/api/frameworks/") && method == http.MethodPost:
		return "framework:edit"
	case path == "/api/templates" && method == http.MethodPost:
		return "template:edit"
	case strings.HasPrefix(path, "/api/gate-policies/") && method == http.MethodPut:
		return "gate:edit"
	case (strings.HasPrefix(path, "/api/channels/") || strings.HasPrefix(path, "/api/event-rules/") || strings.HasPrefix(path, "/api/mcp-servers/")) && method == http.MethodPut:
		return "integration:edit"
	case path == "/api/runs" && method == http.MethodPost:
		return "work:create"
	case path == "/api/runs/batch" && method == http.MethodPost:
		return "work:approve"
	case strings.HasPrefix(path, "/api/runs/") && method == http.MethodPost:
		switch path[strings.LastIndex(path, "/")+1:] {
		case "approve", "reject":
			return "work:approve"
		case "retry", "rerun":
			return "work:retry"
		}
	case strings.HasPrefix(path, "/api/draft-prs/") && method == http.MethodPost:
		return "pr:review"
	case path == "/api/roles" && method == http.MethodGet:
		return "rbac:policy:view"
	case strings.HasPrefix(path, "/api/roles") && method != http.MethodGet:
		return "rbac:policy:edit"
	case strings.HasPrefix(path, "/api/policies") && method != http.MethodGet:
		return "rbac:policy:edit"
	case strings.HasPrefix(path, "/api/permissions/") && method == http.MethodPut:
		return "rbac:policy:edit"
	case path == "/api/tenants/overview" && method == http.MethodGet:
		return "org:view"
	case strings.HasPrefix(path, "/api/organizations") && method == http.MethodGet:
		return "org:view"
	case strings.HasPrefix(path, "/api/organizations") && method == http.MethodDelete:
		return "org:edit"
	case strings.HasPrefix(path, "/api/organizations") && strings.Contains(path, "/members") && method != http.MethodGet:
		return "member:edit"
	case strings.HasPrefix(path, "/api/organizations") && method != http.MethodGet:
		return "org:edit"
	case strings.HasPrefix(path, "/api/invites") && method == http.MethodDelete:
		return "member:edit"
	case strings.HasPrefix(path, "/api/organizations") && strings.Contains(path, "/invites") && method != http.MethodGet:
		return "member:edit"
	case strings.HasPrefix(path, "/api/users") && (method == http.MethodPut || method == http.MethodPost || method == http.MethodDelete):
		return "member:edit"
	}
	return ""
}

func (a *Handler) effectivePermissions(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	send(w, 200, map[string]any{"codes": a.Permissions.EffectiveCodes(user), "user": user})
}

func (a *Handler) listPolicies(w http.ResponseWriter, r *http.Request) {
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取策略失败")
		return
	}
	items := make([]PermissionPolicy, 0, len(data.Policies))
	for _, item := range data.Policies {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Priority != items[j].Priority {
			return items[i].Priority < items[j].Priority
		}
		return items[i].ID < items[j].ID
	})
	send(w, 200, items)
}

func (a *Handler) savePolicy(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "rbac:policy:edit") {
		return
	}
	var policy PermissionPolicy
	if !read(w, r, &policy) {
		return
	}
	if policy.ID == "" || policy.ID != r.PathValue("id") || strings.TrimSpace(policy.Name) == "" {
		fail(w, 400, "策略信息无效")
		return
	}
	if !slices.Contains([]string{"user", "org", "department"}, policy.SubjectType) {
		fail(w, 400, "策略主体无效")
		return
	}
	if policy.SubjectType == "user" && policy.UserID == "" {
		fail(w, 400, "请选择用户")
		return
	}
	if policy.SubjectType == "org" && policy.DepartmentID == "" {
		fail(w, 400, "请选择组织")
		return
	}
	if policy.SubjectType == "department" && policy.DepartmentID == "" {
		fail(w, 400, "请选择部门")
		return
	}
	if policy.Status == "" {
		policy.Status = "available"
	}
	valid := map[string]bool{}
	for _, permission := range AllPermissions() {
		valid[permission.Code] = true
	}
	for i := range policy.Rules {
		if policy.Rules[i].ID == "" {
			policy.Rules[i].ID = id()
		}
		if !valid[policy.Rules[i].PermissionCode] {
			fail(w, 400, "未知权限码："+policy.Rules[i].PermissionCode)
			return
		}
		if !slices.Contains([]string{"allow", "deny"}, policy.Rules[i].Effect) {
			fail(w, 400, "规则效果无效")
			return
		}
	}
	policy.Updated = time.Now().UTC()
	err := a.Update(func(d *Data) error {
		if policy.Created.IsZero() {
			policy.Created = time.Now().UTC()
		}
		if _, exists := d.Policies[policy.ID]; !exists && d.Policies == nil {
			d.Policies = map[string]PermissionPolicy{}
		}
		d.Policies[policy.ID] = policy
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Permissions.ClearCache()
	a.Audit(actor(r).Name, "policy.save", policy.ID, policy.Name, "", r.Context())
	send(w, 200, policy)
}

func (a *Handler) deletePolicy(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "rbac:policy:edit") {
		return
	}
	key := r.PathValue("id")
	err := a.Update(func(d *Data) error {
		if _, exists := d.Policies[key]; !exists {
			return errors.New("策略不存在")
		}
		delete(d.Policies, key)
		return nil
	})
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	a.Permissions.ClearCache()
	a.Audit(actor(r).Name, "policy.delete", key, "", "", r.Context())
	send(w, 200, map[string]bool{"ok": true})
}

// listUsers 返回可见账号：平台管理者看全部，其余只看本组织成员；
// 权限上同时接受 rbac:user:view（历史岗位）与 member:view（企业成员）。
func (a *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	if !a.HasPermission(user, "rbac:user:view") && !a.HasPermission(user, "member:view") {
		fail(w, 403, "缺少权限：member:view")
		return
	}
	items := make([]User, 0)
	for _, item := range a.accountList() {
		resolved := a.ApplyUserProfile(item)
		if !user.IsPlatformAdmin() && resolved.OrgID != user.OrgID {
			continue
		}
		resolved.Password = ""
		items = append(items, resolved)
	}
	send(w, 200, items)
}

func (a *Handler) listPermissions(w http.ResponseWriter, r *http.Request) {
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取权限失败")
		return
	}
	send(w, 200, map[string]any{"permissions": data.Permissions, "rolePerms": data.RolePerms})
}

func (a *Handler) saveRolePermissions(w http.ResponseWriter, r *http.Request) {
	if !actor(r).IsPlatformAdmin() {
		fail(w, 403, "只有平台管理者才能修改角色权限")
		return
	}
	var req struct {
		Role  string   `json:"role"`
		Codes []string `json:"codes"`
	}
	if !read(w, r, &req) {
		return
	}
	valid := map[string]bool{}
	for _, permission := range AllPermissions() {
		valid[permission.Code] = true
	}
	for _, code := range req.Codes {
		if !valid[code] && code != "*" {
			fail(w, 400, "未知权限码："+code)
			return
		}
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取角色失败")
		return
	}
	if _, exists := data.Roles[req.Role]; !exists {
		fail(w, 400, "未知角色")
		return
	}
	_ = a.Update(func(d *Data) error {
		d.RolePerms[req.Role] = RolePermission{Role: req.Role, Codes: req.Codes}
		return nil
	})
	if a.Permissions != nil {
		a.Permissions.ClearCache()
	}
	a.Audit(actor(r).Name, "rbac.save", req.Role, "", "", r.Context())
	send(w, 200, RolePermission{Role: req.Role, Codes: req.Codes})
}
