package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct{ pool *pgxpool.Pool }

var (
	_ Store      = (*PostgresStore)(nil)
	_ Repository = (*PostgresStore)(nil)
)

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

// CheckReady verifies database connectivity and that the auth schema tables are present.
func (s *PostgresStore) CheckReady(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return errors.New("auth postgres pool not initialized")
	}
	var count int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema()
		  AND table_name IN ('users','email_credentials','registration_attempts','auth_sessions','auth_tokens','auth_rate_limits')
	`).Scan(&count)
	if err != nil {
		return err
	}
	if count != 6 {
		return fmt.Errorf("auth schema incomplete: expected 6 tables, found %d", count)
	}
	return nil
}

// CreateVerifiedEmailUser atomically writes the profile and password credential.
func (s *PostgresStore) CreateVerifiedEmailUser(ctx context.Context, input VerifiedEmailUser) (User, error) {
	if !ValidDisplayName(input.DisplayName) || !ValidEmail(input.Email) || input.VerifiedAt.IsZero() {
		return User{}, ErrInvalidAccount
	}
	if _, err := parseHash(input.PasswordHash); err != nil {
		return User{}, ErrInvalidHash
	}
	id, err := newID()
	if err != nil {
		return User{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	user := User{ID: id, Email: strings.TrimSpace(input.Email), DisplayName: strings.TrimSpace(input.DisplayName), EmailVerified: true, Status: "active"}
	err = tx.QueryRow(ctx, `INSERT INTO users(id,email,email_normalized,display_name,email_verified_at)
		VALUES($1,$2,$3,$4,$5) RETURNING created_at`, id, user.Email, NormalizeEmail(input.Email), user.DisplayName, input.VerifiedAt).Scan(&user.CreatedAt)
	if err != nil {
		return User{}, mapStoreError(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO email_credentials(user_id,password_hash) VALUES($1,$2)`, id, input.PasswordHash); err != nil {
		return User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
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

func (s *PostgresStore) CreateRegistrationAttempt(ctx context.Context, a RegistrationAttempt) error {
	var pending *string
	if a.PendingPasswordHash != "" {
		p := a.PendingPasswordHash
		pending = &p
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO registration_attempts(
			id, email, email_normalized, display_name, pending_password_hash,
			code_hmac, code_version, code_expires_at, attempt_expires_at,
			failed_attempts, resend_count, resend_after
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		a.ID, a.Email, a.EmailNormalized, a.DisplayName, pending,
		a.CodeHMAC, a.CodeVersion, a.CodeExpiresAt, a.AttemptExpiresAt,
		a.FailedAttempts, a.ResendCount, a.ResendAfter,
	)
	return err
}

func (s *PostgresStore) DeleteRegistrationAttempt(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM registration_attempts WHERE id = $1 AND completed_at IS NULL`, id)
	return err
}

func (s *PostgresStore) GetRegistrationAttempt(ctx context.Context, id string) (RegistrationAttempt, error) {
	var (
		a       RegistrationAttempt
		pending *string
		userID  *string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, email, email_normalized, display_name, pending_password_hash,
		       code_hmac, code_version, code_expires_at, attempt_expires_at,
		       failed_attempts, resend_count, resend_after, completed_at, user_id::text
		FROM registration_attempts
		WHERE id = $1`, id).Scan(
		&a.ID, &a.Email, &a.EmailNormalized, &a.DisplayName, &pending,
		&a.CodeHMAC, &a.CodeVersion, &a.CodeExpiresAt, &a.AttemptExpiresAt,
		&a.FailedAttempts, &a.ResendCount, &a.ResendAfter, &a.CompletedAt, &userID,
	)
	if err != nil {
		return RegistrationAttempt{}, mapStoreError(err)
	}
	if pending != nil {
		a.PendingPasswordHash = *pending
	}
	if userID != nil {
		a.UserID = *userID
	}
	return a, nil
}

func (s *PostgresStore) VerifyRegistrationAttempt(ctx context.Context, id string, now time.Time, decide func(RegistrationAttempt) VerifyDecision) (VerifyDecision, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return VerifyDecision{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var (
		a       RegistrationAttempt
		pending *string
		userID  *string
	)
	err = tx.QueryRow(ctx, `
		SELECT id::text, email, email_normalized, display_name, pending_password_hash,
		       code_hmac, code_version, code_expires_at, attempt_expires_at,
		       failed_attempts, resend_count, resend_after, completed_at, user_id::text
		FROM registration_attempts
		WHERE id = $1
		FOR UPDATE`, id).Scan(
		&a.ID, &a.Email, &a.EmailNormalized, &a.DisplayName, &pending,
		&a.CodeHMAC, &a.CodeVersion, &a.CodeExpiresAt, &a.AttemptExpiresAt,
		&a.FailedAttempts, &a.ResendCount, &a.ResendAfter, &a.CompletedAt, &userID,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return VerifyDecision{Action: VerifyRejectInvalid}, ErrNotFound
		}
		return VerifyDecision{}, err
	}
	if pending != nil {
		a.PendingPasswordHash = *pending
	}
	if userID != nil {
		a.UserID = *userID
	}

	decision := decide(a)
	switch decision.Action {
	case VerifyAlreadyCompleted:
		return decision, nil
	case VerifyRejectInvalid, VerifyRejectRateLimited:
		return decision, nil
	case VerifyIncrementFailure:
		if _, err := tx.Exec(ctx, `UPDATE registration_attempts SET failed_attempts = failed_attempts + 1 WHERE id = $1`, a.ID); err != nil {
			return VerifyDecision{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return VerifyDecision{}, err
		}
		return decision, nil
	case VerifyComplete:
		if a.PendingPasswordHash == "" {
			if _, err := tx.Exec(ctx, `UPDATE registration_attempts SET failed_attempts = failed_attempts + 1 WHERE id = $1`, a.ID); err != nil {
				return VerifyDecision{}, err
			}
			if err := tx.Commit(ctx); err != nil {
				return VerifyDecision{}, err
			}
			return VerifyDecision{Action: VerifyRejectInvalid}, nil
		}

		newUserID, err := newID()
		if err != nil {
			return VerifyDecision{}, err
		}
		if _, err := tx.Exec(ctx, `SAVEPOINT sp_create_user`); err != nil {
			return VerifyDecision{}, err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO users(id, email, email_normalized, display_name, email_verified_at)
			VALUES ($1,$2,$3,$4,$5)`,
			newUserID, a.Email, a.EmailNormalized, a.DisplayName, now,
		)
		if err != nil {
			if errors.Is(mapStoreError(err), ErrEmailExists) {
				_, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT sp_create_user`)
				if _, uErr := tx.Exec(ctx, `UPDATE registration_attempts SET pending_password_hash = NULL, failed_attempts = failed_attempts + 1 WHERE id = $1`, a.ID); uErr != nil {
					return VerifyDecision{}, uErr
				}
				if cErr := tx.Commit(ctx); cErr != nil {
					return VerifyDecision{}, cErr
				}
				return VerifyDecision{Action: VerifyRejectInvalid}, nil
			}
			return VerifyDecision{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO email_credentials(user_id, password_hash) VALUES ($1,$2)`, newUserID, a.PendingPasswordHash); err != nil {
			return VerifyDecision{}, err
		}
		if _, err := tx.Exec(ctx, `RELEASE SAVEPOINT sp_create_user`); err != nil {
			return VerifyDecision{}, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE registration_attempts
			SET completed_at = $2, user_id = $3, pending_password_hash = NULL
			WHERE id = $1`, a.ID, now, newUserID); err != nil {
			return VerifyDecision{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return VerifyDecision{}, err
		}
		return decision, nil
	default:
		return VerifyDecision{Action: VerifyRejectInvalid}, nil
	}
}

func (s *PostgresStore) RotateRegistrationCode(ctx context.Context, id string, expectedVersion int, newHMAC []byte, newCodeExpiresAt, newResendAfter time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE registration_attempts
		SET code_hmac = $3,
		    code_version = code_version + 1,
		    code_expires_at = LEAST($4, attempt_expires_at),
		    resend_count = resend_count + 1,
		    resend_after = $5
		WHERE id = $1
		  AND code_version = $2
		  AND completed_at IS NULL`,
		id, expectedVersion, newHMAC, newCodeExpiresAt, newResendAfter,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (s *PostgresStore) CreateSessionWithTokens(ctx context.Context, sc SessionCreate) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO auth_sessions(id, user_id, created_at, expires_at)
		VALUES ($1,$2,$3,$4)`,
		sc.SessionID, sc.UserID, sc.CreatedAt, sc.SessionExpiresAt,
	); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO auth_tokens(id, session_id, token_hash, kind, created_at, expires_at)
		VALUES ($1,$2,$3,'access',$4,$5)`,
		sc.AccessTokenID, sc.SessionID, sc.AccessTokenHash, sc.CreatedAt, sc.AccessExpiresAt,
	); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO auth_tokens(id, session_id, token_hash, kind, created_at, expires_at)
		VALUES ($1,$2,$3,'refresh',$4,$5)`,
		sc.RefreshTokenID, sc.SessionID, sc.RefreshTokenHash, sc.CreatedAt, sc.SessionExpiresAt,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) RotateRefreshToken(
	ctx context.Context,
	refreshHash []byte,
	now time.Time,
	newAccessID string,
	newAccessHash []byte,
	newRefreshID string,
	newRefreshHash []byte,
	accessTTL time.Duration,
) (SessionRotation, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SessionRotation{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var (
		tokenID          string
		sessionID        string
		kind             string
		tokenExpiresAt   time.Time
		consumedAt       *time.Time
		userID           string
		sessionExpiresAt time.Time
		revokedAt        *time.Time
		userStatus       string
	)
	err = tx.QueryRow(ctx, `
		SELECT t.id::text, t.session_id::text, t.kind, t.expires_at, t.consumed_at,
		       s.user_id::text, s.expires_at, s.revoked_at, u.status
		FROM auth_tokens t
		JOIN auth_sessions s ON s.id = t.session_id
		JOIN users u ON u.id = s.user_id
		WHERE t.token_hash = $1
		FOR UPDATE OF t, s`, refreshHash).Scan(
		&tokenID, &sessionID, &kind, &tokenExpiresAt, &consumedAt,
		&userID, &sessionExpiresAt, &revokedAt, &userStatus,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SessionRotation{}, ErrUnauthenticated
		}
		return SessionRotation{}, err
	}
	if kind != "refresh" {
		return SessionRotation{}, ErrUnauthenticated
	}

	// Reuse detection: commit session revocation even though we return an error.
	if consumedAt != nil {
		if _, err := tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at = COALESCE(revoked_at, $2) WHERE id = $1`, sessionID, now); err != nil {
			return SessionRotation{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return SessionRotation{}, err
		}
		return SessionRotation{SessionID: sessionID, UserID: userID, Reused: true}, ErrUnauthenticated
	}

	if revokedAt != nil || !now.Before(sessionExpiresAt) || !now.Before(tokenExpiresAt) {
		return SessionRotation{}, ErrUnauthenticated
	}
	if userStatus != "active" {
		return SessionRotation{}, ErrForbidden
	}

	accessExpiresAt := now.Add(accessTTL)
	if accessExpiresAt.After(sessionExpiresAt) {
		accessExpiresAt = sessionExpiresAt
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO auth_tokens(id, session_id, token_hash, kind, created_at, expires_at)
		VALUES ($1,$2,$3,'access',$4,$5)`,
		newAccessID, sessionID, newAccessHash, now, accessExpiresAt,
	); err != nil {
		return SessionRotation{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO auth_tokens(id, session_id, token_hash, kind, created_at, expires_at)
		VALUES ($1,$2,$3,'refresh',$4,$5)`,
		newRefreshID, sessionID, newRefreshHash, now, sessionExpiresAt,
	); err != nil {
		return SessionRotation{}, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE auth_tokens SET consumed_at = $2, replaced_by = $3 WHERE id = $1`,
		tokenID, now, newRefreshID,
	); err != nil {
		return SessionRotation{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SessionRotation{}, err
	}

	return SessionRotation{
		SessionID:        sessionID,
		UserID:           userID,
		AccessExpiresAt:  accessExpiresAt,
		RefreshExpiresAt: sessionExpiresAt,
	}, nil
}

func (s *PostgresStore) RevokeSessionByRefreshHash(ctx context.Context, refreshHash []byte, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE auth_sessions
		SET revoked_at = COALESCE(revoked_at, $2)
		WHERE id = (
			SELECT session_id FROM auth_tokens
			WHERE token_hash = $1 AND kind = 'refresh'
		)`, refreshHash, now)
	return err
}

func (s *PostgresStore) FindActiveAccessSession(ctx context.Context, accessHash []byte, now time.Time) (User, error) {
	var (
		user             User
		kind             string
		tokenExpiresAt   time.Time
		sessionExpiresAt time.Time
		revokedAt        *time.Time
	)
	err := s.pool.QueryRow(ctx, `
		SELECT u.id::text, u.display_name, u.email, u.email_verified_at IS NOT NULL, u.status, u.created_at,
		       t.kind, t.expires_at, s.expires_at, s.revoked_at
		FROM auth_tokens t
		JOIN auth_sessions s ON s.id = t.session_id
		JOIN users u ON u.id = s.user_id
		WHERE t.token_hash = $1`, accessHash).Scan(
		&user.ID, &user.DisplayName, &user.Email, &user.EmailVerified, &user.Status, &user.CreatedAt,
		&kind, &tokenExpiresAt, &sessionExpiresAt, &revokedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrUnauthenticated
		}
		return User{}, err
	}
	if kind != "access" || revokedAt != nil || !now.Before(tokenExpiresAt) || !now.Before(sessionExpiresAt) {
		return User{}, ErrUnauthenticated
	}
	if user.Status != "active" {
		return User{}, ErrForbidden
	}
	return user, nil
}

// CleanupExpired deletes expired registration attempts, rate-limit buckets, and expired access tokens.
// Expired sessions (and their consumed refresh tokens) are kept until past expires_at so reuse detection works.
func (s *PostgresStore) CleanupExpired(ctx context.Context, now time.Time) (int64, error) {
	var total int64
	queries := []string{
		`DELETE FROM registration_attempts WHERE attempt_expires_at < $1`,
		`DELETE FROM auth_rate_limits WHERE expires_at < $1`,
		`DELETE FROM auth_tokens WHERE kind = 'access' AND expires_at < $1`,
		`DELETE FROM auth_sessions WHERE expires_at < $1`,
	}
	for _, q := range queries {
		tag, err := s.pool.Exec(ctx, q, now)
		if err != nil {
			return total, err
		}
		total += tag.RowsAffected()
	}
	return total, nil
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
