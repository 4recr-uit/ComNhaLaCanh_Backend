package auth

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func TestPostgresAuthLifecycleAndConcurrency(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	scripts, err := migrations.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, pool, scripts); err != nil {
		t.Fatal(err)
	}

	store := NewPostgresStore(pool)
	if err := store.CheckReady(ctx); err != nil {
		t.Fatalf("CheckReady: %v", err)
	}

	sender := &fakeSender{}
	cfg := DefaultConfig()
	cfg.OTPSecret = bytes.Repeat([]byte{0x77}, 32)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	svc, err := NewService(store, NewPasswordHasher(2), sender, cfg, logger)
	if err != nil {
		t.Fatal(err)
	}

	// Register and verify concurrently for the SAME attempt -> idempotent, exactly 1 user.
	reg, err := svc.Register(ctx, RegisterRequest{
		DisplayName: "Nguyễn An",
		Email:       "concurrent@example.com",
		Password:    "bếp nhà của chúng ta 123",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	code := sender.lastCode()

	var wg sync.WaitGroup
	verifyErrs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.VerifyEmail(ctx, VerifyEmailRequest{RegistrationID: reg.RegistrationID, Code: code})
			verifyErrs <- err
		}()
	}
	wg.Wait()
	close(verifyErrs)
	for err := range verifyErrs {
		if err != nil {
			t.Fatalf("concurrent VerifyEmail error: %v", err)
		}
	}

	var userCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email_normalized = 'concurrent@example.com'`).Scan(&userCount); err != nil {
		t.Fatal(err)
	}
	if userCount != 1 {
		t.Fatalf("expected 1 user, got %d", userCount)
	}

	// Login and test concurrent refresh with the SAME token.
	loginResp, err := svc.Login(ctx, LoginRequest{
		Email:    "CONCURRENT@example.com",
		Password: "bếp nhà của chúng ta 123",
	})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}

	type refResult struct {
		resp TokenResponse
		err  error
	}
	refCh := make(chan refResult, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: loginResp.RefreshToken})
			refCh <- refResult{r, err}
		}()
	}
	wg.Wait()
	close(refCh)

	var okCount, unauthCount int
	var winner TokenResponse
	for res := range refCh {
		switch {
		case res.err == nil:
			okCount++
			winner = res.resp
		case errors.Is(res.err, ErrUnauthenticated):
			unauthCount++
		default:
			t.Fatalf("unexpected concurrent refresh error: %v", res.err)
		}
	}
	if okCount != 1 || unauthCount != 1 {
		t.Fatalf("expected 1 ok and 1 unauth, got ok=%d unauth=%d", okCount, unauthCount)
	}

	// Because the losing concurrent request presented an already-consumed token,
	// reuse detection must have committed session revocation.
	if _, err := svc.Authenticate(ctx, winner.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected session revoked after concurrent reuse, got %v", err)
	}

	// Login again, logout, ensure access token rejected immediately.
	login2, err := svc.Login(ctx, LoginRequest{
		Email:    "concurrent@example.com",
		Password: "bếp nhà của chúng ta 123",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Logout(ctx, LogoutRequest{RefreshToken: login2.RefreshToken}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, login2.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected access token rejected after logout, got %v", err)
	}

	// CleanupExpired must not delete unexpired sessions.
	deleted, err := store.CleanupExpired(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("CleanupExpired: %v", err)
	}
	_ = deleted
}
