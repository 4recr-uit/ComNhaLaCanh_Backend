package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func sessionTestStore(t *testing.T) (*PostgresStore, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.New(t)
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	// Exercise upgrading the exact existing version-2 schema as well as the new tables.
	if err = migrations.Apply(context.Background(), pool, list[:2]); err != nil {
		t.Fatal(err)
	}
	if err = migrations.Apply(context.Background(), pool, list); err != nil {
		t.Fatal(err)
	}
	return NewPostgresStore(pool), pool
}
func testChallenge(t *testing.T, s *PostgresStore) GoogleChallenge {
	t.Helper()
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	nonce, err := randomToken()
	if err != nil {
		t.Fatal(err)
	}
	c := GoogleChallenge{ChallengeID: id, Nonce: nonce, ExpiresIn: int(ChallengeTTL / time.Second)}
	if err := s.CreateGoogleChallenge(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}
func loginTestUser(t *testing.T, s *PostgresStore, sub, email string) LoginResponse {
	t.Helper()
	c := testChallenge(t, s)
	result, err := s.LoginGoogle(context.Background(), c.ChallengeID, GoogleIdentity{Subject: sub, Email: email, DisplayName: "Nguyễn An", Nonce: c.Nonce})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPostgresGoogleLoginNonceAndIdentity(t *testing.T) {
	s, pool := sessionTestStore(t)
	ctx := context.Background()
	c := testChallenge(t, s)
	identity := GoogleIdentity{Subject: "google-1", Email: "an@gmail.com", DisplayName: "An", Nonce: "wrong"}
	if _, err := s.LoginGoogle(ctx, c.ChallengeID, identity); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("wrong nonce accepted", err)
	}
	identity.Nonce = c.Nonce
	result, err := s.LoginGoogle(ctx, c.ChallengeID, identity)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.LoginGoogle(ctx, c.ChallengeID, identity); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("challenge replay accepted", err)
	}
	again := loginTestUser(t, s, "google-1", "changed@gmail.com")
	if again.User.ID != result.User.ID {
		t.Fatal("Google subject must be stable across email changes")
	}
	c = testChallenge(t, s)
	identity.Subject = "another-subject"
	identity.Nonce = c.Nonce
	if _, err = s.LoginGoogle(ctx, c.ChallengeID, identity); !errors.Is(err, ErrEmailExists) {
		t.Fatal("email collision must not auto-link", err)
	}
	var users, credentials int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM email_credentials`).Scan(&credentials); err != nil {
		t.Fatal(err)
	}
	if users != 1 || credentials != 0 {
		t.Fatal("Google login created duplicate user or password credential")
	}
	if _, err = pool.Exec(ctx, `UPDATE google_login_challenges SET expires_at=NOW()-interval '1 second' WHERE id=$1`, c.ChallengeID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.LoginGoogle(ctx, c.ChallengeID, identity); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("expired challenge accepted")
	}
}

func TestPostgresSessionRotationReplayAndLogout(t *testing.T) {
	s, pool := sessionTestStore(t)
	ctx := context.Background()
	login := loginTestUser(t, s, "subject", "user@gmail.com")
	if !validToken(login.AccessToken) || !validToken(login.RefreshToken) || login.AccessToken == login.RefreshToken {
		t.Fatal("invalid session token format")
	}
	if u, err := s.Authenticate(ctx, login.AccessToken); err != nil || u.ID != login.User.ID {
		t.Fatal("access rejected", err)
	}
	if _, err := s.Authenticate(ctx, login.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("refresh used as access")
	}
	if _, err := s.RefreshSession(ctx, login.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("access used as refresh")
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM auth_tokens WHERE token_hash=$1`, tokenHash(login.RefreshToken)).Scan(&count); err != nil || count != 1 {
		t.Fatal("tokens are not persisted by hash")
	}
	rotated, err := s.RefreshSession(ctx, login.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if rotated.RefreshToken == login.RefreshToken || !rotated.RefreshExpiresAt.Equal(login.RefreshExpiresAt) {
		t.Fatal("rotation must preserve absolute expiry")
	}
	if _, err = s.RefreshSession(ctx, login.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("refresh replay accepted")
	}
	if _, err = s.Authenticate(ctx, rotated.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("replayed session still active")
	}
	if _, err = s.RefreshSession(ctx, rotated.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("replayed family refresh still active")
	}
	other := loginTestUser(t, s, "subject", "user@gmail.com")
	for i := 0; i < 2; i++ {
		if err = s.RevokeSession(ctx, other.RefreshToken); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.Authenticate(ctx, other.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("logout did not revoke access")
	}
}

func TestPostgresConcurrentFirstLoginAndRefresh(t *testing.T) {
	s, pool := sessionTestStore(t)
	ctx := context.Background()
	challenges := make([]GoogleChallenge, 4)
	for i := range challenges {
		challenges[i] = testChallenge(t, s)
	}
	var wg sync.WaitGroup
	results := make(chan LoginResponse, 4)
	errs := make(chan error, 4)
	for _, c := range challenges {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := s.LoginGoogle(ctx, c.ChallengeID, GoogleIdentity{Subject: "shared", Email: "shared@gmail.com", DisplayName: "An", Nonce: c.Nonce})
			results <- r
			errs <- e
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var userID string
	var login LoginResponse
	for r := range results {
		if userID != "" && r.User.ID != userID {
			t.Fatal("concurrent login duplicated users")
		}
		userID = r.User.ID
		login = r
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate user")
	}
	refreshErrors := make(chan error, 2)
	refreshed := make(chan TokenResponse, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := s.RefreshSession(ctx, login.RefreshToken)
			refreshErrors <- e
			refreshed <- r
		}()
	}
	wg.Wait()
	close(refreshErrors)
	close(refreshed)
	successes, rejected := 0, 0
	for err := range refreshErrors {
		if err == nil {
			successes++
		} else if errors.Is(err, ErrUnauthenticated) {
			rejected++
		} else {
			t.Fatal(err)
		}
	}
	if successes != 1 || rejected != 1 {
		t.Fatal("concurrent refresh was not serialized")
	}
	for r := range refreshed {
		if r.AccessToken != "" {
			if _, err := s.Authenticate(ctx, r.AccessToken); !errors.Is(err, ErrUnauthenticated) {
				t.Fatal("replay did not revoke winning rotation")
			}
		}
	}
}

func TestPostgresExpiredAndDisabledSessions(t *testing.T) {
	s, pool := sessionTestStore(t)
	ctx := context.Background()
	login := loginTestUser(t, s, "subject", "user@gmail.com")
	if _, err := pool.Exec(ctx, `UPDATE auth_tokens SET created_at=NOW()-interval '2 hours',expires_at=NOW()-interval '1 hour' WHERE token_hash=$1`, tokenHash(login.AccessToken)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, login.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("expired access accepted")
	}
	rotated, err := s.RefreshSession(ctx, login.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE users SET status='disabled' WHERE id=$1`, login.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Authenticate(ctx, rotated.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("disabled access accepted")
	}
	if _, err = s.RefreshSession(ctx, rotated.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("disabled refresh accepted")
	}
	c := testChallenge(t, s)
	if _, err = s.LoginGoogle(ctx, c.ChallengeID, GoogleIdentity{Subject: "subject", Email: "user@gmail.com", DisplayName: "An", Nonce: c.Nonce}); !errors.Is(err, ErrDisabled) {
		t.Fatal("disabled login accepted")
	}
}
