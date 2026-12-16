package handler

import "testing"

// TestUserTypePermissionBoundaries 校验四层身份的能力边界：
// 平台管理者全权、企业管理员管本企业、企业成员只读协作、C 端只能用已发布 Agent。
func TestUserTypePermissionBoundaries(t *testing.T) {
	app := testApp(t)
	cases := []struct {
		name   string
		user   User
		allow  []string
		denied []string
	}{
		{
			name:   "平台管理者",
			user:   User{Name: "p", Type: UserTypePlatformAdmin},
			allow:  []string{"org:edit", "member:edit", "agent:edit", "work:approve", "rbac:policy:edit"},
			denied: nil,
		},
		{
			name:   "企业管理员",
			user:   User{Name: "a", Type: UserTypeEnterpriseAdmin, OrgID: "org-xinghe"},
			allow:  []string{"agent:edit", "org:edit", "member:edit", "work:approve", "audit:view"},
			denied: []string{"rbac:policy:edit"},
		},
		{
			name:   "企业成员",
			user:   User{Name: "m", Type: UserTypeEnterpriseMember, OrgID: "org-xinghe"},
			allow:  []string{"agent:view", "agent:use", "chat:use", "work:create", "member:view"},
			denied: []string{"agent:edit", "org:edit", "member:edit", "rbac:policy:edit"},
		},
		{
			name:   "C 端用户",
			user:   User{Name: "c", Type: UserTypeConsumer},
			allow:  []string{"agent:view", "agent:use", "chat:use"},
			denied: []string{"agent:edit", "work:create", "work:view", "org:view", "member:view", "audit:view"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, code := range tc.allow {
				if !app.HasPermission(tc.user, code) {
					t.Fatalf("%s 应具备 %s", tc.name, code)
				}
			}
			for _, code := range tc.denied {
				if app.HasPermission(tc.user, code) {
					t.Fatalf("%s 不应具备 %s", tc.name, code)
				}
			}
		})
	}
}

// TestScopeDataForUser 校验 bootstrap 的租户裁剪：跨企业不可见，C 端只拿到公开 Agent。
func TestScopeDataForUser(t *testing.T) {
	seed := func() *Data {
		return &Data{
			Configs: map[string]Config{
				"a-agent":  {ID: "a-agent", Kind: "agent", Name: "A 企业 Agent", OrgID: "org-a", Version: 1, Visibility: "org"},
				"b-agent":  {ID: "b-agent", Kind: "agent", Name: "B 企业 Agent", OrgID: "org-b", Version: 1, Visibility: "org"},
				"shared":   {ID: "shared", Kind: "agent", Name: "平台预置", Version: 1, Visibility: "public"},
				"public-1": {ID: "public-1", Kind: "agent", Name: "公开 Agent", OrgID: "org-b", Version: 2, Visibility: "public"},
				"draft-1":  {ID: "draft-1", Kind: "agent", Name: "未发布", OrgID: "org-b", Visibility: "public"},
				"a-line":   {ID: "a-line", Kind: "agent-line", Name: "A 业务线", OrgID: "org-a"},
			},
			Runs: map[string]Run{
				"run-a": {ID: "run-a", OrgID: "org-a", Space: "A"},
				"run-b": {ID: "run-b", OrgID: "org-b", Space: "B"},
			},
			Organizations: map[string]Organization{
				"org-a": {ID: "org-a", Name: "A 企业"},
				"org-b": {ID: "org-b", Name: "B 企业"},
			},
			OrgMembers: map[string]OrgMember{
				"org-b|u": {OrgID: "org-b", UserName: "u"},
			},
		}
	}

	t.Run("企业用户只看本组织与平台预置", func(t *testing.T) {
		data := seed()
		scopeDataForUser(data, User{Name: "u", Type: UserTypeEnterpriseMember, OrgID: "org-a", Space: "A"})
		if _, ok := data.Configs["a-agent"]; !ok {
			t.Fatal("本组织 Agent 应可见")
		}
		if _, ok := data.Configs["shared"]; !ok {
			t.Fatal("平台预置 Agent 应可见")
		}
		if _, ok := data.Configs["b-agent"]; ok {
			t.Fatal("跨组织 Agent 不应可见")
		}
		if _, ok := data.Runs["run-b"]; ok {
			t.Fatal("跨组织运行记录不应可见")
		}
		if _, ok := data.Organizations["org-b"]; ok {
			t.Fatal("跨组织组织信息不应可见")
		}
		if _, ok := data.OrgMembers["org-b|u"]; ok {
			t.Fatal("跨组织成员不应可见")
		}
	})

	t.Run("C 端只拿到已发布公开 Agent", func(t *testing.T) {
		data := seed()
		scopeDataForUser(data, User{Name: "c", Type: UserTypeConsumer, Space: "C 端个人空间"})
		if len(data.Configs) != 2 {
			t.Fatalf("C 端应只看到 2 个公开 Agent，实际 %d：%+v", len(data.Configs), data.Configs)
		}
		for id := range data.Configs {
			if id != "shared" && id != "public-1" {
				t.Fatalf("C 端看到了不该看到的 Agent：%s", id)
			}
		}
		if len(data.Runs) != 0 || len(data.Workflows) != 0 {
			t.Fatal("C 端不应拿到交付类数据")
		}
	})

	t.Run("平台管理者看全域", func(t *testing.T) {
		data := seed()
		scopeDataForUser(data, User{Name: "p", Type: UserTypePlatformAdmin})
		if len(data.Configs) != 6 || len(data.Runs) != 2 {
			t.Fatalf("平台管理者应看到全部数据：configs=%d runs=%d", len(data.Configs), len(data.Runs))
		}
	})
}

