package middleware

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

var callbackRunID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func RequireAgentCallback(token string) gin.HandlerFunc {
	key, err := hex.DecodeString(token)
	configured := err == nil && len(key) == 32 && !bytes.Equal(key, make([]byte, 32))
	return func(c *gin.Context) {
		if !configured {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "agent callback authentication not configured"})
			return
		}
		req := c.Request
		if !callbackRunID.MatchString(c.Param("runID")) || req.URL.RawQuery != "" {
			c.AbortWithStatus(http.StatusBadRequest)
			return
		}
		stamp := req.Header.Get("X-Agent-Timestamp")
		seconds, timeErr := strconv.ParseInt(stamp, 10, 64)
		signature, sigErr := hex.DecodeString(req.Header.Get("X-Agent-Signature"))
		now := time.Now().Unix()
		if len(req.Header.Values("X-Agent-Timestamp")) != 1 || len(req.Header.Values("X-Agent-Signature")) != 1 ||
			timeErr != nil || seconds < now-10 || seconds > now+10 || sigErr != nil || len(signature) != sha256.Size {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, req.Body, 1<<20))
		if err != nil {
			c.AbortWithStatus(http.StatusRequestEntityTooLarge)
			return
		}
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(req.Method + "\n" + req.URL.Path + "\n" + stamp + "\n"))
		mac.Write(body)
		if !hmac.Equal(signature, mac.Sum(nil)) {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		c.Next()
	}
}
