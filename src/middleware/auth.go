package middleware

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"daix-be/src/auth"
	"daix-be/src/repository"

	"github.com/gin-gonic/gin"
)

const UserIDKey = "user_id"

type userReader interface {
	ByID(context.Context, uint64) (repository.User, error)
}

func RequireLogin(tokens *auth.Tokens) gin.HandlerFunc {
	return func(c *gin.Context) {
		fields := strings.Fields(c.GetHeader("Authorization"))
		if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
			id, err := tokens.UserID(fields[1])
			if err == nil {
				c.Set(UserIDKey, id)
				c.Next()
				return
			}
		}
		c.Header("WWW-Authenticate", "Bearer")
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or missing token"})
	}
}

// RequireAdmin 在 RequireLogin 之后使用，每次请求都按当前角色鉴权。
func RequireAdmin(users userReader) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetUint64(UserIDKey)
		if id == 0 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or missing token"})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		user, err := users.ByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "user no longer exists"})
			return
		}
		if err != nil {
			log.Printf("user storage: %v", err)
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "user storage unavailable"})
			return
		}
		if user.Role != repository.RoleAdmin {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "admin role required"})
			return
		}
		c.Next()
	}
}
