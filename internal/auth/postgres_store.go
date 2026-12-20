package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct{ pool *pgxpool.Pool }

var _ Store = (*PostgresStore)(nil)

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

// CreateEmailUser atomically writes an unverified profile and its password credential.
func (s *PostgresStore) CreateEmailUser(ctx context.Context, input EmailUser) (User, error) {
	if err := validateEmailUser(input); err != nil {
		return User{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	user, err := insertEmailUser(ctx, tx, input)
	if err != nil {
		return User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, err
	}
	return user, nil
}

func validateEmailUser(input EmailUser) error {
	if !ValidDisplayName(input.DisplayName) || !ValidEmail(input.Email) {
		return ErrInvalidAccount
	}
	if _, err := parseHash(input.PasswordHash); err != nil {
		return ErrInvalidHash
	}
	return nil
}

func insertEmailUser(ctx context.Context, tx pgx.Tx, input EmailUser) (User, error) {
	id, err := newID()
	if err != nil {
		return User{}, err
	}
	user := User{ID: id, Email: strings.TrimSpace(input.Email), DisplayName: strings.TrimSpace(input.DisplayName), EmailVerified: false, Status: "active"}
	err = tx.QueryRow(ctx, `INSERT INTO users(id,email,email_normalized,display_name,email_verified_at)
		VALUES($1,$2,$3,$4,NULL) RETURNING created_at`, id, user.Email, NormalizeEmail(input.Email), user.DisplayName).Scan(&user.CreatedAt)
	if err != nil {
		return User{}, mapStoreError(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO email_credentials(user_id,password_hash) VALUES($1,$2)`, id, input.PasswordHash); err != nil {
		return User{}, err
	}
	return user, nil
}

func (s *PostgresStore) FindEmailAccount(ctx context.Context, email string) (EmailAccount, error) {
	var account EmailAccount
	err := s.pool.QueryRow(ctx, `SELECT u.id::text,u.display_name,u.email,u.email_verified_at IS NOT NULL,u.status,u.created_at,c.password_hash,c.password_updated_at
		FROM users u JOIN email_credentials c ON c.user_id=u.id WHERE u.email_normalized=$1`, NormalizeEmail(email)).Scan(
		&account.User.ID, &account.User.DisplayName, &account.User.Email, &account.User.EmailVerified, &account.User.Status, &account.User.CreatedAt, &account.PasswordHash, &account.PasswordUpdatedAt)
	return account, mapStoreError(err)
}

func (s *PostgresStore) UserByID(ctx context.Context, id string) (User, error) {
	var user User
	err := s.pool.QueryRow(ctx, `SELECT id::text,display_name,email,email_verified_at IS NOT NULL,status,created_at FROM users WHERE id=$1`, id).Scan(
		&user.ID, &user.DisplayName, &user.Email, &user.EmailVerified, &user.Status, &user.CreatedAt)
	return user, mapStoreError(err)
}

func mapStoreError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_email_normalized_key" {
		return ErrEmailExists
	}
	return err
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}
