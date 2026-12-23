package service_test

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"daix-be/src/auth"
	"daix-be/src/repository"
	"daix-be/src/router"

	"golang.org/x/crypto/bcrypt"
)

func TestAuthMySQL(t *testing.T) {
	db := testMySQL(t)
	ddl, err := os.ReadFile("../database/sql/002_create_user.sql")
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "CREATE TABLE IF NOT EXISTS `user`"
	definition, ok := strings.CutPrefix(string(ddl), prefix)
	if !ok {
		t.Fatal("无法从建表脚本提取用户表定义")
	}
	migration, err := os.ReadFile("../database/sql/004_add_user_role.sql")
	if err != nil {
		t.Fatal(err)
	}
	// 固定连接，确保迁移只作用于这次测试的临时表。
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(t.Context(), "CREATE TEMPORARY TABLE `user`"+definition); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(t.Context(), string(migration)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(t.Context(), "CREATE TEMPORARY TABLE account_template LIKE credit_account"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(t.Context(), "CREATE TEMPORARY TABLE credit_account LIKE account_template"); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	tokens, err := auth.NewTokens(rand.Text() + rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	request := testRequest(t, router.New(nil, db, tokens))

	const credentials = `{"username":"Alice","password":"test-secret"}`
	request("POST", "/auth/register", `{"username":"Alice","password":"short"}`, "", 400)
	var registered repository.User
	if err := json.Unmarshal(request("POST", "/auth/register", `{"username":"Alice","password":"test-secret","role":"admin"}`, "", 201), &registered); err != nil {
		t.Fatal(err)
	}
	if registered.Role != "user" {
		t.Fatal("registration must assign the user role")
	}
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
		Role     string
	}
	if err := json.Unmarshal(request("GET", "/user/me", "", login.Token, 200), &profile); err != nil {
		t.Fatal(err)
	}
	if profile.ID == 0 || profile.Username != "Alice" || profile.Role != "user" {
		t.Fatal("unexpected user profile")
	}
	if got := string(request("GET", "/credits/balance", "", login.Token, 200)); got != `{"balance":0}` {
		t.Fatalf("unexpected initial balance: %s", got)
	}
}
