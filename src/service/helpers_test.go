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

func setupRunTables(t *testing.T, db *sql.DB) {
	t.Helper()
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"CREATE TEMPORARY TABLE tmp_account LIKE credit_account",
		"CREATE TEMPORARY TABLE credit_account LIKE tmp_account",
		"CREATE TEMPORARY TABLE tmp_ledger LIKE credit_ledger",
		"CREATE TEMPORARY TABLE credit_ledger LIKE tmp_ledger",
		"CREATE TEMPORARY TABLE tmp_run LIKE agent_run",
		"CREATE TEMPORARY TABLE agent_run LIKE tmp_run",
		"INSERT INTO credit_account (user_id, balance) VALUES (101, 10), (102, 9)",
	} {
		if _, err := conn.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
}
