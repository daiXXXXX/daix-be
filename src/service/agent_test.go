package service_test

import (
	"crypto/rand"
	"testing"

	"daix-be/src/auth"
	"daix-be/src/repository"
	"daix-be/src/router"
)

func TestRunBillingMySQL(t *testing.T) {
	db := testMySQL(t)
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"CREATE TEMPORARY TABLE tmp_account LIKE credit_account",
		"CREATE TEMPORARY TABLE credit_account LIKE tmp_account",
		"CREATE TEMPORARY TABLE tmp_ledger LIKE credit_ledger",
		"CREATE TEMPORARY TABLE credit_ledger LIKE tmp_ledger",
		"INSERT INTO credit_account (user_id, balance) VALUES (101, 10), (102, 9)",
	} {
		if _, err := conn.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	tokens, err := auth.NewTokens(rand.Text() + rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	owner, err := tokens.Issue(101)
	if err != nil {
		t.Fatal(err)
	}
	other, err := tokens.Issue(102)
	if err != nil {
		t.Fatal(err)
	}
	run := &testRun{finish: make(chan error)}
	defer close(run.finish)
	request := testRequest(t, router.New(streamClient{run: run}, db, tokens))
	const body = `{"prompt":"hello","user_id":102}`
	request("POST", "/agent/runs", body, "", 401)
	request("POST", "/agent/runs", body, other, 402)
	request("POST", "/agent/runs", `{"prompt":" "}`, owner, 400)
	if run.workflowID != "" {
		t.Fatal("invalid request started a workflow")
	}
	request("POST", "/agent/runs", body, owner, 202)
	request("POST", "/agent/runs", body, owner, 402)
	request("GET", "/agent/runs/"+run.workflowID, "", other, 404)
	request("GET", "/agent/streams/run-1", "", other, 404)

	credits := repository.CreditRepository{DB: db}
	if err := credits.CheckRunOwner(t.Context(), run.workflowID, 101); err != nil {
		t.Fatal(err)
	}
	entries, err := credits.Ledger(t.Context(), 101, 0)
	if err != nil || len(entries) != 1 || entries[0].Type != "consume" || entries[0].Amount != -10 || entries[0].BalanceAfter != 0 {
		t.Fatalf("unexpected ledger: %+v, %v", entries, err)
	}
}
