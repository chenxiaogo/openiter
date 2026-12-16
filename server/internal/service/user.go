package service

import (
	"crypto/subtle"
	"errors"
	"strings"
)

// NewUserRequest 是「邀请成员」的入参：创建账号并直接归属到租户。
type NewUserRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Role     string `json:"role"`
	Type     string `json:"type"`
	OrgID    string `json:"orgId"`
	Space    string `json:"space"`
}

// mergeLocalUsers 把平台内创建的账号并入运行期用户表。
// 环境变量账号优先（运维配置为准），同名本地账号忽略。
func (s *Service) mergeLocalUsers() {
	data, err := s.SnapshotData()
	if err != nil {
		return
	}
	s.usersMu.Lock()
	defer s.usersMu.Unlock()
	next := make(map[string]User, len(s.Users)+len(data.LocalUsers))
	for name, user := range s.Users {
		next[name] = user
	}
	for name, local := range data.LocalUsers {
		if _, exists := next[name]; exists {
			continue
		}
		next[name] = local.ToUser()
	}
	s.Users = next
}

// VerifyPassword 统一密码校验：环境变量账号比对明文，本地账号比对加盐哈希。
func (s *Service) VerifyPassword(name, password string) bool {
	user, exists := s.LookupUser(name)
	if !exists {
		return false
	}
	if user.Password != "" {
		return subtle.ConstantTimeCompare([]byte(user.Password), []byte(password)) == 1
	}
	data, err := s.SnapshotData()
	if err != nil {
		return false
	}
	local, ok := data.LocalUsers[name]
	if !ok {
		return false
	}
	return local.Verify(password)
}

// ChangePassword 修改账号密码，返回是否已持久化：
//   - 平台内创建的账号：重写加盐哈希，重启后仍然有效；
//   - 部署配置账号（OPENITER_USERS）：只能覆盖运行期明文密码，重启服务后回到部署配置值。
func (s *Service) ChangePassword(name, oldPassword, newPassword string) (bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return false, errors.New("请先登录")
	}
	if len([]rune(newPassword)) < 6 {
		return false, errors.New("新密码至少 6 位")
	}
	if newPassword == oldPassword {
		return false, errors.New("新密码不能与当前密码相同")
	}
	if !s.VerifyPassword(name, oldPassword) {
		return false, errors.New("当前密码不正确")
	}
	data, err := s.SnapshotData()
	if err != nil {
		return false, err
	}
	local, ok := data.LocalUsers[name]
	if !ok {
		user, exists := s.LookupUser(name)
		if !exists || user.Password == "" {
			return false, errors.New("该账号不支持自助改密")
		}
		// 环境变量账号无法写回部署配置，只在本次运行期覆盖明文密码。
		s.usersMu.Lock()
		next := make(map[string]User, len(s.Users))
		for key, item := range s.Users {
			if key == name {
				item.Password = newPassword
			}
			next[key] = item
		}
		s.Users = next
		s.usersMu.Unlock()
		return false, nil
	}
	fresh := NewLocalUser(name, newPassword, local.Role, local.Type, local.OrgID, local.Space)
	fresh.Created = local.Created
	fresh.Active = local.Active
	if err := s.Update(func(d *Data) error {
		if _, exists := d.LocalUsers[name]; !exists {
			return errors.New("账号不存在")
		}
		d.LocalUsers[name] = fresh
		return nil
	}); err != nil {
		return false, err
	}
	// 运行期用户表可能残留明文密码（管理端改密时写入），清空后校验统一回落到本地哈希。
	s.usersMu.Lock()
	next := make(map[string]User, len(s.Users))
	for key, user := range s.Users {
		if key == name {
			user.Password = ""
		}
		next[key] = user
	}
	s.Users = next
	s.usersMu.Unlock()
	return true, nil
}

// CreateLocalUser 创建平台账号：密码只存哈希，同时写入档案与角色。
func (s *Service) CreateLocalUser(req NewUserRequest) (User, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return User{}, errors.New("请填写用户名")
	}
	if len([]rune(name)) > 32 {
		return User{}, errors.New("用户名不能超过 32 个字符")
	}
	if strings.ContainsAny(name, " \t\r\n:/|@") {
		return User{}, errors.New("用户名不能包含空格或 : / | @ 等字符")
	}
	if len(req.Password) < 6 {
		return User{}, errors.New("初始密码至少 6 位")
	}
	if _, exists := s.LookupUser(name); exists {
		return User{}, errors.New("该账号已存在")
	}
	role := NormalizeRole(req.Role)
	if role == "" {
		role = "member"
	}
	kind := strings.TrimSpace(req.Type)
	if kind != "" && !contains(UserTypes, kind) {
		return User{}, errors.New("未知用户类型")
	}
	space := strings.TrimSpace(req.Space)
	if space == "" {
		if org, err := s.GetOrganization(User{Name: "system", Type: UserTypePlatformAdmin}, req.OrgID); err == nil {
			space = org.Name
		}
	}
	if space == "" {
		space = "默认空间"
	}
	local := NewLocalUser(name, req.Password, role, kind, strings.TrimSpace(req.OrgID), space)
	err := s.Update(func(d *Data) error {
		if _, exists := d.LocalUsers[name]; exists {
			return errors.New("该账号已存在")
		}
		d.LocalUsers[name] = local
		d.UserProfiles[name] = User{Name: name, Role: role, Type: kind, OrgID: local.OrgID, Space: space, Active: true}
		return nil
	})
	if err != nil {
		return User{}, err
	}
	s.usersMu.Lock()
	next := make(map[string]User, len(s.Users)+1)
	for key, user := range s.Users {
		next[key] = user
	}
	next[name] = local.ToUser()
	s.Users = next
	s.usersMu.Unlock()
	s.profileCache.Delete(name)
	s.Permissions.ClearCache()
	return local.ToUser(), nil
}

// RemoveLocalUser 删除本地账号（环境变量账号不可通过接口删除）。
func (s *Service) RemoveLocalUser(name string) error {
	data, err := s.SnapshotData()
	if err != nil {
		return err
	}
	if _, exists := data.LocalUsers[name]; !exists {
		return errors.New("只能删除平台内创建的账号")
	}
	for _, member := range data.OrgMembers {
		if member.UserName == name && (member.Role == OrgRoleOwner) {
			return errors.New("该账号是租户负责人，请先变更负责人")
		}
	}
	err = s.Update(func(d *Data) error {
		delete(d.LocalUsers, name)
		delete(d.UserProfiles, name)
		for key, member := range d.OrgMembers {
			if member.UserName == name {
				delete(d.OrgMembers, key)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.usersMu.Lock()
	next := make(map[string]User, len(s.Users))
	for key, user := range s.Users {
		if key == name {
			continue
		}
		next[key] = user
	}
	s.Users = next
	s.usersMu.Unlock()
	return nil
}
