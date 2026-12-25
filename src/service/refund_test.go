package service_test

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"daix-be/src/auth"
	"daix-be/src/repository"
	"daix-be/src/router"
	"daix-be/src/service"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
)

func TestRefundMySQL(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   enumspb.WorkflowExecutionStatus
		startErr error
		refund   bool
	}{
		{"执行失败", enumspb.WORKFLOW_EXECUTION_STATUS_FAILED, nil, true},
		{"工作流超时", enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT, nil, true},
		{"本地等待超时", enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, nil, false},
		{"结果解码失败", enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED, nil, false},
		{"已取消", enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED, nil, false},
		{"已终止", enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED, nil, false},
		{"明确拒绝", 0, serviceerror.NewInvalidArgument("invalid workflow"), true},
		{"提交结果未知", 0, context.DeadlineExceeded, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testMySQL(t)
			setupRunTables(t, db)
			tokens, err := auth.NewTokens(rand.Text() + rand.Text())
			if err != nil {
				t.Fatal(err)
			}
			token, err := tokens.Issue(101)
			if err != nil {
				t.Fatal(err)
			}
			run := &testRun{finish: make(chan error, 1)}
			run.finish <- context.DeadlineExceeded
			request := testRequest(t, router.New(streamClient{run: run, status: tc.status, startErr: tc.startErr}, db, tokens))
			const body = `{"prompt":"hello"}`
			if tc.startErr != nil {
				request("POST", "/agent/runs", body, token, 503)
			} else {
				request("POST", "/agent/runs", body, token, 202)
				request("GET", "/agent/streams/run-1", "", token, 200)
			}
			credits := repository.CreditRepository{DB: db}
			balance, err := credits.Balance(t.Context(), 101)
			if err != nil || (tc.refund && balance != 10) || (!tc.refund && balance != 0) {
				t.Fatalf("unexpected balance %d: %v", balance, err)
			}
			if err := credits.RefundRun(t.Context(), run.workflowID); err != nil {
				t.Fatal(err)
			}
			entries, err := credits.Ledger(t.Context(), 101, 0)
			if err != nil {
				t.Fatal(err)
			}
			if tc.refund {
				if len(entries) != 2 || entries[0].Type != "refund" || entries[0].Amount != 10 || entries[0].BalanceAfter != 10 {
					t.Fatalf("unexpected refund: %+v", entries)
				}
			} else if len(entries) != 1 || entries[0].Amount != -10 {
				t.Fatalf("unexpected ledger: %+v", entries)
			}
		})
	}
}

func TestRetryRefundMySQL(t *testing.T) {
	db := testMySQL(t)
	setupRunTables(t, db)
	credits := repository.CreditRepository{DB: db}
	if err := credits.ChargeRun(t.Context(), "retry", 101); err != nil {
		t.Fatal(err)
	}
	// 流水写入失败时，余额回滚，任务保留以便后台重试。
	if _, err := db.Exec("ALTER TABLE credit_ledger ADD CONSTRAINT fail_refund CHECK (entry_type <> 'refund')"); err != nil {
		t.Fatal(err)
	}
	if err := credits.SetRunStatus(t.Context(), "retry", "run-1", "failed"); err == nil {
		t.Fatal("expected refund failure")
	}
	if balance, err := credits.Balance(t.Context(), 101); err != nil || balance != 0 {
		t.Fatalf("balance %d: %v", balance, err)
	}
	if _, err := db.Exec("ALTER TABLE credit_ledger DROP CHECK fail_refund"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); service.ReconcileRefunds(ctx, nil, credits) }()
	for ctx.Err() == nil {
		tasks, err := credits.PendingRefunds(ctx, "")
		if err == nil && len(tasks) == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if err := credits.ChargeRun(t.Context(), "retry", 101); err == nil || errors.Is(err, repository.ErrInsufficientCredits) {
		t.Fatal("expected duplicate task registration to roll back")
	}
	if balance, err := credits.Balance(t.Context(), 101); err != nil || balance != 10 {
		t.Fatalf("balance %d: %v", balance, err)
	}
}
