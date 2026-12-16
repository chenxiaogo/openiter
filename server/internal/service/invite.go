package service

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// CreateInvite 生成邀请链接：管理员只指定用户名/角色/类型，密码由被邀请人自己设置。
func (s *Service) CreateInvite(user User, orgID, name, role, kind string) (Invite, error) {
	org, err := s.GetOrganization(user, orgID)
	if err != nil {
		return Invite{}, err
	}
	if !user.CanAdminOrg(org) {
		return Invite{}, errors.New("无权邀请该租户成员")
	}
	name = strings.TrimSpace(name)
	if name != "" {
		if _, exists := s.LookupUser(name); exists {
			return Invite{}, errors.New("该账号已存在，可直接在下拉里添加")
		}
	}
	if role = NormalizeRole(role); role == "" {
		role = "member"
	}
	if kind == "" {
		kind = UserTypeEnterpriseMember
	}
	if org.Type == OrgTypePlatform {
		kind = UserTypePlatformAdmin
	}
	invite := NewInvite(name, role, kind, orgID, user.Name)
	if invite.Token == "" {
		return Invite{}, errors.New("邀请令牌生成失败，请重试")
	}
	err = s.Update(func(d *Data) error {
		if d.Invites == nil {
			d.Invites = map[string]Invite{}
		}
		for _, existing := range d.Invites {
			if existing.OrgID == orgID && existing.Name == name && existing.Name != "" && existing.Valid(time.Now()) {
				return errors.New("该用户名已有未使用的邀请")
			}
		}
		d.Invites[invite.Token] = invite
		return nil
	})
	if err != nil {
		return Invite{}, err
	}
	return invite, nil
}

// ListInvites 返回租户的邀请记录，按创建时间倒序。
func (s *Service) ListInvites(user User, orgID string) ([]Invite, error) {
	if _, err := s.GetOrganization(user, orgID); err != nil {
		return nil, err
	}
	data, err := s.SnapshotData()
	if err != nil {
		return nil, err
	}
	items := make([]Invite, 0, len(data.Invites))
	for _, invite := range data.Invites {
		if invite.OrgID == orgID {
			items = append(items, invite)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Created.After(items[j].Created) })
	return items, nil
}

// RevokeInvite 撤销未使用的邀请。
func (s *Service) RevokeInvite(user User, token string) error {
	data, err := s.SnapshotData()
	if err != nil {
		return err
	}
	invite, exists := data.Invites[token]
	if !exists {
		return errors.New("邀请不存在")
	}
	org, err := s.GetOrganization(user, invite.OrgID)
	if err != nil {
		return err
	}
	if !user.CanAdminOrg(org) {
		return errors.New("无权撤销该邀请")
	}
	return s.Update(func(d *Data) error {
		saved, exists := d.Invites[token]
		if !exists {
			return errors.New("邀请不存在")
		}
		saved.Revoked = true
		d.Invites[token] = saved
		return nil
	})
}

// GetInvite 供被邀请人打开链接时读取：只返回可用信息，不暴露租户内部结构。
func (s *Service) GetInvite(token string) (Invite, error) {
	data, err := s.SnapshotData()
	if err != nil {
		return Invite{}, err
	}
	invite, exists := data.Invites[token]
	if !exists {
		return Invite{}, errors.New("邀请链接不存在")
	}
	if !invite.Valid(time.Now()) {
		return Invite{}, errors.New("邀请链接已失效，请联系管理员重新生成")
	}
	return invite, nil
}

// InvitePreview 是邀请页需要的公开信息（不含任何权限细节）。
type InvitePreview struct {
	Token     string `json:"token"`
	OrgName   string `json:"orgName"`
	RoleName  string `json:"roleName"`
	TypeName  string `json:"typeName"`
	Name      string `json:"name,omitempty"`
	ExpiresAt string `json:"expiresAt"`
}

