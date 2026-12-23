package middleware_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http/httptest"
	"testing"

	"daix-be/src/auth"
	"daix-be/src/middleware"
	"daix-be/src/repository"

	"github.com/gin-gonic/gin"
)

type testUsers struct {
	user repository.User
	err  error
}

func (s *testUsers) ByID(_ context.Context, id uint64) (repository.User, error) {
	if id != s.user.ID {
		return repository.User{}, sql.ErrNoRows
	}
	return s.user, s.err
}

func TestRequireAdmin(t *testing.T) {
	tokens, err := auth.NewTokens(rand.Text() + rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	token, err := tokens.Issue(42)
	if err != nil {
		t.Fatal(err)
	}
	users := &testUsers{user: repository.User{ID: 42, Username: "demo"}}
	router := gin.New()
	called := false
	router.GET("/admin", middleware.RequireLogin(tokens), middleware.RequireAdmin(users), func(c *gin.Context) {
		called = true
		c.Status(204)
	})

	// 始终使用同一枚令牌，验证降级后下次请求立即失去权限。
	for _, tc := range []struct {
		name  string
		token string
		role  string
		err   error
		want  int
	}{
		{"未登录", "", "admin", nil, 401},
		{"普通用户", token, "user", nil, 403},
		{"管理员", token, "admin", nil, 204},
		{"降级", token, "user", nil, 403},
		{"未知角色", token, "unknown", nil, 403},
		{"用户不存在", token, "", sql.ErrNoRows, 401},
		{"查询失败", token, "admin", errors.New("database unavailable"), 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			users.user.Role, users.err = tc.role, tc.err
			req := httptest.NewRequest("GET", "/admin", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want || called != (tc.want == 204) {
				t.Fatalf("status = %d, want %d, handler called = %v", w.Code, tc.want, called)
			}
		})
	}
}
