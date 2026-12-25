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
	setupRunTables(t, db)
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
	tasks, err := credits.PendingRefunds(t.Context(), "")
	if err != nil || len(tasks) != 1 || tasks[0].WorkflowID != run.workflowID || tasks[0].Status != "running" {
		t.Fatalf("unexpected refund tasks: %+v, %v", tasks, err)
	}
	run.finish <- nil
	request("GET", "/agent/streams/run-1", "", owner, 200)
	if tasks, err := credits.PendingRefunds(t.Context(), ""); err != nil || len(tasks) != 0 {
		t.Fatalf("completed run still pending: %+v, %v", tasks, err)
	}
}
