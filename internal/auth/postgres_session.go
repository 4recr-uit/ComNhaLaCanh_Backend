package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

var _ SessionStore = (*PostgresStore)(nil)

func (s *PostgresStore) CreateGoogleChallenge(ctx context.Context, c GoogleChallenge) error {
	// Expired challenges carry no account data; remove them on new attempts.
	if _, err := s.pool.Exec(ctx, `DELETE FROM google_login_challenges WHERE expires_at < NOW()`); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO google_login_challenges(id,nonce_hash,expires_at) VALUES($1,$2,NOW()+interval '5 minutes')`, c.ChallengeID, tokenHash(c.Nonce))
	return err
}

func (s *PostgresStore) LoginGoogle(ctx context.Context, challengeID string, identity GoogleIdentity) (LoginResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LoginResponse{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var nonce []byte
	err = tx.QueryRow(ctx, `SELECT nonce_hash FROM google_login_challenges WHERE id=$1 AND consumed_at IS NULL AND expires_at>NOW() FOR UPDATE`, challengeID).Scan(&nonce)
	if errors.Is(err, pgx.ErrNoRows) {
		return LoginResponse{}, ErrUnauthenticated
	}
	if err != nil {
		return LoginResponse{}, err
	}
	if subtle.ConstantTimeCompare(nonce, tokenHash(identity.Nonce)) != 1 {
		return LoginResponse{}, ErrUnauthenticated
	}
	// Serialize first login for the same Google subject, including across API instances.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "google:"+identity.Subject); err != nil {
		return LoginResponse{}, err
	}
	var user User
	err = tx.QueryRow(ctx, `SELECT u.id::text,u.display_name,u.email,u.email_verified_at IS NOT NULL,u.status,u.created_at
        FROM users u JOIN auth_identities i ON i.user_id=u.id WHERE i.provider='google' AND i.subject=$1 FOR UPDATE OF u`, identity.Subject).
		Scan(&user.ID, &user.DisplayName, &user.Email, &user.EmailVerified, &user.Status, &user.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		id, e := newID()
		if e != nil {
			return LoginResponse{}, e
		}
		user = User{ID: id, Email: identity.Email, DisplayName: identity.DisplayName, EmailVerified: true, Status: "active"}
		err = tx.QueryRow(ctx, `INSERT INTO users(id,email,email_normalized,display_name,email_verified_at) VALUES($1,$2,$3,$4,NOW()) RETURNING created_at`,
			id, user.Email, NormalizeEmail(user.Email), user.DisplayName).Scan(&user.CreatedAt)
		// An email collision never links an existing account to a different Google subject.
		if err != nil {
			return LoginResponse{}, mapStoreError(err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO auth_identities(provider,subject,user_id) VALUES('google',$1,$2)`, identity.Subject, id); err != nil {
			return LoginResponse{}, err
		}
	} else if err != nil {
		return LoginResponse{}, err
	}
	if user.Status != "active" {
		return LoginResponse{}, ErrDisabled
	}
	if _, err = tx.Exec(ctx, `UPDATE google_login_challenges SET consumed_at=NOW() WHERE id=$1`, challengeID); err != nil {
		return LoginResponse{}, err
	}
	response, err := s.createSessionTx(ctx, tx, user)
	if err != nil {
		return LoginResponse{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return LoginResponse{}, err
	}
	return response, nil
}

