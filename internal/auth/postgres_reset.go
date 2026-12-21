package auth

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

// CreatePasswordReset creates a short-lived token only for an active email account.
// A nonexistent, disabled or Google-only account is indistinguishable to callers.
func (s *PostgresStore) CreatePasswordReset(ctx context.Context, email, token string) (bool, error) {
	if !ValidEmail(email) || !validToken(token) {
		return false, ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var id string
	err = tx.QueryRow(ctx, `SELECT u.id::text FROM users u JOIN email_credentials c ON c.user_id=u.id WHERE u.email_normalized=$1 AND u.status='active' FOR UPDATE OF u`, NormalizeEmail(email)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM password_reset_tokens WHERE user_id=$1 AND (expires_at<=NOW() OR consumed_at IS NOT NULL)`, id); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO password_reset_tokens(token_hash,user_id,expires_at) VALUES($1,$2,NOW()+interval '30 minutes')`, tokenHash(token), id); err != nil {
		return false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// ResetPassword atomically consumes every outstanding token for the account,
// replaces its credential and revokes its existing sessions.
func (s *PostgresStore) ResetPassword(ctx context.Context, token, passwordHash string) error {
	if !validToken(token) {
		return ErrInvalidInput
	}
	if _, err := parseHash(passwordHash); err != nil {
		return ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var id string
	err = tx.QueryRow(ctx, `SELECT user_id::text FROM password_reset_tokens WHERE token_hash=$1`, tokenHash(token)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidInput
	}
	if err != nil {
		return err
	}
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM users WHERE id=$1 FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidInput
	}
	if err != nil {
		return err
	}
	if status != "active" {
		return ErrInvalidInput
	}
	var valid bool
	err = tx.QueryRow(ctx, `SELECT consumed_at IS NULL AND expires_at>clock_timestamp() FROM password_reset_tokens WHERE token_hash=$1 AND user_id=$2 FOR UPDATE`, tokenHash(token), id).Scan(&valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidInput
	}
	if err != nil {
		return err
	}
	if !valid {
		return ErrInvalidInput
	}
	if _, err = tx.Exec(ctx, `UPDATE email_credentials SET password_hash=$2,password_updated_at=NOW() WHERE user_id=$1`, id, passwordHash); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE password_reset_tokens SET consumed_at=COALESCE(consumed_at,NOW()) WHERE user_id=$1`, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=COALESCE(revoked_at,NOW()) WHERE user_id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