// TestOrganizationLifecycleAndGuard 校验组织 CRUD 与越权拦截。
func TestOrganizationLifecycleAndGuard(t *testing.T) {
	app := testApp(t)
	platform := User{Name: "p", Type: UserTypePlatformAdmin}
	enterpriseAdmin := User{Name: "a", Type: UserTypeEnterpriseAdmin, OrgID: "org-xinghe"}
	otherAdmin := User{Name: "b", Type: UserTypeEnterpriseAdmin, OrgID: "org-other"}

	if _, err := app.CreateOrganization(enterpriseAdmin, Organization{Name: "越权新建"}); err == nil {
		t.Fatal("企业管理员不应能新建组织")
	}
	created, err := app.CreateOrganization(platform, Organization{ID: "org-acme", Name: "Acme", Owner: "a"})
	if err != nil {
		t.Fatalf("平台管理者新建组织失败：%v", err)
	}
	if created.Type != OrgTypeEnterprise || created.Status != "active" {
		t.Fatalf("组织默认值不正确：%+v", created)
	}
	if _, err := app.CreateOrganization(platform, Organization{ID: "org-acme", Name: "重复"}); err == nil {
		t.Fatal("重复组织 ID 应被拒绝")
	}

	// 成员只能由本组织管理员维护；平台管理者可跨组织。
	if _, err := app.UpsertOrgMember(otherAdmin, OrgMember{OrgID: "org-acme", UserName: "x", Role: OrgRoleMember}); err == nil {
		t.Fatal("跨组织加成员应被拒绝")
	}
	if _, err := app.UpsertOrgMember(platform, OrgMember{OrgID: "org-acme", UserName: "x", Role: OrgRoleMember}); err != nil {
		t.Fatalf("平台管理者加成员失败：%v", err)
	}
	members, err := app.ListOrgMembers(platform, "org-acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 2 {
		t.Fatalf("成员应包含负责人与新增成员，实际 %d", len(members))
	}
	if err := app.RemoveOrgMember(platform, "org-acme", "a"); err == nil {
		t.Fatal("组织负责人不应能被移出")
	}
	if err := app.RemoveOrgMember(platform, "org-acme", "x"); err != nil {
		t.Fatalf("移除成员失败：%v", err)
	}
}

