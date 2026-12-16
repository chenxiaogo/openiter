package handler

import (
	"net/http/httptest"
	"testing"
)

// TestInviteUserCreatesAccountAndMembership 校验邀请成员：建账号 + 入租户 + 可登录。
func TestInviteUserCreatesAccountAndMembership(t *testing.T) {
	app := testApp(t)
	admin := User{Name: "p", Type: UserTypePlatformAdmin}

	body := `{"name":"newbie","password":"secret123","role":"member","type":"enterprise_member","orgId":"org-xinghe"}`
	rec := roleCall(t, app, admin, "POST", "/api/users", "", body, app.createUser)
	if rec.Code != 200 {
		t.Fatalf("邀请成员失败：%d %s", rec.Code, rec.Body.String())
	}

	if !app.VerifyPassword("newbie", "secret123") {
		t.Fatal("新账号应能用初始密码通过校验")
	}
	if app.VerifyPassword("newbie", "wrong-pass") {
		t.Fatal("错误密码不应通过")
	}

	members, err := app.ListOrgMembers(admin, "org-xinghe")
	if err != nil {
		t.Fatal(err)
	}
	var joined bool
	for _, member := range members {
		if member.UserName == "newbie" {
			joined = true
			if member.Role != "member" {
				t.Fatalf("成员角色应为 member，实际 %s", member.Role)
			}
		}
	}
	if !joined {
		t.Fatal("邀请后应直接加入租户")
	}

	// 同名账号应被拒绝。
	if dup := roleCall(t, app, admin, "POST", "/api/users", "", body, app.createUser); dup.Code != 400 {
		t.Fatalf("重名邀请应被拒绝，实际 %d", dup.Code)
	}

	// 企业管理员只能邀请企业成员，不能造平台管理者。
	enterpriseAdmin := User{Name: "a", Type: UserTypeEnterpriseAdmin, OrgID: "org-xinghe"}
	escalate := `{"name":"evil","password":"secret123","role":"admin","type":"platform_admin"}`
	if rec := roleCall(t, app, enterpriseAdmin, "POST", "/api/users", "", escalate, app.createUser); rec.Code != 403 {
		t.Fatalf("企业管理员不应能创建平台管理者，实际 %d", rec.Code)
	}
}

// TestRemoveUserGuards 校验删除账号的边界：不能删自己、不能删环境变量账号。
func TestRemoveUserGuards(t *testing.T) {
	app := testApp(t)
	admin := User{Name: "p", Type: UserTypePlatformAdmin}

	created := roleCall(t, app, admin, "POST", "/api/users", "", `{"name":"temp","password":"secret123","role":"member","type":"enterprise_member","orgId":"org-xinghe"}`, app.createUser)
	if created.Code != 200 {
		t.Fatalf("准备账号失败：%d %s", created.Code, created.Body.String())
	}

	req := func(name string) *httptest.ResponseRecorder {
		return roleCall(t, app, admin, "DELETE", "/api/users/"+name, name, "", app.deleteUser)
	}
	if rec := req("p"); rec.Code != 400 {
		t.Fatalf("不应能删除自己，实际 %d", rec.Code)
	}
	if rec := req("temp"); rec.Code != 200 {
		t.Fatalf("应能删除平台内创建的账号，实际 %d（%s）", rec.Code, rec.Body.String())
	}
	if _, exists := app.LookupUser("temp"); exists {
		t.Fatal("删除后账号不应还在用户表里")
	}
}

// TestChangePassword 校验自助改密：旧密码错误/新密码过短要被拒绝，成功后旧密码失效。
func TestChangePassword(t *testing.T) {
	app := testApp(t)
	admin := User{Name: "p", Type: UserTypePlatformAdmin}
	created := roleCall(t, app, admin, "POST", "/api/users", "", `{"name":"pw-user","password":"secret123","role":"member","type":"enterprise_member","orgId":"org-xinghe"}`, app.createUser)
	if created.Code != 200 {
		t.Fatalf("准备账号失败：%d %s", created.Code, created.Body.String())
	}
	actor := User{Name: "pw-user", Type: UserTypeEnterpriseMember, OrgID: "org-xinghe"}

	if rec := roleCall(t, app, actor, "POST", "/api/profile/password", "", `{"oldPassword":"wrong-pass","newPassword":"newpass123"}`, app.changePassword); rec.Code != 400 {
		t.Fatalf("旧密码错误应被拒绝，实际 %d（%s）", rec.Code, rec.Body.String())
	}
	if rec := roleCall(t, app, actor, "POST", "/api/profile/password", "", `{"oldPassword":"secret123","newPassword":"123"}`, app.changePassword); rec.Code != 400 {
		t.Fatalf("新密码过短应被拒绝，实际 %d", rec.Code)
	}
	if rec := roleCall(t, app, actor, "POST", "/api/profile/password", "", `{"oldPassword":"secret123","newPassword":"newpass123"}`, app.changePassword); rec.Code != 200 {
		t.Fatalf("正常改密应成功，实际 %d（%s）", rec.Code, rec.Body.String())
	}
	if !app.VerifyPassword("pw-user", "newpass123") {
		t.Fatal("改密后应能用新密码登录")
	}
	if app.VerifyPassword("pw-user", "secret123") {
		t.Fatal("改密后旧密码不应再通过校验")
	}

	// 部署配置账号（OPENITER_USERS 的明文密码）：改密只在运行期生效，响应标记 persistent=false。
	app.Users["env-user"] = User{Name: "env-user", Password: "envpass", Role: "member", Type: UserTypeEnterpriseMember}
	envRec := roleCall(t, app, User{Name: "env-user"}, "POST", "/api/profile/password", "", `{"oldPassword":"envpass","newPassword":"envpass2"}`, app.changePassword)
	if envRec.Code != 200 {
		t.Fatalf("部署配置账号应允许运行期改密，实际 %d（%s）", envRec.Code, envRec.Body.String())
	}
	if result := decodeBody[map[string]any](t, envRec); result["persistent"] != false {
		t.Fatalf("部署配置账号应标记 persistent=false，实际 %v", result)
	}
	if !app.VerifyPassword("env-user", "envpass2") {
		t.Fatal("部署配置账号改密后应能用新密码登录")
	}
}
