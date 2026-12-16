package handler

import (
	"testing"
)

// TestInviteFlow 校验邀请链接全流程：生成 → 公开预览 → 接受并登录 → 不可重复使用。
func TestInviteFlow(t *testing.T) {
	app := testApp(t)
	admin := User{Name: "p", Type: UserTypePlatformAdmin}

	rawInvite := roleCall(t, app, admin, "POST", "/api/organizations/org-xinghe/invites", "org-xinghe", `{"name":"invitee","role":"member"}`, app.createInvite)
	if rawInvite.Code != 200 {
		t.Fatalf("邀请生成失败：%d %s", rawInvite.Code, rawInvite.Body.String())
	}
	view := decodeBody[inviteView](t, rawInvite)
	if view.Token == "" || view.Status != "pending" {
		t.Fatalf("邀请生成异常：%+v", view)
	}
	if view.Link == "" {
		t.Fatal("应返回可复制的邀请链接")
	}

	// 公开预览不需要登录：直接用匿名请求。
	anon := User{}
	preview := decodeBody[InvitePreview](t, roleCall(t, app, anon, "GET", "/api/invites/"+view.Token, view.Token, "", app.publicInvite))
	if preview.OrgName != "星河科技" {
		t.Fatalf("邀请页应展示租户名称，实际 %q", preview.OrgName)
	}

	accepted := roleCall(t, app, anon, "POST", "/api/invites/"+view.Token+"/accept", view.Token, `{"password":"pass123456"}`, app.acceptInvite)
	if accepted.Code != 200 {
		t.Fatalf("接受邀请失败：%d %s", accepted.Code, accepted.Body.String())
	}
	if !app.VerifyPassword("invitee", "pass123456") {
		t.Fatal("接受邀请后应能用设置的密码登录")
	}
	members, err := app.ListOrgMembers(admin, "org-xinghe")
	if err != nil {
		t.Fatal(err)
	}
	var joined bool
	for _, member := range members {
		if member.UserName == "invitee" {
			joined = true
		}
	}
	if !joined {
		t.Fatal("接受邀请后应自动加入租户")
	}

	// 一次性：重复接受应被拒绝。
	if again := roleCall(t, app, anon, "POST", "/api/invites/"+view.Token+"/accept", view.Token, `{"password":"other12345"}`, app.acceptInvite); again.Code != 400 {
		t.Fatalf("已使用的邀请不应能再次接受，实际 %d", again.Code)
	}

	// 撤销未使用的邀请后，预览应失效。
	rawSecond := roleCall(t, app, admin, "POST", "/api/organizations/org-xinghe/invites", "org-xinghe", `{"name":"invitee2","role":"viewer"}`, app.createInvite)
	if rawSecond.Code != 200 {
		t.Fatalf("第二个邀请生成失败：%d %s", rawSecond.Code, rawSecond.Body.String())
	}
	second := decodeBody[inviteView](t, rawSecond)
	if rec := roleCall(t, app, admin, "DELETE", "/api/invites/"+second.Token, second.Token, "", app.revokeInvite); rec.Code != 200 {
		t.Fatalf("撤销邀请失败：%d %s", rec.Code, rec.Body.String())
	}
	if rec := roleCall(t, app, anon, "GET", "/api/invites/"+second.Token, second.Token, "", app.publicInvite); rec.Code != 404 {
		t.Fatalf("撤销后的邀请应失效，实际 %d", rec.Code)
	}
}

// TestBatchMembers 校验批量改角色与批量移出。
func TestBatchMembers(t *testing.T) {
	app := testApp(t)
	admin := User{Name: "p", Type: UserTypePlatformAdmin}
	for _, name := range []string{"batch1", "batch2"} {
		roleCall(t, app, admin, "POST", "/api/users", "", `{"name":"`+name+`","password":"pass123456","role":"member","type":"enterprise_member","orgId":"org-xinghe"}`, app.createUser)
	}

	orgs, _ := app.ListOrganizations(admin)
	t.Logf("orgs=%v", func() []string {
		var out []string
		for _, o := range orgs {
			out = append(out, o.ID)
		}
		return out
	}())
	rec := roleCall(t, app, admin, "POST", "/api/organizations/org-xinghe/members/batch", "org-xinghe", `{"names":["batch1","batch2"],"role":"viewer"}`, app.batchMembers)
	if rec.Code != 200 {
		t.Fatalf("批量改角色失败：%d %s", rec.Code, rec.Body.String())
	}
	members, _ := app.ListOrgMembers(admin, "org-xinghe")
	for _, member := range members {
		if (member.UserName == "batch1" || member.UserName == "batch2") && member.Role != "viewer" {
			t.Fatalf("批量改角色未生效：%s=%s", member.UserName, member.Role)
		}
	}

	if rec := roleCall(t, app, admin, "POST", "/api/organizations/org-xinghe/members/batch", "org-xinghe", `{"names":["batch1","batch2"],"remove":true}`, app.batchMembers); rec.Code != 200 {
		t.Fatalf("批量移出失败：%d %s", rec.Code, rec.Body.String())
	}
	members, _ = app.ListOrgMembers(admin, "org-xinghe")
	for _, member := range members {
		if member.UserName == "batch1" || member.UserName == "batch2" {
			t.Fatalf("批量移出未生效：%s 仍在租户里", member.UserName)
		}
	}
}