// TestOrgDataGuardBlocksDelete 校验有资产的组织不能被直接删除。
func TestOrgDataGuardBlocksDelete(t *testing.T) {
	app := testApp(t)
	platform := User{Name: "p", Type: UserTypePlatformAdmin}
	if _, err := app.CreateOrganization(platform, Organization{ID: "org-busy", Name: "有资产企业"}); err != nil {
		t.Fatal(err)
	}
	if err := app.Update(func(d *Data) error {
		d.Configs["busy-agent"] = Config{ID: "busy-agent", Kind: "agent", Name: "驻留 Agent", OrgID: "org-busy"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteOrganization(platform, "org-busy"); err == nil {
		t.Fatal("有 Agent 的组织不应能删除")
	}
	if err := app.Update(func(d *Data) error { delete(d.Configs, "busy-agent"); return nil }); err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteOrganization(platform, "org-busy"); err != nil {
		t.Fatalf("清空后应可删除：%v", err)
	}
}

// TestTenantTypeVisibility 校验三类租户（平台/企业/个人）的可见边界。
func TestTenantTypeVisibility(t *testing.T) {
	app := testApp(t)
	platform := User{Name: "p", Type: UserTypePlatformAdmin}
	enterpriseAdmin := User{Name: "a", Type: UserTypeEnterpriseAdmin, OrgID: "org-xinghe"}

	all, err := app.ListOrganizations(platform)
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]int{}
	for _, org := range all {
		types[org.Type]++
	}
	if types[OrgTypePlatform] != 1 {
		t.Fatalf("平台租户应有且只有一个，实际 %d（%+v）", types[OrgTypePlatform], types)
	}
	if types[OrgTypeEnterprise] == 0 || types[OrgTypePersonal] == 0 {
		t.Fatalf("应同时存在企业租户与个人租户：%+v", types)
	}
	if all[0].Type != OrgTypePlatform {
		t.Fatalf("租户应把平台租户排在第一位，实际 %s", all[0].Type)
	}

	scoped, err := app.ListOrganizations(enterpriseAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if len(scoped) != 1 || scoped[0].ID != "org-xinghe" || scoped[0].Type != OrgTypeEnterprise {
		t.Fatalf("企业管理员只能看到本企业租户，实际 %+v", scoped)
	}

	// C 端用户一人一个个人租户，且只看得到自己那一个。
	personal, err := app.EnsurePersonalTenant("c1")
	if err != nil {
		t.Fatal(err)
	}
	if personal.Type != OrgTypePersonal || personal.Owner != "c1" {
		t.Fatalf("个人租户创建不正确：%+v", personal)
	}
	same, err := app.EnsurePersonalTenant("c1")
	if err != nil || same.ID != personal.ID {
		t.Fatalf("个人租户应幂等复用，得到 %+v err=%v", same, err)
	}
	consumer := User{Name: "c1", Type: UserTypeConsumer, OrgID: personal.ID}
	own, err := app.ListOrganizations(consumer)
	if err != nil {
		t.Fatal(err)
	}
	if len(own) != 1 || own[0].ID != personal.ID {
		t.Fatalf("C 端只能看到自己的个人租户，实际 %+v", own)
	}
}

// TestTenantTypeGuards 校验平台租户不可手工新建/删除，企业管理员不能越权管平台租户。
func TestTenantTypeGuards(t *testing.T) {
	app := testApp(t)
	platform := User{Name: "p", Type: UserTypePlatformAdmin}
	if _, err := app.CreateOrganization(platform, Organization{ID: "org-x", Name: "自建平台", Type: OrgTypePlatform}); err == nil {
		t.Fatal("不应允许手工新建平台租户")
	}
	if _, err := app.CreateOrganization(platform, Organization{ID: "org-y", Name: "自建个人", Type: OrgTypePersonal}); err == nil {
		t.Fatal("不应允许手工新建个人租户")
	}
	if err := app.DeleteOrganization(platform, "org-openiter"); err == nil {
		t.Fatal("平台租户不应可删除")
	}
	enterpriseAdmin := User{Name: "a", Type: UserTypeEnterpriseAdmin, OrgID: "org-xinghe"}
	if _, err := app.UpsertOrgMember(enterpriseAdmin, OrgMember{OrgID: "org-openiter", UserName: "x", Role: OrgRoleMember}); err == nil {
		t.Fatal("企业管理员不应能改平台租户成员")
	}
}
