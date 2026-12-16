package model

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// InviteTTL 是邀请链接的有效期：过期后需要重新生成。
const InviteTTL = 7 * 24 * time.Hour

// Invite 是一次性邀请：管理员生成链接，被邀请人自己设置密码后加入租户。
// 密码不经过管理员，也不落盘，只有被邀请人知道。
type Invite struct {
	Token     string    `json:"token"`
	Name      string    `json:"name,omitempty"` // 预填用户名；为空表示接受时自填
	Role      string    `json:"role"`
	Type      string    `json:"type,omitempty"`
	OrgID     string    `json:"orgId,omitempty"`
	CreatedBy string    `json:"createdBy,omitempty"`
	Created   time.Time `json:"created"`
	Expires   time.Time `json:"expires"`
	UsedAt    time.Time `json:"usedAt,omitempty"`
	UsedBy    string    `json:"usedBy,omitempty"`
	Revoked   bool      `json:"revoked,omitempty"`
}

// NewInvite 生成一次性邀请令牌。
func NewInvite(name, role, kind, orgID, createdBy string) Invite {
	buffer := make([]byte, 24)
	token := ""
	if _, err := rand.Read(buffer); err == nil {
		token = hex.EncodeToString(buffer)
	}
	now := time.Now().UTC()
	return Invite{
		Token:     token,
		Name:      name,
		Role:      role,
		Type:      kind,
		OrgID:     orgID,
		CreatedBy: createdBy,
		Created:   now,
		Expires:   now.Add(InviteTTL),
	}
}

// Valid 判断邀请是否还能使用（未撤销、未过期、未使用）。
func (i Invite) Valid(now time.Time) bool {
	if i.Token == "" || i.Revoked || !i.UsedAt.IsZero() {
		return false
	}
	return now.Before(i.Expires)
}

// Status 返回展示用状态：pending / used / expired / revoked。
func (i Invite) Status(now time.Time) string {
	switch {
	case i.Revoked:
		return "revoked"
	case !i.UsedAt.IsZero():
		return "used"
	case !now.Before(i.Expires):
		return "expired"
	}
	return "pending"
}