func (s *Service) InvitePreview(token string) (InvitePreview, error) {
	invite, err := s.GetInvite(token)
	if err != nil {
		return InvitePreview{}, err
	}
	data, err := s.SnapshotData()
	if err != nil {
		return InvitePreview{}, err
	}
	orgName := invite.OrgID
	if org, exists := data.Organizations[invite.OrgID]; exists {
		orgName = org.Name
	}
	roleName := RoleNames[invite.Role]
	if role, exists := data.Roles[invite.Role]; exists && role.Name != "" {
		roleName = role.Name
	}
	return InvitePreview{
		Token:     invite.Token,
		OrgName:   orgName,
		RoleName:  roleName,
		TypeName:  UserTypeNames[invite.Type],
		Name:      invite.Name,
		ExpiresAt: invite.Expires.Format(time.RFC3339),
	}, nil
}

// AcceptInvite 接受邀请：设置密码、创建账号、加入租户，并标记邀请已使用。
func (s *Service) AcceptInvite(token, name, password string) (User, error) {
	invite, err := s.GetInvite(token)
	if err != nil {
		return User{}, err
	}
	name = strings.TrimSpace(name)
	if invite.Name != "" {
		name = invite.Name
	}
	if name == "" {
		return User{}, errors.New("请填写用户名")
	}
	if len(password) < 6 {
		return User{}, errors.New("密码至少 6 位")
	}
	user, err := s.CreateLocalUser(NewUserRequest{
		Name:     name,
		Password: password,
		Role:     invite.Role,
		Type:     invite.Type,
		OrgID:    invite.OrgID,
	})
	if err != nil {
		return User{}, err
	}
	if invite.OrgID != "" {
		admin := User{Name: invite.CreatedBy, Type: UserTypePlatformAdmin}
		if _, err := s.UpsertOrgMember(admin, OrgMember{OrgID: invite.OrgID, UserName: name, Role: invite.Role}); err != nil {
			_ = s.RemoveLocalUser(name)
			return User{}, err
		}
	}
	err = s.Update(func(d *Data) error {
		saved, exists := d.Invites[token]
		if !exists || !saved.Valid(time.Now()) {
			return errors.New("邀请链接已失效")
		}
		saved.UsedAt = time.Now().UTC()
		saved.UsedBy = name
		d.Invites[token] = saved
		return nil
	})
	if err != nil {
		return User{}, err
	}
	return user, nil
}

// RecordLogin 记录最近登录时间，供成员详情展示。
func (s *Service) RecordLogin(name string) {
	now := time.Now().UTC().Format(time.RFC3339)
	_ = s.Update(func(d *Data) error {
		profile := d.UserProfiles[name]
		profile.Name = name
		profile.LastLogin = now
		d.UserProfiles[name] = profile
		return nil
	})
	s.profileCache.Delete(name)
}

// BatchUpdateMembers 批量调整成员角色或移出成员。
func (s *Service) BatchUpdateMembers(user User, orgID string, names []string, role string, remove bool) (int, error) {
	org, err := s.GetOrganization(user, orgID)
	if err != nil {
		return 0, err
	}
	if !user.CanAdminOrg(org) {
		return 0, errors.New("无权管理该租户成员")
	}
	if len(names) == 0 {
		return 0, errors.New("请选择成员")
	}
	if len(names) > 200 {
		return 0, errors.New("单次最多处理 200 位成员")
	}
	if !remove {
		if role = NormalizeRole(role); role == "" {
			return 0, errors.New("未知角色")
		}
	}
	changed := 0
	var firstErr error
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if remove {
			if err := s.RemoveOrgMember(user, orgID, name); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			changed++
			continue
		}
		if _, err := s.UpsertOrgMember(user, OrgMember{OrgID: orgID, UserName: name, Role: role}); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		changed++
	}
	if changed == 0 && firstErr != nil {
		return 0, firstErr
	}
	return changed, nil
}
