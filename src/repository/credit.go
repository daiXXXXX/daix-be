package repository

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	"github.com/go-sql-driver/mysql"
)

var (
	ErrCreditRequestConflict = errors.New("request_id already used for a different credit operation")
	ErrCreditOverflow        = errors.New("credit balance limit exceeded")
)

type CreditRepository struct {
	DB *sql.DB
}

type CreditEntry struct {
	ID           uint64    `json:"id"`
	OperatorID   uint64    `json:"operator_id"`
	Amount       int64     `json:"amount"`
	BalanceAfter uint64    `json:"balance_after"`
	CreatedAt    time.Time `json:"created_at"`
}

type CreditGrant struct {
	CreditEntry
	UserID    uint64 `json:"user_id"`
	RequestID string `json:"request_id"`
}

func (r CreditRepository) Grant(ctx context.Context, userID, operatorID uint64, amount int64, requestID string) (CreditGrant, error) {
	if amount <= 0 {
		return CreditGrant{}, errors.New("grant amount must be positive")
	}
	// 事务确保两个ExecContext都成功才 commit
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return CreditGrant{}, err
	}
	defer tx.Rollback()

	// for update 排他锁，避免并发问题
	var balance uint64
	err = tx.QueryRowContext(ctx, "SELECT balance FROM credit_account WHERE user_id = ? FOR UPDATE", userID).Scan(&balance)
	if err != nil {
		return CreditGrant{}, err
	}

	// 幂等
	const findGrant = "SELECT id, user_id, amount, balance_after, created_at FROM credit_ledger WHERE operator_id = ? AND request_id = ?"
	grant := CreditGrant{CreditEntry: CreditEntry{OperatorID: operatorID}, RequestID: requestID}
	row := tx.QueryRowContext(ctx, findGrant, operatorID, requestID)
	err = row.Scan(&grant.ID, &grant.UserID, &grant.Amount, &grant.BalanceAfter, &grant.CreatedAt)
	if err == nil {
		if grant.UserID != userID || grant.Amount != amount {
			return CreditGrant{}, ErrCreditRequestConflict
		}
		return grant, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CreditGrant{}, err
	}
	if balance > math.MaxUint64-uint64(amount) {
		return CreditGrant{}, ErrCreditOverflow
	}

	balance += uint64(amount)
	if _, err := tx.ExecContext(ctx, "UPDATE credit_account SET balance = ? WHERE user_id = ?", balance, userID); err != nil {
		return CreditGrant{}, err
	}
	_, err = tx.ExecContext(ctx,
		"INSERT INTO credit_ledger (user_id, operator_id, request_id, amount, balance_after) VALUES (?, ?, ?, ?, ?)",
		userID, operatorID, requestID, amount, balance)
	if err != nil {
		// 不同账户可能同时使用同一请求编号，由唯一索引兜底，冲突时回滚余额。
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return CreditGrant{}, ErrCreditRequestConflict
		}
		return CreditGrant{}, err
	}
	row = tx.QueryRowContext(ctx, findGrant, operatorID, requestID)
	if err := row.Scan(&grant.ID, &grant.UserID, &grant.Amount, &grant.BalanceAfter, &grant.CreatedAt); err != nil {
		return CreditGrant{}, err
	}
	return grant, tx.Commit()
}

func (r CreditRepository) Balance(ctx context.Context, userID uint64) (uint64, error) {
	var balance uint64
	err := r.DB.QueryRowContext(ctx, "SELECT balance FROM credit_account WHERE user_id = ?", userID).Scan(&balance)
	return balance, err
}

func (r CreditRepository) Ledger(ctx context.Context, userID, beforeID uint64) ([]CreditEntry, error) {
	query := "SELECT id, operator_id, amount, balance_after, created_at FROM credit_ledger WHERE user_id = ?"
	args := []any{userID}
	if beforeID != 0 {
		query += " AND id < ?"
		args = append(args, beforeID)
	}
	rows, err := r.DB.QueryContext(ctx, query+" ORDER BY id DESC LIMIT 50", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := []CreditEntry{}
	for rows.Next() {
		var entry CreditEntry
		if err := rows.Scan(&entry.ID, &entry.OperatorID, &entry.Amount, &entry.BalanceAfter, &entry.CreatedAt); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
