package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// LocalUser 是平台内创建的账号（不依赖环境变量），密码只存加盐哈希。
// 同名时环境变量账号优先，本地账号作为补充，避免升级后覆盖运维配置。
type LocalUser struct {
	Name    string    `json:"name"`
	Salt    string    `json:"salt"`
	Hash    string    `json:"hash"`
	Role    string    `json:"role"`
	Type    string    `json:"type,omitempty"`
	OrgID   string    `json:"orgId,omitempty"`
	Space   string    `json:"space,omitempty"`
	Active  bool      `json:"active,omitempty"`
	Created time.Time `json:"created"`
}

const passwordRounds = 20000

// HashPassword 用加盐 SHA-256 迭代派生，避免明文落盘；本地单机场景足够。
func HashPassword(password, salt string) string {
	sum := sha256.Sum256([]byte(salt + ":" + password))
	for i := 0; i < passwordRounds; i++ {
		sum = sha256.Sum256(sum[:])
	}
	return hex.EncodeToString(sum[:])
}

func randomHex(bytesLen int) string {
	buffer := make([]byte, bytesLen)
	if _, err := rand.Read(buffer); err != nil {
		return ""
	}
	return hex.EncodeToString(buffer)
}

// NewLocalUser 生成带随机会话盐与密码哈希的本地账号。
func NewLocalUser(name, password, role, kind, orgID, space string) LocalUser {
	salt := randomHex(16)
	if salt == "" {
		salt = time.Now().Format(time.RFC3339Nano)
	}
	return LocalUser{
		Name:    strings.TrimSpace(name),
		Salt:    salt,
		Hash:    HashPassword(password, salt),
		Role:    role,
		Type:    kind,
		OrgID:   orgID,
		Space:   space,
		Active:  true,
		Created: time.Now().UTC(),
	}
}

// Verify 校验密码是否匹配。
func (u LocalUser) Verify(password string) bool {
	if u.Hash == "" {
		return false
	}
	return HashPassword(password, u.Salt) == u.Hash
}

// ToUser 把本地账号转成运行期用户：密码留空，鉴权统一走 VerifyPassword。
func (u LocalUser) ToUser() User {
	return User{
		Name:   u.Name,
		Role:   u.Role,
		Type:   u.Type,
		OrgID:  u.OrgID,
		Space:  u.Space,
		Active: u.Active,
	}
}
