package service

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"daix-be/src/auth"
	"daix-be/src/middleware"
	"daix-be/src/repository"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

type UserService struct {
	Users  repository.UserRepository
	Tokens *auth.Tokens
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func readCredentials(c *gin.Context) (credentials, bool) {
	var input credentials
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON credentials"})
		return credentials{}, false
	}
	input.Username = strings.TrimSpace(input.Username)
	if input.Username == "" || utf8.RuneCountInString(input.Username) > 64 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username must contain 1 to 64 characters"})
		return credentials{}, false
	}
	if input.Password == "" || len(input.Password) > 72 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password is required and must not exceed 72 bytes"})
		return credentials{}, false
	}
	return input, true
}

func (s UserService) Register(c *gin.Context) {
	input, ok := readCredentials(c)
	if !ok {
		return
	}
	if utf8.RuneCountInString(input.Password) < 8 || strings.TrimSpace(input.Password) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password must contain at least 8 characters and cannot be blank"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to register user"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	user, err := s.Users.Create(ctx, input.Username, hash)
	if errors.Is(err, repository.ErrUsernameTaken) {
		c.JSON(http.StatusConflict, gin.H{"error": "username already exists"})
		return
	}
	if err != nil {
		userStoreError(c, err)
		return
	}
	c.JSON(http.StatusCreated, user)
}

func (s UserService) Login(c *gin.Context) {
	input, ok := readCredentials(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	id, hash, err := s.Users.Credentials(ctx, input.Username)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		userStoreError(c, err)
		return
	}
	// 用户不存在时也执行同样成本的校验，减少响应耗时差异。
	if errors.Is(err, sql.ErrNoRows) {
		hash = []byte("$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy")
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(input.Password)) != nil || err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid username or password"})
		return
	}
	token, err := s.Tokens.Issue(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to issue token"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{
		"access_token": token,
		"token_type":   "Bearer",
		"expires_in":   int(auth.Lifetime.Seconds()),
	})
}

func (s UserService) Me(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	user, err := s.Users.ByID(ctx, c.GetUint64(middleware.UserIDKey))
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "user no longer exists"})
		return
	}
	if err != nil {
		userStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, user)
}

func userStoreError(c *gin.Context, err error) {
	log.Printf("user storage: %v", err)
	c.JSON(http.StatusServiceUnavailable, gin.H{"error": "user storage unavailable"})
}
