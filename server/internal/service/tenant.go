package service

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// 用户目录（用户来自 OPENITER_USERS 或演示身份，运行期可调整类型与组织）
// ---------------------------------------------------------------------------

// LookupUser 读取用户目录。Users 采用 copy-on-write 替换，读侧加读锁保证可见性。
func (s *Service) LookupUser(name string) (User, bool) {
	s.usersMu.RLock()
	defer s.usersMu.RUnlock()
	user, ok := s.Users[name]
	return user, ok
}

// UserList 返回按名称排序的用户快照。
func (s *Service) UserList() []User {
	s.usersMu.RLock()
	items := make([]User, 0, len(s.Users))
	for _, user := range s.Users {
		items = append(items, user)
	}
	s.usersMu.RUnlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}

// SaveUser 写入用户目录并持久化类型/组织等档案，重启后由 UserProfiles 回填。
func (s *Service) SaveUser(user User) error {
	user.Name = strings.TrimSpace(user.Name)
	if user.Name == "" {
		return errors.New("用户名不能为空")
	}
	if user.Type != "" && !contains(UserTypes, user.Type) {
		return errors.New("未知用户类型：" + user.Type)
	}
	if user.Role != "" {
		// 先兼容旧岗位角色，再按角色目录校验（含自定义角色）。
		if mapped := NormalizeRole(user.Role); mapped != "" {
			user.Role = mapped
		} else {
			data, err := s.SnapshotData()
			if err != nil {
				return err
			}
			if _, exists := data.Roles[user.Role]; !exists {
				return errors.New("未知角色：" + user.Role)
			}
		}
	}
	s.usersMu.Lock()
	next := make(map[string]User, len(s.Users)+1)
	for name, item := range s.Users {
		next[name] = item
	}
	saved := next[user.Name]
	saved.Name = user.Name
	if user.Type != "" {
		saved.Type = user.Type
	}
	if user.OrgID != "" || user.Type == UserTypePlatformAdmin || user.Type == UserTypeConsumer {
		saved.OrgID = user.OrgID
	}
	if user.Role != "" {
		saved.Role = user.Role
	}
	if user.Space != "" {
		saved.Space = user.Space
	}
	if user.Password != "" {
		saved.Password = user.Password
	}
	if saved.Role == "" {
		saved.Role = "member"
	}
	if saved.Space == "" {
		saved.Space = "默认空间"
	}
	next[user.Name] = saved
	s.Users = next
	s.usersMu.Unlock()

	s.profileCache.Delete(saved.Name)
	s.Permissions.ClearCache()
	return s.Update(func(d *Data) error {
		profile := saved
		profile.Password = ""
		d.UserProfiles[saved.Name] = profile
		return nil
	})
}

// cachedProfile 缓存用户档案，避免每个请求都对整个 state 做一次 JSON 快照。
type cachedProfile struct {
	profile User
	exists  bool
	expires time.Time
}

func (s *Service) profileFor(name string) (User, bool) {
	if raw, ok := s.profileCache.Load(name); ok {
		if entry, ok := raw.(cachedProfile); ok && time.Now().Before(entry.expires) {
			return entry.profile, entry.exists
		}
	}
	data, err := s.SnapshotData()
	if err != nil {
		return User{}, false
	}
	profile, exists := data.UserProfiles[name]
	s.profileCache.Store(name, cachedProfile{profile: profile, exists: exists, expires: time.Now().Add(30 * time.Second)})
	return profile, exists
}

// ApplyUserProfile 用持久化档案覆盖用户类型/组织/角色，避免重启丢失管理结果。
func (s *Service) ApplyUserProfile(user User) User {
	profile, exists := s.profileFor(user.Name)
	if !exists {
		return normalizeUser(user)
	}
	if profile.Type != "" {
		user.Type = profile.Type
	}
	if profile.OrgID != "" {
		user.OrgID = profile.OrgID
	}
	if profile.Role != "" {
		user.Role = profile.Role
	}
	if profile.Space != "" {
		user.Space = profile.Space
	}
	if profile.IsSystemAdmin {
		user.IsSystemAdmin = true
	}
	if profile.Active {
		user.Active = true
	}
	if profile.LastLogin != "" {
		user.LastLogin = profile.LastLogin
	}
	return normalizeUser(user)
}

