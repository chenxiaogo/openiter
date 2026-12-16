package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/service"
	"openiter/internal/store"
)

func TestJWLLoginEndToEnd(t *testing.T) {
	t.Setenv("OPENITER_JWT_SECRET", "e2e-secret")
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := &Handler{Service: service.New(state, map[string]User{
		"tester": {Name: "tester", Password: "secret", Role: "member", Space: "测试空间"},
	}, false, &http.Client{}, context.Background())}
	router := app.Routes()

	loginReq := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"username":"tester","password":"secret"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("登录失败：%d %s", loginRec.Code, loginRec.Body.String())
	}
	var token string
	for _, cookie := range loginRec.Result().Cookies() {
		if cookie.Name == sessionCookieName {
			token = cookie.Value
		}
	}
	if parts := strings.Split(token, "."); len(parts) != 3 {
		t.Fatalf("登录 Cookie 应是 JWT 三段式：%q", token)
	}

	sessionReq := httptest.NewRequest(http.MethodGet, "/api/session", nil)
	sessionReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
	sessionRec := httptest.NewRecorder()
	router.ServeHTTP(sessionRec, sessionReq)
	if sessionRec.Code != http.StatusOK {
		t.Fatalf("JWT Cookie 应能通过鉴权：%d %s", sessionRec.Code, sessionRec.Body.String())
	}

	badReq := httptest.NewRequest(http.MethodGet, "/api/session", nil)
	badReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token[:len(token)-2] + "xx"})
	badRec := httptest.NewRecorder()
	router.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("篡改后的 JWT 应被拒绝：%d", badRec.Code)
	}
}
