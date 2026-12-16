package service

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"openiter/internal/store"
)

func newJWTService(t *testing.T, path string) *Service {
	t.Helper()
	state, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return New(state, nil, false, &http.Client{}, context.Background())
}

func TestJWTSignAndResolve(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("OPENITER_JWT_SECRET", "unit-test-secret")
	svc := newJWTService(t, path)
	token := svc.IssueSession("alice")
	if token == "" {
		t.Fatal("签发失败")
	}
	if parts := strings.Split(token, "."); len(parts) != 3 {
		t.Fatalf("不是 JWT 三段式：%s", token)
	}
	if name, ok := svc.ResolveSession(token); !ok || name != "alice" {
		t.Fatalf("解析失败：%q %t", name, ok)
	}
	if _, ok := svc.ResolveSession("garbage"); ok {
		t.Fatal("非法令牌应被拒绝")
	}
}

func TestJWTRejectsTamperedAndExpired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("OPENITER_JWT_SECRET", "unit-test-secret")
	svc := newJWTService(t, path)
	token := svc.IssueSession("bob")
	parts := strings.Split(token, ".")
	parts[2] = parts[2][:len(parts[2])-2] + "xx"
	if _, ok := svc.ResolveSession(strings.Join(parts, ".")); ok {
		t.Fatal("篡改签名的令牌应被拒绝")
	}
	expired, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   "bob",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
	}).SignedString([]byte("unit-test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.ResolveSession(expired); ok {
		t.Fatal("过期令牌应被拒绝")
	}
}

func TestJWTDropSessionRevokesOnlyThatToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("OPENITER_JWT_SECRET", "unit-test-secret")
	svc := newJWTService(t, path)
	first := svc.IssueSession("carol")
	second := svc.IssueSession("carol")
	svc.DropSession(first)
	if _, ok := svc.ResolveSession(first); ok {
		t.Fatal("注销后的令牌应失效")
	}
	if name, ok := svc.ResolveSession(second); !ok || name != "carol" {
		t.Fatal("注销一个令牌不应影响另一个")
	}
}

func TestJWTSecretPersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("OPENITER_JWT_SECRET", "")
	first := newJWTService(t, path)
	token := first.IssueSession("dave")
	second := newJWTService(t, path)
	if name, ok := second.ResolveSession(token); !ok || name != "dave" {
		t.Fatalf("重启后令牌应继续有效：%q %t", name, ok)
	}
}