// normalizeUser 给历史账号补默认类型，保证界面能显示身份而不影响存量权限。
func normalizeUser(user User) User {
	if user.Type == "" {
		switch {
		case user.IsSystemAdmin || user.Role == "admin":
			user.Type = UserTypePlatformAdmin
		case user.OrgID != "":
			user.Type = UserTypeEnterpriseMember
		}
	}
	return user
}

// ---------------------------------------------------------------------------
// 组织（租户）
// ---------------------------------------------------------------------------

// ListOrganizations 按可见范围返回租户：平台管理者看全部，
// 企业用户只看本企业，C 端只看自己的个人租户；排序固定为 平台 → 企业 → 个人。
func (s *Service) ListOrganizations(user User) ([]Organization, error) {
	data, err := s.SnapshotData()
	if err != nil {
		return nil, err
	}
	items := make([]Organization, 0, len(data.Organizations))
	for _, org := range data.Organizations {
		if !user.SeesOrg(org) {
			continue
		}
		items = append(items, org)
	}
	sort.Slice(items, func(i, j int) bool {
		ri, rj := orgTypeRank(items[i].Type), orgTypeRank(items[j].Type)
		if ri != rj {
			return ri < rj
		}
		if items[i].Created.Equal(items[j].Created) {
			return items[i].Name < items[j].Name
		}
		return items[i].Created.Before(items[j].Created)
	})
	return items, nil
}

// orgTypeRank 给租户类型一个稳定顺序，前端可直接按这个顺序分组渲染。
func orgTypeRank(kind string) int {
	switch kind {
	case OrgTypePlatform:
		return 0
	case OrgTypeEnterprise:
		return 1
	case OrgTypePersonal:
		return 2
	}
	return 3
}

// GetOrganization 读取单个组织并校验可见范围。
func (s *Service) GetOrganization(user User, id string) (Organization, error) {
	data, err := s.SnapshotData()
	if err != nil {
		return Organization{}, err
	}
	org, exists := data.Organizations[id]
	if !exists {
		return Organization{}, errors.New("组织不存在")
	}
	if !user.SeesOrg(org) {
		return Organization{}, errors.New("无权访问该租户")
	}
	return org, nil
}

// CreateOrganization 新建企业/个人组织。只有平台管理者可以开新租户。
func (s *Service) CreateOrganization(user User, org Organization) (Organization, error) {
	if !user.IsPlatformAdmin() {
		return Organization{}, errors.New("只有平台管理者可以新建组织")
	}
	org.Name = strings.TrimSpace(org.Name)
	if org.Name == "" {
		return Organization{}, errors.New("请填写组织名称")
	}
	if org.ID == "" {
		org.ID = "org-" + id()
	}
	if !ValidID.MatchString(org.ID) || !strings.HasPrefix(org.ID, "org-") {
		return Organization{}, errors.New("组织 ID 需以 org- 开头，仅含小写字母、数字与连字符")
	}
	// 平台租户与个人租户由系统维护：平台管理者手工开通的只能是企业租户。
	if org.Type == OrgTypePlatform || org.Type == OrgTypePersonal {
		return Organization{}, errors.New("只能开通企业租户，平台与个人租户由系统维护")
	}
	org.Type = OrgTypeEnterprise
	org.Status = "active"
	org.Owner = strings.TrimSpace(org.Owner)
	org.Created = time.Now().UTC()
	err := s.Update(func(d *Data) error {
		if _, exists := d.Organizations[org.ID]; exists {
			return errors.New("组织 ID 已存在")
		}
		for _, item := range d.Organizations {
			if item.Name == org.Name && item.Type == org.Type {
				return errors.New("同名组织已存在")
			}
		}
		d.Organizations[org.ID] = org
		if org.Owner != "" {
			d.OrgMembers[OrgMemberKey(org.ID, org.Owner)] = OrgMember{OrgID: org.ID, UserName: org.Owner, Role: OrgRoleOwner, Status: "active", Joined: time.Now().UTC()}
		}
		return nil
	})
	if err != nil {
		return Organization{}, err
	}
	return org, nil
}

