package repository

import (
	"context"
	"database/sql"
	"time"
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
