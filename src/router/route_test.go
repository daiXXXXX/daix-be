package router

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func checkStatus(t *testing.T, router http.Handler, path string, want int) {
	t.Helper()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	if w.Code != want {
		t.Errorf("%s returned %d, want %d", path, w.Code, want)
	}
}

func TestAuthNotConfigured(t *testing.T) {
	router := New(nil, nil, nil)
	checkStatus(t, router, "/health", 200)
	checkStatus(t, router, "/user/me", 503)
}

func TestPanicLogging(t *testing.T) {
	var logs bytes.Buffer
	previous := gin.DefaultErrorWriter
	gin.DefaultErrorWriter = &logs
	t.Cleanup(func() { gin.DefaultErrorWriter = previous })
	router := New(nil, nil, nil)
	router.GET("/test-panic", func(c *gin.Context) { panic("test panic") })
	checkStatus(t, router, "/test-panic", 500)
	if !bytes.Contains(logs.Bytes(), []byte("test panic")) || !bytes.Contains(logs.Bytes(), []byte("route_test.go")) {
		t.Fatal("missing panic or stack trace")
	}
	checkStatus(t, router, "/health", 200)
}
