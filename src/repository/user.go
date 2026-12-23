package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/go-sql-driver/mysql"
)

var ErrUsernameTaken = errors.New("username already exists")

const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

type User struct {
	ID        uint64  `json:"id"`
	Username  string  `json:"username"`
	Role      string  `json:"role"`
	Nickname  *string `json:"nickname"`
	AvatarURL *string `json:"avatar_url"`
}

type UserRepository struct {
	DB *sql.DB
}

func (r UserRepository) Create(ctx context.Context, username string, hash []byte) (User, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, "INSERT INTO `user` (username, password_hash, `role`) VALUES (?, ?, ?)", username, hash, RoleUser)
	if err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return User{}, ErrUsernameTaken
		}
		return User{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return User{}, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO credit_account (user_id) VALUES (?)", id); err != nil {
		return User{}, err
	}
	return User{ID: uint64(id), Username: username, Role: RoleUser}, tx.Commit()
}

func (r UserRepository) Credentials(ctx context.Context, username string) (uint64, []byte, error) {
	var id uint64
	var hash []byte
	err := r.DB.QueryRowContext(ctx, "SELECT id, password_hash FROM `user` WHERE username = ?", username).Scan(&id, &hash)
	return id, hash, err
}

func (r UserRepository) ByID(ctx context.Context, id uint64) (User, error) {
	var user User
	err := r.DB.QueryRowContext(ctx, "SELECT id, username, `role`, nickname, avatar_url FROM `user` WHERE id = ?", id).
		Scan(&user.ID, &user.Username, &user.Role, &user.Nickname, &user.AvatarURL)
	return user, err
}
