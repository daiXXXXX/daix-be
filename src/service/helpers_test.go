package service_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"daix-be/src/database"

	"github.com/joho/godotenv"
)

func testMySQL(t *testing.T) *sql.DB {
	t.Helper()
	if os.Getenv("TEST_AUTH_MYSQL") != "1" {
		t.Skip("设置 TEST_AUTH_MYSQL=1 后运行本机 MySQL 集成测试")
	}
	env, err := godotenv.Read("../../.env")
	if err != nil {
		t.Fatal("无法读取项目 .env")
	}
	db, err := database.OpenMySQL(env["MYSQL_DSN"])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	// 在同一连接内用临时表遮蔽业务表，断开连接后由 MySQL 自动清理。
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)
	return db
}

func testRequest(t *testing.T, router http.Handler) func(string, string, string, string, int) []byte {
	return func(method, path, body, bearer string, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s returned %d, want %d", path, w.Code, want)
		}
		if strings.Contains(w.Body.String(), "password_hash") || strings.Contains(w.Body.String(), "test-secret") {
			t.Fatal("credentials exposed in response")
		}
		return w.Body.Bytes()
	}
}
