package service_test

import (
	"crypto/rand"
	"encoding/json"
	"testing"

	"daix-be/src/auth"
	"daix-be/src/repository"
	"daix-be/src/router"
)

func TestCreditMySQL(t *testing.T) {
	db := testMySQL(t)
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"CREATE TEMPORARY TABLE account_template LIKE credit_account",
		"CREATE TEMPORARY TABLE credit_account LIKE account_template",
		"CREATE TEMPORARY TABLE ledger_template LIKE credit_ledger",
		"CREATE TEMPORARY TABLE credit_ledger LIKE ledger_template",
		"INSERT INTO credit_account (user_id, balance) VALUES (101, 90), (102, 50), (103, 0)",
		`INSERT INTO credit_ledger (id, user_id, operator_id, request_id, amount, balance_after)
		 VALUES (1, 101, 100, 'A', 100, 100), (2, 101, 100, 'B', -10, 90), (3, 102, 100, 'C', 50, 50)`,
	} {
		if _, err := conn.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.ExecContext(t.Context(), "INSERT INTO credit_ledger (user_id, operator_id, request_id, amount, balance_after) VALUES (102, 100, 'A', 10, 60)"); err == nil {
		t.Fatal("duplicate request accepted")
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	tokens, err := auth.NewTokens(rand.Text() + rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	token, err := tokens.Issue(101)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := tokens.Issue(103)
	if err != nil {
		t.Fatal(err)
	}
	request := testRequest(t, router.New(nil, db, tokens))
	request("GET", "/credits/balance", "", "", 401)
	request("GET", "/credits/ledger", "", "", 401)
	request("GET", "/credits/ledger?before_id=0", "", token, 400)
	request("GET", "/credits/ledger?before_id=abc", "", token, 400)
	if got := string(request("GET", "/credits/balance?user_id=102", "", token, 200)); got != `{"balance":90}` {
		t.Fatalf("unexpected balance: %s", got)
	}
	if got := string(request("GET", "/credits/ledger", "", empty, 200)); got != "[]" {
		t.Fatalf("unexpected initial ledger: %s", got)
	}
	var entries []repository.CreditEntry
	if err := json.Unmarshal(request("GET", "/credits/ledger?user_id=102", "", token, 200), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].ID != 2 || entries[0].OperatorID != 100 || entries[0].Amount != -10 ||
		entries[0].BalanceAfter != 90 || entries[0].CreatedAt.IsZero() || entries[1].ID != 1 {
		t.Fatalf("unexpected ledger: %+v", entries)
	}
	if err := json.Unmarshal(request("GET", "/credits/ledger?before_id=2", "", token, 200), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].ID != 1 || entries[0].Amount != 100 {
		t.Fatalf("unexpected next page: %+v", entries)
	}
}

func TestCreditAccountRollbackMySQL(t *testing.T) {
	db := testMySQL(t)
	// 临时账户表拒绝所有有效用户 ID，模拟开户失败。
	for _, statement := range []string{
		"CREATE TEMPORARY TABLE user_template LIKE `user`",
		"CREATE TEMPORARY TABLE `user` LIKE user_template",
		"CREATE TEMPORARY TABLE credit_account (user_id BIGINT UNSIGNED NOT NULL CHECK (user_id = 0))",
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	tokens, err := auth.NewTokens(rand.Text() + rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	request := testRequest(t, router.New(nil, db, tokens))
	request("POST", "/auth/register", `{"username":"Alice","password":"test-secret"}`, "", 503)
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM `user`").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("registration was not rolled back")
	}
}