func (s *PostgresStore) RegisterEmail(ctx context.Context, input EmailUser) (LoginResponse, error) {
	if err := validateEmailUser(input); err != nil {
		return LoginResponse{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LoginResponse{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	user, err := insertEmailUser(ctx, tx, input)
	if err != nil {
		return LoginResponse{}, err
	}
	response, err := s.createSessionTx(ctx, tx, user)
	if err != nil {
		return LoginResponse{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return LoginResponse{}, err
	}
	return response, nil
}

func (s *PostgresStore) LoginEmail(ctx context.Context, userID, verifiedHash string) (LoginResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LoginResponse{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var user User
	err = tx.QueryRow(ctx, `SELECT id::text,display_name,email,email_verified_at IS NOT NULL,status,created_at
		FROM users WHERE id=$1 FOR UPDATE`, userID).Scan(
		&user.ID, &user.DisplayName, &user.Email, &user.EmailVerified, &user.Status, &user.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return LoginResponse{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResponse{}, err
	}
	if user.Status != "active" {
		return LoginResponse{}, ErrDisabled
	}
	// Recheck under the same user lock used by password reset. A password verified
	// before a concurrent reset must not create a new session afterwards.
	var currentHash string
	if err = tx.QueryRow(ctx, `SELECT password_hash FROM email_credentials WHERE user_id=$1`, userID).Scan(&currentHash); err != nil {
		return LoginResponse{}, err
	}
	if currentHash != verifiedHash {
		return LoginResponse{}, ErrInvalidCredentials
	}
	response, err := s.createSessionTx(ctx, tx, user)
	if err != nil {
		return LoginResponse{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return LoginResponse{}, err
	}
	return response, nil
}

func (s *PostgresStore) createSessionTx(ctx context.Context, tx pgx.Tx, user User) (LoginResponse, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM auth_sessions WHERE user_id=$1 AND expires_at<=NOW()`, user.ID); err != nil {
		return LoginResponse{}, err
	}
	// Bound active sessions per user to ten (including this new session).
	if _, err := tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=NOW() WHERE id IN
        (SELECT id FROM auth_sessions WHERE user_id=$1 AND revoked_at IS NULL ORDER BY created_at DESC,id DESC OFFSET 9)`, user.ID); err != nil {
		return LoginResponse{}, err
	}
	sessionID, err := newID()
	if err != nil {
		return LoginResponse{}, err
	}
	var until time.Time
	err = tx.QueryRow(ctx, `INSERT INTO auth_sessions(id,user_id,expires_at) VALUES($1,$2,NOW()+interval '30 days') RETURNING expires_at`, sessionID, user.ID).Scan(&until)
	if err != nil {
		return LoginResponse{}, err
	}
	tokens, _, err := issueTokens(ctx, tx, sessionID, until)
	if err != nil {
		return LoginResponse{}, err
	}
	return LoginResponse{User: user, TokenResponse: tokens}, nil
}

func issueTokens(ctx context.Context, tx pgx.Tx, sessionID string, until time.Time) (TokenResponse, string, error) {
	access, err := randomToken()
	if err != nil {
		return TokenResponse{}, "", err
	}
	refresh, err := randomToken()
	if err != nil {
		return TokenResponse{}, "", err
	}
	accessID, err := newID()
	if err != nil {
		return TokenResponse{}, "", err
	}
	refreshID, err := newID()
	if err != nil {
		return TokenResponse{}, "", err
	}
	var seconds int
	err = tx.QueryRow(ctx, `INSERT INTO auth_tokens(id,session_id,token_hash,kind,expires_at)
        VALUES($1,$2,$3,'access',LEAST(NOW()+interval '15 minutes',$4))
        RETURNING GREATEST(1,FLOOR(EXTRACT(EPOCH FROM expires_at-NOW())))::int`, accessID, sessionID, tokenHash(access), until).Scan(&seconds)
	if err != nil {
		return TokenResponse{}, "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO auth_tokens(id,session_id,token_hash,kind,expires_at) VALUES($1,$2,$3,'refresh',$4)`, refreshID, sessionID, tokenHash(refresh), until)
	return TokenResponse{TokenType: "Bearer", AccessToken: access, ExpiresIn: seconds, RefreshToken: refresh, RefreshExpiresAt: until}, refreshID, err
}

func (s *PostgresStore) RefreshSession(ctx context.Context, token string) (TokenResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TokenResponse{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var tokenID, sessionID, status string
	var consumed, revoked *time.Time
	var expires, timeNow time.Time
	err = tx.QueryRow(ctx, `SELECT t.id::text,s.id::text,t.consumed_at,s.revoked_at,LEAST(t.expires_at,s.expires_at),u.status,clock_timestamp()
        FROM auth_tokens t JOIN auth_sessions s ON s.id=t.session_id JOIN users u ON u.id=s.user_id
        WHERE t.token_hash=$1 AND t.kind='refresh' FOR UPDATE OF s,t`, tokenHash(token)).Scan(&tokenID, &sessionID, &consumed, &revoked, &expires, &status, &timeNow)
	if errors.Is(err, pgx.ErrNoRows) {
		return TokenResponse{}, ErrUnauthenticated
	}
	if err != nil {
		return TokenResponse{}, err
	}
	if revoked != nil || !expires.After(timeNow) || status != "active" {
		return TokenResponse{}, ErrUnauthenticated
	}
	if consumed != nil {
		// Replay invalidates the whole token family, even if a concurrent rotation succeeded.
		if _, err = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=NOW() WHERE id=$1`, sessionID); err != nil {
			return TokenResponse{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return TokenResponse{}, err
		}
		return TokenResponse{}, ErrUnauthenticated
	}
	tokens, nextID, err := issueTokens(ctx, tx, sessionID, expires)
	if err != nil {
		return TokenResponse{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE auth_tokens SET consumed_at=NOW(),replaced_by=$2 WHERE id=$1`, tokenID, nextID); err != nil {
		return TokenResponse{}, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM auth_tokens WHERE session_id=$1 AND kind='access' AND expires_at<=NOW()`, sessionID); err != nil {
		return TokenResponse{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return TokenResponse{}, err
	}
	return tokens, nil
}

func (s *PostgresStore) RevokeSession(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `UPDATE auth_sessions SET revoked_at=COALESCE(revoked_at,NOW()) WHERE id IN
        (SELECT session_id FROM auth_tokens WHERE token_hash=$1 AND kind='refresh')`, tokenHash(token))
	return err
}

func (s *PostgresStore) Authenticate(ctx context.Context, token string) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `SELECT u.id::text,u.display_name,u.email,u.email_verified_at IS NOT NULL,u.status,u.created_at
        FROM auth_tokens t JOIN auth_sessions s ON s.id=t.session_id JOIN users u ON u.id=s.user_id
        WHERE t.token_hash=$1 AND t.kind='access' AND t.expires_at>NOW() AND s.expires_at>NOW() AND s.revoked_at IS NULL AND u.status='active'`, tokenHash(token)).
		Scan(&u.ID, &u.DisplayName, &u.Email, &u.EmailVerified, &u.Status, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUnauthenticated
	}
	return u, err
}
