package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"
)

// roleView 是角色列表项：目录信息 + 生效权限 + 使用人数，前端一屏可渲染。
type roleView struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Builtin     bool     `json:"builtin,omitempty"`
	Codes       []string `json:"codes"`
	Members     int      `json:"members"`
	Created     string   `json:"created,omitempty"`
}

func (a *Handler) roleMembers() (map[string]int, error) {
	counts := map[string]int{}
	for _, item := range a.accountList() {
		resolved := a.ApplyUserProfile(item)
		if resolved.Role != "" {
			counts[resolved.Role]++
		}
	}
	return counts, nil
}

// listRoles 返回角色目录：内置岗位 + 自定义角色，附权限清单与使用人数。
func (a *Handler) listRoles(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	if !a.HasPermission(user, "rbac:policy:view") {
		fail(w, 403, "缺少权限：rbac:policy:view")
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取角色失败")
		return
	}
	counts, err := a.roleMembers()
	if err != nil {
		fail(w, 500, "统计成员失败")
		return
	}
	items := make([]roleView, 0, len(data.Roles))
	for _, role := range SortedRoles(data.Roles) {
		codes := data.RolePerms[role.ID].Codes
		if codes == nil {
			codes = []string{}
		}
		view := roleView{
			ID: role.ID, Name: role.Name, Description: role.Description, Builtin: role.Builtin,
			Codes: codes, Members: counts[role.ID],
		}
		if !role.Created.IsZero() {
			view.Created = role.Created.Format(time.RFC3339)
		}
		items = append(items, view)
	}
	send(w, 200, items)
}

// createRole 新建自定义角色。角色 ID 由系统生成，名称需唯一。
func (a *Handler) createRole(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "rbac:policy:edit") {
		return
	}
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !read(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		fail(w, 400, "请填写角色名称")
		return
	}
	if len([]rune(name)) > 24 {
		fail(w, 400, "角色名称不能超过 24 个字")
		return
	}
	role := RoleDef{ID: "role-" + id(), Name: name, Description: strings.TrimSpace(req.Description), Created: time.Now().UTC()}
	err := a.Update(func(d *Data) error {
		NormalizeRoles(d)
		for _, existing := range d.Roles {
			if existing.Name == name {
				return errors.New("同名角色已存在")
			}
		}
		d.Roles[role.ID] = role
		d.RolePerms[role.ID] = RolePermission{Role: role.ID, Codes: []string{}}
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "role.create", role.ID, role.Name, "", r.Context())
	send(w, 200, roleView{ID: role.ID, Name: role.Name, Description: role.Description, Codes: []string{}, Created: role.Created.Format(time.RFC3339)})
}

// updateRole 修改角色名称与说明；内置角色只允许改说明，避免影响已有账号认知。
func (a *Handler) updateRole(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "rbac:policy:edit") {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !read(w, r, &req) {
		return
	}
	var result RoleDef
	err := a.Update(func(d *Data) error {
		NormalizeRoles(d)
		role, exists := d.Roles[id]
		if !exists {
			return errors.New("角色不存在")
		}
		name := strings.TrimSpace(req.Name)
		if name != "" && !role.Builtin {
			for otherID, other := range d.Roles {
				if otherID != id && other.Name == name {
					return errors.New("同名角色已存在")
				}
			}
			role.Name = name
		}
		role.Description = strings.TrimSpace(req.Description)
		d.Roles[id] = role
		result = role
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "role.update", id, result.Name, "", r.Context())
	send(w, 200, result)
}

// deleteRole 删除自定义角色：内置角色与仍有成员使用的角色不允许删除。
func (a *Handler) deleteRole(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "rbac:policy:edit") {
		return
	}
	id := r.PathValue("id")
	counts, err := a.roleMembers()
	if err != nil {
		fail(w, 500, "统计成员失败")
		return
	}
	if counts[id] > 0 {
		fail(w, 400, "仍有 "+ItoaLocal(counts[id])+" 位成员使用该角色，请先调整成员角色")
		return
	}
	err = a.Update(func(d *Data) error {
		NormalizeRoles(d)
		role, exists := d.Roles[id]
		if !exists {
			return errors.New("角色不存在")
		}
		if role.Builtin {
			return errors.New("内置角色不能删除")
		}
		delete(d.Roles, id)
		delete(d.RolePerms, id)
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "role.delete", id, "", "", r.Context())
	send(w, 200, map[string]bool{"ok": true})
}
