package repository

import (
	"context"
	"database/sql"
	"errors"

	"uchet-trat/internal/models"
)

func (r *ExpenseRepository) CreateUser(ctx context.Context, email string, hash []byte) (bool, error) {
	res, err := r.db.ExecContext(ctx, "INSERT INTO users (email, password_hash) VALUES (?, ?) ON CONFLICT(email) DO NOTHING", email, hash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (r *ExpenseRepository) FindUser(ctx context.Context, email string) (models.User, error) {
	var u models.User
	err := r.db.QueryRowContext(ctx, "SELECT id, email, password_hash FROM users WHERE email=?", email).
		Scan(&u.ID, &u.Email, &u.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return u, err
}

func (r *ExpenseRepository) CreateSession(ctx context.Context, id string, user, expires, now int64) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at<=?", now); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, "INSERT INTO sessions (session_id, user_id, expires_at) VALUES (?, ?, ?)", id, user, expires)
	return err
}

func (r *ExpenseRepository) SessionUser(ctx context.Context, id string, now int64) (models.User, error) {
	var u models.User
	err := r.db.QueryRowContext(ctx, `SELECT u.id, u.email FROM sessions s JOIN users u ON u.id=s.user_id
		WHERE s.session_id=? AND s.expires_at>?`, id, now).Scan(&u.ID, &u.Email)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return u, err
}

func (r *ExpenseRepository) DeleteSession(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE session_id=?", id)
	return err
}