// UpdateOrganization 修改租户资料；企业管理员只能改自己的企业租户，且不能改类型。
func (s *Service) UpdateOrganization(user User, org Organization) (Organization, error) {
	var result Organization
	err := s.Update(func(d *Data) error {
		saved, exists := d.Organizations[org.ID]
		if !exists {
			return errors.New("租户不存在")
		}
		if !user.CanAdminOrg(saved) {
			return errors.New("无权管理该租户")
		}
		if strings.TrimSpace(org.Name) != "" {
			saved.Name = strings.TrimSpace(org.Name)
		}
		saved.Code = org.Code
		saved.Description = org.Description
		if user.IsPlatformAdmin() {
			// 平台租户是系统唯一落点，不允许通过表单改成企业/个人。
			if saved.Type != OrgTypePlatform && (org.Type == OrgTypePersonal || org.Type == OrgTypeEnterprise) {
				saved.Type = org.Type
			}
			if org.Status == "active" || org.Status == "disabled" {
				saved.Status = org.Status
			}
			if org.Owner != "" {
				saved.Owner = org.Owner
				d.OrgMembers[OrgMemberKey(saved.ID, org.Owner)] = OrgMember{OrgID: saved.ID, UserName: org.Owner, Role: OrgRoleOwner, Status: "active", Joined: time.Now().UTC()}
			}
		}
		d.Organizations[saved.ID] = saved
		result = saved
		return nil
	})
	return result, err
}

