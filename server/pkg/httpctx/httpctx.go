package httpctx

import (
	"context"
	"net/http"

	"openiter/internal/model"
)

// UserKey 是 request context 中当前用户的键。
type UserKey struct{}

// WithUser 把当前用户注入请求上下文。
func WithUser(r *http.Request, user model.User) *http.Request {
	return r.WithContext(contextWithValue(r, user))
}

func contextWithValue(r *http.Request, user model.User) context.Context {
	return context.WithValue(r.Context(), UserKey{}, user)
}

// Actor 返回请求上下文中的当前用户。
func Actor(r *http.Request) model.User {
	user, _ := r.Context().Value(UserKey{}).(model.User)
	return user
}
