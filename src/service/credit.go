package service

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"daix-be/src/middleware"
	"daix-be/src/repository"

	"github.com/gin-gonic/gin"
)

type CreditService struct {
	Credits repository.CreditRepository
}

type grantInput struct {
	UserID    uint64 `json:"user_id"`
	Amount    int64  `json:"amount"`
	RequestID string `json:"request_id"`
}

func (s CreditService) Grant(c *gin.Context) {
	var input grantInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid credit grant"})
		return
	}
	if input.UserID == 0 || input.Amount <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id and amount must be positive integers"})
		return
	}
	input.RequestID = strings.TrimSpace(input.RequestID)
	if input.RequestID == "" || utf8.RuneCountInString(input.RequestID) > 128 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "request_id must contain 1 to 128 characters"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	grant, err := s.Credits.Grant(ctx, input.UserID, c.GetUint64(middleware.UserIDKey), input.Amount, input.RequestID)
	if errors.Is(err, repository.ErrCreditRequestConflict) || errors.Is(err, repository.ErrCreditOverflow) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		creditError(c, err)
		return
	}
	c.JSON(http.StatusOK, grant)
}

func (s CreditService) Balance(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	balance, err := s.Credits.Balance(ctx, c.GetUint64(middleware.UserIDKey))
	if err != nil {
		creditError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"balance": balance})
}

func (s CreditService) Ledger(c *gin.Context) {
	var beforeID uint64
	if value, ok := c.GetQuery("before_id"); ok {
		var err error
		beforeID, err = strconv.ParseUint(value, 10, 64)
		if err != nil || beforeID == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid before_id"})
			return
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	entries, err := s.Credits.Ledger(ctx, c.GetUint64(middleware.UserIDKey), beforeID)
	if err != nil {
		creditError(c, err)
		return
	}
	c.JSON(http.StatusOK, entries)
}

func creditError(c *gin.Context, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "credit account not found"})
		return
	}
	log.Printf("credit storage %s %s: %v", c.Request.Method, c.FullPath(), err)
	c.JSON(http.StatusServiceUnavailable, gin.H{"error": "credit storage unavailable"})
}