// DeleteOrganization 删除租户及其成员关系。有数据归属时拒绝，避免误删租户资产。
func (s *Service) DeleteOrganization(user User, orgID string) error {
	if !user.IsPlatformAdmin() {
		return errors.New("只有平台管理者可以删除租户")
	}
	return s.Update(func(d *Data) error {
		org, exists := d.Organizations[orgID]
		if !exists {
			return errors.New("租户不存在")
		}
		if org.Type == OrgTypePlatform {
			return errors.New("平台租户是系统租户，不能删除")
		}
		for _, config := range d.Configs {
			if config.OrgID == orgID {
				return errors.New("该租户下仍有 Agent 或业务线，请先迁移或删除")
			}
		}
		for _, run := range d.Runs {
			if run.OrgID == orgID {
				return errors.New("该租户下仍有运行记录，暂不能删除")
			}
		}
		delete(d.Organizations, orgID)
		for key, member := range d.OrgMembers {
			if member.OrgID == orgID {
				delete(d.OrgMembers, key)
			}
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// 组织成员
// ---------------------------------------------------------------------------

// ListOrgMembers 返回组织成员并补上用户档案中的昵称/类型，便于前端展示。
func (s *Service) ListOrgMembers(user User, orgID string) ([]OrgMember, error) {
	data, err := s.SnapshotData()
	if err != nil {
		return nil, err
	}
	org, exists := data.Organizations[orgID]
	if !exists || !user.SeesOrg(org) {
		return nil, errors.New("无权访问该租户")
	}
	items := make([]OrgMember, 0, len(data.OrgMembers))
	for _, member := range data.OrgMembers {
		if member.OrgID == orgID {
			items = append(items, member)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].UserName < items[j].UserName })
	return items, nil
}

// UpsertOrgMember 新增或调整成员角色。企业管理员只能管本组织成员。
func (s *Service) UpsertOrgMember(user User, member OrgMember) (OrgMember, error) {
	member.UserName = strings.TrimSpace(member.UserName)
	if member.UserName == "" {
		return OrgMember{}, errors.New("请选择成员")
	}
	if !contains(OrgRoles, member.Role) {
		// 允许把自定义角色直接用作租户角色（角色目录与权限角色已统一）。
		data, err := s.SnapshotData()
		if err != nil {
			return OrgMember{}, err
		}
		if _, exists := data.Roles[member.Role]; !exists {
			return OrgMember{}, errors.New("未知角色")
		}
	}
	if member.Status != "disabled" {
		member.Status = "active"
	}
	if member.Joined.IsZero() {
		member.Joined = time.Now().UTC()
	}
	err := s.Update(func(d *Data) error {
		org, exists := d.Organizations[member.OrgID]
		if !exists {
			return errors.New("租户不存在")
		}
		if !user.CanAdminOrg(org) {
			return errors.New("无权管理该租户成员")
		}
		key := OrgMemberKey(member.OrgID, member.UserName)
		if saved, exists := d.OrgMembers[key]; exists {
			saved.Role = member.Role
			saved.Status = member.Status
			member.Joined = saved.Joined
			d.OrgMembers[key] = saved
			return nil
		}
		d.OrgMembers[key] = member
		return nil
	})
	if err != nil {
		return OrgMember{}, err
	}
	return member, nil
}

// RemoveOrgMember 移除成员；组织负责人不能被移除。
func (s *Service) RemoveOrgMember(user User, orgID, name string) error {
	return s.Update(func(d *Data) error {
		org, exists := d.Organizations[orgID]
		if !exists {
			return errors.New("租户不存在")
		}
		if !user.CanAdminOrg(org) {
			return errors.New("无权管理该租户成员")
		}
		if org.Owner == name {
			return errors.New("组织负责人不能移出组织，请先变更负责人")
		}
		key := OrgMemberKey(orgID, name)
		if _, exists := d.OrgMembers[key]; !exists {
			return errors.New("成员不存在")
		}
		delete(d.OrgMembers, key)
		return nil
	})
}

// OrgMembership 返回用户在指定组织中的成员角色，非成员返回空串。
func (s *Service) OrgMembership(userName, orgID string) string {
	data, err := s.SnapshotData()
	if err != nil {
		return ""
	}
	return data.OrgMembers[OrgMemberKey(orgID, userName)].Role
}

// EnsurePersonalTenant 保证 C 端用户拥有自己的个人租户：一人一租户，
// 首次登录时自动创建，后续按 Owner 幂等复用。
func (s *Service) EnsurePersonalTenant(name string) (Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Organization{}, errors.New("缺少用户")
	}
	data, err := s.SnapshotData()
	if err == nil {
		for _, org := range data.Organizations {
			if org.Type == OrgTypePersonal && org.Owner == name {
				return org, nil
			}
		}
	}
	org := Organization{
		ID:      "org-p-" + id(),
		Name:    name + " 的个人空间",
		Code:    "personal",
		Type:    OrgTypePersonal,
		Status:  "active",
		Owner:   name,
		Created: time.Now().UTC(),
	}
	err = s.Update(func(d *Data) error {
		for _, item := range d.Organizations {
			if item.Type == OrgTypePersonal && item.Owner == name {
				org = item
				return nil
			}
		}
		d.Organizations[org.ID] = org
		d.OrgMembers[OrgMemberKey(org.ID, name)] = OrgMember{OrgID: org.ID, UserName: name, Role: OrgRoleOwner, Status: "active", Joined: time.Now().UTC()}
		return nil
	})
	if err != nil {
		return Organization{}, err
	}
	return org, nil
}

// TenantGroupCounts 返回平台/企业/个人三类租户数量，供顶部指标与左侧卡片使用。
func (s *Service) TenantGroupCounts(user User) (map[string]int, error) {
	items, err := s.ListOrganizations(user)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{OrgTypePlatform: 0, OrgTypeEnterprise: 0, OrgTypePersonal: 0}
	for _, org := range items {
		counts[org.Type]++
	}
	return counts, nil
}

func contains(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}
