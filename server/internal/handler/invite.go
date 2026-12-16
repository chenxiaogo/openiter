package handler

import (
	"net/http"
	"os"
	"strings"
	"time"
)

// PublicBaseURL 返回对外可访问的根地址，用于拼邀请链接。
func (a *Handler) PublicBaseURL() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("OPENITER_PUBLIC_URL")), "/")
}

// inviteView 是管理端看到的邀请记录，附带可复制的链接路径与状态。
type inviteView struct {
	Invite
	Status    string `json:"status"`
	Link      string `json:"link"`
	ExpiresIn int    `json:"expiresInDays"`
}

func (a *Handler) inviteLink(token string) string {
	base := a.PublicBaseURL()
	if base == "" {
		return "/#/invite/" + token
	}
	return base + "/#/invite/" + token
}

// createInvite 生成邀请链接：管理员只给用户名与角色，密码由被邀请人自己设置。
func (a *Handler) createInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		Role string `json:"role"`
		Type string `json:"type"`
	}
	if !read(w, r, &req) {
		return
	}
	invite, err := a.CreateInvite(actor(r), r.PathValue("id"), req.Name, req.Role, req.Type)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "invite.create", invite.Token, invite.Name+"@"+invite.OrgID, invite.OrgID, r.Context())
	send(w, 200, inviteView{Invite: invite, Status: invite.Status(time.Now()), Link: a.inviteLink(invite.Token), ExpiresIn: int(time.Until(invite.Expires).Hours() / 24)})
}

// listInvites 返回租户的邀请记录与状态。
func (a *Handler) listInvites(w http.ResponseWriter, r *http.Request) {
	items, err := a.ListInvites(actor(r), r.PathValue("id"))
	if err != nil {
		fail(w, 403, err.Error())
		return
	}
	now := time.Now()
	views := make([]inviteView, 0, len(items))
	for _, invite := range items {
		views = append(views, inviteView{
			Invite:    invite,
			Status:    invite.Status(now),
			Link:      a.inviteLink(invite.Token),
			ExpiresIn: int(time.Until(invite.Expires).Hours() / 24),
		})
	}
	send(w, 200, views)
}

// revokeInvite 撤销未使用的邀请链接。
func (a *Handler) revokeInvite(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if err := a.RevokeInvite(actor(r), token); err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "invite.revoke", token, "", "", r.Context())
	send(w, 200, map[string]bool{"ok": true})
}

// publicInvite 供被邀请人打开链接时读取邀请信息（无需登录）。
func (a *Handler) publicInvite(w http.ResponseWriter, r *http.Request) {
	preview, err := a.InvitePreview(r.PathValue("token"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	send(w, 200, preview)
}

// acceptInvite 被邀请人设置密码并加入租户，成功后直接登录。
func (a *Handler) acceptInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if !read(w, r, &req) {
		return
	}
	token := r.PathValue("token")
	user, err := a.AcceptInvite(token, req.Name, req.Password)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	sessionToken := a.IssueSession(user.Name)
	if sessionToken == "" {
		fail(w, 500, "会话创建失败，请用账号密码登录")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
		MaxAge:   int(SessionTTL.Seconds()),
	})
	a.RecordLogin(user.Name)
	resolved := a.ApplyUserProfile(user)
	resolved.Password = ""
	a.Audit(user.Name, "invite.accept", token, resolved.UserType(), resolved.OrgID, r.Context())
	send(w, 200, map[string]any{"user": resolved, "demo": a.Demo})
}

// batchMembers 批量调整成员角色或移出成员。
func (a *Handler) batchMembers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Names  []string `json:"names"`
		Role   string   `json:"role"`
		Remove bool     `json:"remove"`
	}
	if !read(w, r, &req) {
		return
	}
	changed, err := a.BatchUpdateMembers(actor(r), r.PathValue("id"), req.Names, req.Role, req.Remove)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "org.members.batch", r.PathValue("id"), req.Role, r.PathValue("id"), r.Context())
	send(w, 200, map[string]any{"ok": true, "changed": changed})
}
