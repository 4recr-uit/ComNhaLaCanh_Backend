package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestPasswordResetAtomicAndRevokesSessions(t *testing.T) {
	s, pool := sessionTestStore(t)
	ctx := context.Background()
	h := NewPasswordHasher(1)
	oldHash, err := h.Hash(ctx, "mat khau cu rat dai")
	if err != nil {
		t.Fatal(err)
	}
	login, err := s.RegisterEmail(ctx, EmailUser{DisplayName: "An", Email: "an@example.com", PasswordHash: oldHash})
	if err != nil {
		t.Fatal(err)
	}
	token, _ := randomToken()
	other, _ := randomToken()
	if ok, err := s.CreatePasswordReset(ctx, "an@example.com", token); err != nil || !ok {
		t.Fatalf("create: %v %v", ok, err)
	}
	if ok, err := s.CreatePasswordReset(ctx, "missing@example.com", other); err != nil || ok {
		t.Fatalf("missing: %v %v", ok, err)
	}
	newHash, err := h.Hash(ctx, "mat khau moi rat dai")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- s.ResetPassword(ctx, token, newHash) }()
	}
	wg.Wait()
	close(results)
	successes, invalid := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, ErrInvalidInput) {
			invalid++
		} else {
			t.Fatal(err)
		}
	}
	if successes != 1 || invalid != 1 {
		t.Fatalf("success=%d invalid=%d", successes, invalid)
	}
	if _, err = s.Authenticate(ctx, login.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("old access: %v", err)
	}
	if _, err = s.RefreshSession(ctx, login.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("old refresh: %v", err)
	}
	if _, err = s.LoginEmail(ctx, login.User.ID, oldHash); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("stale login: %v", err)
	}
	if _, err = s.LoginEmail(ctx, login.User.ID, newHash); err != nil {
		t.Fatalf("new login: %v", err)
	}
	expired, _ := randomToken()
	if ok, err := s.CreatePasswordReset(ctx, "an@example.com", expired); !ok || err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE password_reset_tokens SET expires_at=NOW() - interval '1 minute', created_at=NOW() - interval '1 hour' WHERE token_hash=$1`, tokenHash(expired)); err != nil {
		t.Fatal(err)
	}
	if err = s.ResetPassword(ctx, expired, newHash); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expired: %v", err)
	}
}
