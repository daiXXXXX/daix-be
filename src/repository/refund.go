package repository

import (
	"context"
	"math"
)

// 终态一旦确认就不能覆盖。先记录结果，再退款，方便退款失败后重试。
func (r CreditRepository) SetRunStatus(ctx context.Context, workflowID, runID, status string) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE agent_run SET status = ?, run_id = NULLIF(?, '')
		WHERE workflow_id = ? AND status IN ('starting', 'running') AND (run_id IS NULL OR run_id = ?)`,
		status, runID, workflowID, runID)
	if err != nil || (status != "failed" && status != "timed_out" && status != "rejected") {
		return err
	}
	return r.RefundRun(ctx, workflowID)
}

func (r CreditRepository) RefundRun(ctx context.Context, workflowID string) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 同一工作流只允许一个事务退款，金额和收款用户由原始扣款决定。
	var userID, debitID, amount, balance uint64
	var refundable bool
	err = tx.QueryRowContext(ctx, `SELECT user_id, debit_id, refund_id IS NULL AND status IN ('failed','timed_out','rejected')
		FROM agent_run WHERE workflow_id = ? FOR UPDATE`, workflowID).Scan(&userID, &debitID, &refundable)
	if err != nil || !refundable {
		return err
	}
	err = tx.QueryRowContext(ctx, `SELECT -amount FROM credit_ledger
		WHERE id = ? AND user_id = ? AND request_id = ? AND entry_type = 'consume' AND amount < 0`,
		debitID, userID, workflowID).Scan(&amount)
	if err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, "SELECT balance FROM credit_account WHERE user_id = ? FOR UPDATE", userID).Scan(&balance)
	if err != nil {
		return err
	}
	if balance > math.MaxUint64-amount {
		return ErrCreditOverflow
	}
	balance += amount
	if _, err := tx.ExecContext(ctx, "UPDATE credit_account SET balance = ? WHERE user_id = ?", balance, userID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO credit_ledger (user_id, request_id, entry_type, related_ledger_id, amount, balance_after)
		VALUES (?, ?, 'refund', ?, ?, ?)`, userID, workflowID, debitID, amount, balance)
	if err != nil {
		return err
	}
	refundID, err := result.LastInsertId()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE agent_run SET refund_id = ? WHERE workflow_id = ?", refundID, workflowID); err != nil {
		return err
	}
	return tx.Commit()
}

type RefundTask struct {
	WorkflowID string
	RunID      string
	Status     string
}

func (r CreditRepository) PendingRefunds(ctx context.Context, after string) ([]RefundTask, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT workflow_id, COALESCE(run_id, ''), status FROM agent_run
		WHERE workflow_id > ? AND refund_id IS NULL AND status IN ('starting','running','failed','timed_out','rejected')
		ORDER BY workflow_id LIMIT 100`, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []RefundTask
	for rows.Next() {
		var task RefundTask
		if err := rows.Scan(&task.WorkflowID, &task.RunID, &task.Status); err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}
