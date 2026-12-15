package middleware

import (
	"net/http"
	"strings"

	"daix-be/src/auth"

	"github.com/gin-gonic/gin"
)

const UserIDKey = "user_id"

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
