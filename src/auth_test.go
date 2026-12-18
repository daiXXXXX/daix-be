package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"daix-be/src/auth"
	"daix-be/src/database"

	"github.com/joho/godotenv"
	"golang.org/x/crypto/bcrypt"
)

func TestAuthNotConfigured(t *testing.T) {
	router := newRouter(nil, nil, nil)
	for path, want := range map[string]int{"/health": 200, "/user/me": 503} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s returned %d, want %d", path, w.Code, want)
		}
	}
}

func testMySQL(t *testing.T) *sql.DB {
	t.Helper()
	if os.Getenv("TEST_AUTH_MYSQL") != "1" {
		t.Skip("设置 TEST_AUTH_MYSQL=1 后运行本机 MySQL 集成测试")
	}
	env, err := godotenv.Read("../.env")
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

func TestAuthMySQL(t *testing.T) {
	db := testMySQL(t)
	ddl, err := os.ReadFile("database/sql/002_create_user.sql")
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "CREATE TABLE IF NOT EXISTS `user`"
	definition, ok := strings.CutPrefix(string(ddl), prefix)
	if !ok {
		t.Fatal("无法从建表脚本提取用户表定义")
	}
	if _, err := db.Exec("CREATE TEMPORARY TABLE `user`" + definition); err != nil {
		t.Fatal(err)
	}
	tokens, err := auth.NewTokens(rand.Text() + rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	request := testRequest(t, newRouter(nil, db, tokens))

	const credentials = `{"username":"Alice","password":"test-secret"}`
	request("POST", "/auth/register", `{"username":"Alice","password":"short"}`, "", 400)
	request("POST", "/auth/register", credentials, "", 201)
	request("POST", "/auth/register", strings.ToLower(credentials), "", 409)
	var hash []byte
	if err := db.QueryRow("SELECT password_hash FROM `user` WHERE username = ?", "Alice").Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword(hash, []byte("test-secret")); err != nil {
		t.Fatal(err)
	}
	request("POST", "/auth/login", `{"username":"Alice","password":"wrong"}`, "", 401)
	request("POST", "/auth/login", `{"username":"Bob","password":"test-secret"}`, "", 401)
	request("GET", "/user/me", "", "", 401)
	request("GET", "/user/me", "", "invalid", 401)
	var login struct {
		Token string `json:"access_token"`
	}
	if err := json.Unmarshal(request("POST", "/auth/login", credentials, "", 200), &login); err != nil {
		t.Fatal(err)
	}
	var profile struct {
		ID       uint64
		Username string
	}
	if err := json.Unmarshal(request("GET", "/user/me", "", login.Token, 200), &profile); err != nil {
		t.Fatal(err)
	}
	if profile.ID == 0 || profile.Username != "Alice" {
		t.Fatal("unexpected user profile")
	}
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
