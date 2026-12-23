package service

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"daix-be/src/middleware"
	"daix-be/src/repository"

	"github.com/gin-gonic/gin"
)

type CreditService struct {
	Credits repository.CreditRepository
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
