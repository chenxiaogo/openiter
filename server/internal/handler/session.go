package handler

import (
	"net/http"
	"strings"
)

const sessionCookieName = "openiter_session"

// sessionUser 从 Cookie 令牌解析当前登录账号（不读 Basic Auth，避免和 API 客户端互相干扰）。
func (a *Handler) sessionUser(r *http.Request) (User, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return User{}, false
	}
	name, ok := a.ResolveSession(cookie.Value)
	if !ok {
		return User{}, false
	}
	user, exists := a.LookupUser(name)
	if !exists {
		return User{}, false
	}
	user.Password = ""
	return a.ApplyUserProfile(user), true
}

// sessionInfo 供前端判断是否已登录：已登录返回账号，未登录返回 401（不触发浏览器原生弹窗）。
func (a *Handler) sessionInfo(w http.ResponseWriter, r *http.Request) {
	user, ok := a.sessionUser(r)
	if !ok {
		// 演示模式没有账号体系，直接下发当前选择的演示身份，省掉登录步骤。
		if !a.Demo {
			fail(w, 401, "未登录")
			return
		}
		user = demoUser(r)
	}
	send(w, 200, map[string]any{"user": user, "demo": a.Demo, "typeNames": UserTypeNames, "orgRoles": OrgRoleNames})
}

// login 校验账号密码并写入 HttpOnly 会话 Cookie。
func (a *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !read(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Username)
	if name == "" || req.Password == "" {
		fail(w, 400, "请输入用户名和密码")
		return
	}
	if !a.AllowLogin(name) {
		fail(w, 429, "尝试次数过多，请一分钟后再试")
		return
	}
	user, exists := a.LookupUser(name)
	if !exists || !a.VerifyPassword(name, req.Password) {
		a.RecordLoginFailure(name)
		fail(w, 401, "用户名或密码不正确")
		return
	}
	a.ClearLoginFailures(name)
	token := a.IssueSession(name)
	if token == "" {
		fail(w, 500, "会话创建失败，请重试")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
		MaxAge:   int(SessionTTL.Seconds()),
	})
	user.Password = ""
	resolved := a.ApplyUserProfile(user)
	// C 端用户一人一个个人租户，首次登录自动创建，保证数据天然隔离。
	if resolved.IsConsumer() {
		if org, err := a.EnsurePersonalTenant(resolved.Name); err == nil && org.ID != resolved.OrgID {
			resolved.OrgID = org.ID
			_ = a.SaveUser(resolved)
		}
	}
	a.Audit(resolved.Name, "auth.login", resolved.Name, resolved.UserType(), resolved.OrgID, r.Context())
	send(w, 200, map[string]any{"user": resolved, "demo": a.Demo, "typeNames": UserTypeNames, "orgRoles": OrgRoleNames})
}

// changePassword 当前登录账号自助改密：必须校验旧密码，改完会话保持有效。
func (a *Handler) changePassword(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	if user.Name == "" || user.Name == "匿名" {
		fail(w, 401, "请先登录")
		return
	}
	var req struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if !read(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.OldPassword) == "" || strings.TrimSpace(req.NewPassword) == "" {
		fail(w, 400, "请填写当前密码与新密码")
		return
	}
	persistent, err := a.ChangePassword(user.Name, req.OldPassword, req.NewPassword)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(user.Name, "auth.password", user.Name, "", user.OrgID, r.Context())
	// persistent=false 表示账号来自 OPENITER_USERS，重启后密码会回到部署配置值。
	send(w, 200, map[string]any{"ok": true, "persistent": persistent})
}

// logout 清除会话与 Cookie。
func (a *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		a.DropSession(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: "", Path: "/", HttpOnly: true, MaxAge: -1, SameSite: http.SameSiteLaxMode})
	send(w, 200, map[string]bool{"ok": true})
}
