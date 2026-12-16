package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// SessionTTL 是浏览器登录令牌的有效期；过期后需要重新登录。
const SessionTTL = 12 * time.Hour

func (s *Service) jwtKey(token *jwt.Token) (any, error) {
	if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
		return nil, errors.New("unexpected signing method")
	}
	return s.jwtSecret, nil
}

// IssueSession 为账号签发 HS256 JWT（sub=账号，jti 用于注销）。
// 令牌无状态，服务重启后仍有效；密钥来自部署环境变量或 SQLite 持久化配置。
func (s *Service) IssueSession(name string) string {
	now := time.Now()
	claims := jwt.RegisteredClaims{
		Subject:   name,
		ID:        randomToken(),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(SessionTTL)),
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.jwtSecret)
	if err != nil {
		return ""
	}
	s.cleanRevoked(now)
	return signed
}

// ResolveSession 校验签名与过期时间，返回令牌对应的用户名。
func (s *Service) ResolveSession(token string) (string, bool) {
	if strings.TrimSpace(token) == "" {
		return "", false
	}
	claims := &jwt.RegisteredClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, s.jwtKey)
	if err != nil || !parsed.Valid || claims.Subject == "" {
		return "", false
	}
	if _, blocked := s.revokedSessions.Load(claims.ID); blocked {
		return "", false
	}
	return claims.Subject, true
}

// DropSession 注销单个令牌：JWT 本身无法收回，按 jti 记入内存黑名单。
func (s *Service) DropSession(token string) {
	claims := &jwt.RegisteredClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, s.jwtKey)
	if err != nil || !parsed.Valid || claims.ID == "" {
		return
	}
	expires := time.Now().Add(SessionTTL)
	if claims.ExpiresAt != nil {
		expires = claims.ExpiresAt.Time
	}
	s.revokedSessions.Store(claims.ID, expires)
}

func (s *Service) cleanRevoked(now time.Time) {
	s.revokedSessions.Range(func(key, value any) bool {
		if expires, ok := value.(time.Time); ok && now.After(expires) {
			s.revokedSessions.Delete(key)
		}
		return true
	})
}

// loginAttempt 记录失败次数，防止简单暴力破解。
type loginAttempt struct {
	failures int
	blocked  time.Time
	mu       sync.Mutex
}

func (s *Service) AllowLogin(name string) bool {
	value, _ := s.loginGuard.LoadOrStore(name, &loginAttempt{})
	attempt := value.(*loginAttempt)
	attempt.mu.Lock()
	defer attempt.mu.Unlock()
	return time.Now().After(attempt.blocked)
}

func (s *Service) RecordLoginFailure(name string) {
	value, _ := s.loginGuard.LoadOrStore(name, &loginAttempt{})
	attempt := value.(*loginAttempt)
	attempt.mu.Lock()
	defer attempt.mu.Unlock()
	attempt.failures++
	if attempt.failures >= 5 {
		attempt.blocked = time.Now().Add(time.Minute)
		attempt.failures = 0
	}
}

func (s *Service) ClearLoginFailures(name string) {
	s.loginGuard.Delete(name)
}

func randomToken() string {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return ""
	}
	return hex.EncodeToString(buffer)
}
