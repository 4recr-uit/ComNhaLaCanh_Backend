package auth

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"comnhalacanh-backend/internal/mail"
)

type fakeSender struct {
	mu      sync.Mutex
	sent    []mail.VerificationEmail
	notices []mail.AccountExistsEmail
	err     error
}

func (f *fakeSender) SendVerification(_ context.Context, msg mail.VerificationEmail) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, msg)
	return nil
}

func (f *fakeSender) SendAccountExistsNotice(_ context.Context, msg mail.AccountExistsEmail) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.notices = append(f.notices, msg)
	return nil
}

func (f *fakeSender) noticeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.notices)
}

func (f *fakeSender) lastCode() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) == 0 {
		return ""
	}
	return f.sent[len(f.sent)-1].Code
}

func (f *fakeSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

type memToken struct {
	id         string
	sessionID  string
	hash       []byte
	kind       string
	expiresAt  time.Time
	consumedAt *time.Time
	replacedBy string
}

type memSession struct {
	id        string
	userID    string
	expiresAt time.Time
	revokedAt *time.Time
}

type memRepo struct {
	mu          sync.Mutex
	users       map[string]User
	usersByMail map[string]string
	creds       map[string]string
	attempts    map[string]RegistrationAttempt
	sessions    map[string]memSession
	tokens      map[string]memToken // keyed by string(hash)
}

func newMemRepo() *memRepo {
	return &memRepo{
		users:       map[string]User{},
		usersByMail: map[string]string{},
		creds:       map[string]string{},
		attempts:    map[string]RegistrationAttempt{},
		sessions:    map[string]memSession{},
		tokens:      map[string]memToken{},
	}
}

func (m *memRepo) CreateVerifiedEmailUser(_ context.Context, in VerifiedEmailUser) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	norm := NormalizeEmail(in.Email)
	if _, exists := m.usersByMail[norm]; exists {
		return User{}, ErrEmailExists
	}
	id, err := newID()
	if err != nil {
		return User{}, err
	}
	u := User{ID: id, DisplayName: strings.TrimSpace(in.DisplayName), Email: strings.TrimSpace(in.Email), EmailVerified: true, Status: "active", CreatedAt: in.VerifiedAt}
	m.users[id] = u
	m.usersByMail[norm] = id
	m.creds[id] = in.PasswordHash
	return u, nil
}

func (m *memRepo) FindEmailAccount(_ context.Context, email string) (EmailAccount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.usersByMail[NormalizeEmail(email)]
	if !ok {
		return EmailAccount{}, ErrNotFound
	}
	return EmailAccount{User: m.users[id], PasswordHash: m.creds[id]}, nil
}

func (m *memRepo) UserByID(_ context.Context, id string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (m *memRepo) CreateRegistrationAttempt(_ context.Context, a RegistrationAttempt) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := a
	cp.CodeHMAC = append([]byte(nil), a.CodeHMAC...)
	m.attempts[a.ID] = cp
	return nil
}

func (m *memRepo) DeleteRegistrationAttempt(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.attempts[id]; ok && a.CompletedAt == nil {
		delete(m.attempts, id)
	}
	return nil
}

func (m *memRepo) GetRegistrationAttempt(_ context.Context, id string) (RegistrationAttempt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.attempts[id]
	if !ok {
		return RegistrationAttempt{}, ErrNotFound
	}
	a.CodeHMAC = append([]byte(nil), a.CodeHMAC...)
	return a, nil
}

func (m *memRepo) VerifyRegistrationAttempt(_ context.Context, id string, now time.Time, decide func(RegistrationAttempt) VerifyDecision) (VerifyDecision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.attempts[id]
	if !ok {
		return VerifyDecision{Action: VerifyRejectInvalid}, ErrNotFound
	}
	d := decide(a)
	switch d.Action {
	case VerifyIncrementFailure:
		a.FailedAttempts++
		m.attempts[id] = a
	case VerifyComplete:
		if a.PendingPasswordHash == "" {
			a.FailedAttempts++
			m.attempts[id] = a
			return VerifyDecision{Action: VerifyRejectInvalid}, nil
		}
		if _, exists := m.usersByMail[a.EmailNormalized]; exists {
			a.PendingPasswordHash = ""
			a.FailedAttempts++
			m.attempts[id] = a
			return VerifyDecision{Action: VerifyRejectInvalid}, nil
		}
		uid, _ := newID()
		m.users[uid] = User{ID: uid, DisplayName: a.DisplayName, Email: a.Email, EmailVerified: true, Status: "active", CreatedAt: now}
		m.usersByMail[a.EmailNormalized] = uid
		m.creds[uid] = a.PendingPasswordHash
		t := now
		a.CompletedAt = &t
		a.UserID = uid
		a.PendingPasswordHash = ""
		m.attempts[id] = a
	}
	return d, nil
}

func (m *memRepo) RotateRegistrationCode(_ context.Context, id string, expectedVersion int, newHMAC []byte, newCodeExpiresAt, newResendAfter time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.attempts[id]
	if !ok || a.CompletedAt != nil || a.CodeVersion != expectedVersion {
		return false, nil
	}
	a.CodeHMAC = append([]byte(nil), newHMAC...)
	a.CodeVersion++
	if newCodeExpiresAt.After(a.AttemptExpiresAt) {
		newCodeExpiresAt = a.AttemptExpiresAt
	}
	a.CodeExpiresAt = newCodeExpiresAt
	a.ResendCount++
	a.ResendAfter = newResendAfter
	m.attempts[id] = a
	return true, nil
}

func (m *memRepo) CreateSessionWithTokens(_ context.Context, sc SessionCreate) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[sc.SessionID] = memSession{id: sc.SessionID, userID: sc.UserID, expiresAt: sc.SessionExpiresAt}
	m.tokens[string(sc.AccessTokenHash)] = memToken{id: sc.AccessTokenID, sessionID: sc.SessionID, hash: append([]byte(nil), sc.AccessTokenHash...), kind: "access", expiresAt: sc.AccessExpiresAt}
	m.tokens[string(sc.RefreshTokenHash)] = memToken{id: sc.RefreshTokenID, sessionID: sc.SessionID, hash: append([]byte(nil), sc.RefreshTokenHash...), kind: "refresh", expiresAt: sc.SessionExpiresAt}
	return nil
}

func (m *memRepo) RotateRefreshToken(_ context.Context, refreshHash []byte, now time.Time, newAccessID string, newAccessHash []byte, newRefreshID string, newRefreshHash []byte, accessTTL time.Duration) (SessionRotation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tok, ok := m.tokens[string(refreshHash)]
	if !ok || tok.kind != "refresh" {
		return SessionRotation{}, ErrUnauthenticated
	}
	sess := m.sessions[tok.sessionID]
	if tok.consumedAt != nil {
		if sess.revokedAt == nil {
			t := now
			sess.revokedAt = &t
			m.sessions[sess.id] = sess
		}
		return SessionRotation{SessionID: sess.id, UserID: sess.userID, Reused: true}, ErrUnauthenticated
	}
	if sess.revokedAt != nil || !now.Before(sess.expiresAt) || !now.Before(tok.expiresAt) {
		return SessionRotation{}, ErrUnauthenticated
	}
	u := m.users[sess.userID]
	if u.Status != "active" {
		return SessionRotation{}, ErrForbidden
	}
	accExp := now.Add(accessTTL)
	if accExp.After(sess.expiresAt) {
		accExp = sess.expiresAt
	}
	m.tokens[string(newAccessHash)] = memToken{id: newAccessID, sessionID: sess.id, hash: append([]byte(nil), newAccessHash...), kind: "access", expiresAt: accExp}
	m.tokens[string(newRefreshHash)] = memToken{id: newRefreshID, sessionID: sess.id, hash: append([]byte(nil), newRefreshHash...), kind: "refresh", expiresAt: sess.expiresAt}
	t := now
	tok.consumedAt = &t
	tok.replacedBy = newRefreshID
	m.tokens[string(refreshHash)] = tok
	return SessionRotation{SessionID: sess.id, UserID: sess.userID, AccessExpiresAt: accExp, RefreshExpiresAt: sess.expiresAt}, nil
}

func (m *memRepo) RevokeSessionByRefreshHash(_ context.Context, refreshHash []byte, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tok, ok := m.tokens[string(refreshHash)]
	if !ok || tok.kind != "refresh" {
		return nil
	}
	sess := m.sessions[tok.sessionID]
	if sess.revokedAt == nil {
		t := now
		sess.revokedAt = &t
		m.sessions[sess.id] = sess
	}
	return nil
}

func (m *memRepo) FindActiveAccessSession(_ context.Context, accessHash []byte, now time.Time) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tok, ok := m.tokens[string(accessHash)]
	if !ok || tok.kind != "access" {
		return User{}, ErrUnauthenticated
	}
	sess := m.sessions[tok.sessionID]
	if sess.revokedAt != nil || !now.Before(tok.expiresAt) || !now.Before(sess.expiresAt) {
		return User{}, ErrUnauthenticated
	}
	u := m.users[sess.userID]
	if u.Status != "active" {
		return User{}, ErrForbidden
	}
	return u, nil
}

func (m *memRepo) CleanupExpired(_ context.Context, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for id, a := range m.attempts {
		if a.AttemptExpiresAt.Before(now) {
			delete(m.attempts, id)
			n++
		}
	}
	return n, nil
}

func newTestService(t *testing.T) (*Service, *memRepo, *fakeSender, *time.Time) {
	t.Helper()
	repo := newMemRepo()
	sender := &fakeSender{}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cfg := DefaultConfig()
	cfg.OTPSecret = bytes.Repeat([]byte{0x42}, 32)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	svc, err := NewService(repo, NewPasswordHasher(2), sender, cfg, logger)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	svc.nowFn = func() time.Time { return now }
	return svc, repo, sender, &now
}

func TestService_FullRegisterVerifyLoginRefreshLogoutFlow(t *testing.T) {
	ctx := context.Background()
	svc, _, sender, now := newTestService(t)

	reg, err := svc.Register(ctx, RegisterRequest{
		DisplayName: "Nguyễn An",
		Email:       "An+Kitchen@example.com",
		Password:    "  bếp nhà của chúng ta  ",
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if reg.ExpiresIn != 600 || reg.ResendAfter != 60 || !ValidUUID(reg.RegistrationID) {
		t.Fatalf("unexpected register response: %+v", reg)
	}

	code := sender.lastCode()
	if !ValidOTPCode(code) {
		t.Fatalf("expected 6-digit OTP, got %q", code)
	}

	// Wrong registrationId must fail even with the valid code.
	otherID, _ := newID()
	if _, err := svc.VerifyEmail(ctx, VerifyEmailRequest{RegistrationID: otherID, Code: code}); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("expected ErrInvalidCode for wrong registrationId, got %v", err)
	}

	// Verify succeeds and creates account.
	vr, err := svc.VerifyEmail(ctx, VerifyEmailRequest{RegistrationID: reg.RegistrationID, Code: code})
	if err != nil || vr.Status != "verified" {
		t.Fatalf("VerifyEmail: %+v %v", vr, err)
	}

	// Idempotent retry with the exact same code within TTL succeeds.
	vr2, err := svc.VerifyEmail(ctx, VerifyEmailRequest{RegistrationID: reg.RegistrationID, Code: code})
	if err != nil || vr2.Status != "verified" {
		t.Fatalf("VerifyEmail retry: %+v %v", vr2, err)
	}

	// Login works with preserved whitespace & case-insensitive email.
	loginResp, err := svc.Login(ctx, LoginRequest{
		Email:    "an+kitchen@EXAMPLE.com",
		Password: "  bếp nhà của chúng ta  ",
	})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if loginResp.TokenType != "Bearer" || loginResp.ExpiresIn != 900 || len(loginResp.AccessToken) != 43 || len(loginResp.RefreshToken) != 43 {
		t.Fatalf("unexpected token response: %+v", loginResp)
	}
	origRefreshExp := loginResp.RefreshExpiresAt

	// Authenticate /v1/me succeeds with access token, rejects refresh token.
	u, err := svc.Authenticate(ctx, loginResp.AccessToken)
	if err != nil || u.Email != "An+Kitchen@example.com" || !u.EmailVerified {
		t.Fatalf("Authenticate: %+v %v", u, err)
	}
	if _, err := svc.Authenticate(ctx, loginResp.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected refresh token rejected for access auth, got %v", err)
	}

	// Advance 1 day and refresh: must rotate tokens and NOT extend absolute expiry.
	*now = now.Add(24 * time.Hour)
	refResp, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: loginResp.RefreshToken})
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if !refResp.RefreshExpiresAt.Equal(origRefreshExp) {
		t.Fatalf("refresh extended session expiry: got %v want %v", refResp.RefreshExpiresAt, origRefreshExp)
	}
	if refResp.RefreshToken == loginResp.RefreshToken || refResp.AccessToken == loginResp.AccessToken {
		t.Fatal("refresh did not rotate tokens")
	}

	// Reusing old refresh token must revoke the ENTIRE session (including new tokens).
	if _, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: loginResp.RefreshToken}); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected reuse error, got %v", err)
	}
	if _, err := svc.Authenticate(ctx, refResp.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected new access token revoked after reuse, got %v", err)
	}
	if _, err := svc.Refresh(ctx, RefreshRequest{RefreshToken: refResp.RefreshToken}); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected new refresh token revoked after reuse, got %v", err)
	}

	// Logout is idempotent even for unknown/revoked token.
	if err := svc.Logout(ctx, LogoutRequest{RefreshToken: refResp.RefreshToken}); err != nil {
		t.Fatalf("Logout: %v", err)
	}
}

func TestService_ExistingEmailIsNeutralAndNeverOverwritesPassword(t *testing.T) {
	ctx := context.Background()
	svc, _, sender, now := newTestService(t)

	// Create first account.
	r1, err := svc.Register(ctx, RegisterRequest{
		DisplayName: "An",
		Email:       "an@example.com",
		Password:    "first valid passphrase 1234",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyEmail(ctx, VerifyEmailRequest{RegistrationID: r1.RegistrationID, Code: sender.lastCode()}); err != nil {
		t.Fatal(err)
	}

	// Register again with same email and different password: neutral 202 shape,
	// sends account-exists notice (NO dead OTP code!).
	r2, err := svc.Register(ctx, RegisterRequest{
		DisplayName: "Attacker",
		Email:       "AN@example.com",
		Password:    "second different passphrase 9999",
	})
	if err != nil {
		t.Fatalf("expected neutral response, got %v", err)
	}
	if r2.Message != r1.Message || r2.ExpiresIn != r1.ExpiresIn {
		t.Fatalf("response differed for existing email: %+v vs %+v", r2, r1)
	}
	if sender.count() != 1 {
		t.Fatalf("expected NO new OTP email for existing account, got %d OTPs", sender.count())
	}
	if sender.noticeCount() != 1 {
		t.Fatalf("expected 1 account-exists notice email, got %d", sender.noticeCount())
	}

	// Resend on existing-email attempt also sends notice instead of a dead OTP.
	*now = now.Add(61 * time.Second)
	if _, err := svc.ResendVerification(ctx, ResendVerificationRequest{RegistrationID: r2.RegistrationID}); err != nil {
		t.Fatalf("expected neutral resend response, got %v", err)
	}
	if sender.count() != 1 || sender.noticeCount() != 2 {
		t.Fatalf("expected resend to send notice only: otps=%d notices=%d", sender.count(), sender.noticeCount())
	}

	// Verifying the second attempt must fail and NOT overwrite password.
	if _, err := svc.VerifyEmail(ctx, VerifyEmailRequest{RegistrationID: r2.RegistrationID, Code: sender.lastCode()}); !errors.Is(err, ErrInvalidCode) {
		t.Fatalf("expected second verify to fail, got %v", err)
	}
	if _, err := svc.Login(ctx, LoginRequest{Email: "an@example.com", Password: "first valid passphrase 1234"}); err != nil {
		t.Fatalf("original password should still work: %v", err)
	}
	if _, err := svc.Login(ctx, LoginRequest{Email: "an@example.com", Password: "second different passphrase 9999"}); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("attacker password must not work: %v", err)
	}
}

func TestService_ResendInvalidatesOldCodeWithoutResettingFailuresOrExpiry(t *testing.T) {
	ctx := context.Background()
	svc, _, sender, now := newTestService(t)

	reg, err := svc.Register(ctx, RegisterRequest{
		DisplayName: "An",
		Email:       "resend@example.com",
		Password:    "a sufficiently long passphrase",
	})
	if err != nil {
		t.Fatal(err)
	}
	firstCode := sender.lastCode()

	// Burn 4 wrong attempts.
	for i := 0; i < 4; i++ {
		bad := "000000"
		if bad == firstCode {
			bad = "111111"
		}
		if _, err := svc.VerifyEmail(ctx, VerifyEmailRequest{RegistrationID: reg.RegistrationID, Code: bad}); !errors.Is(err, ErrInvalidCode) {
			t.Fatalf("attempt %d: got %v", i+1, err)
		}
	}

	// Resend during cooldown returns RateLimitError.
	var rlErr *RateLimitError
	if _, err := svc.ResendVerification(ctx, ResendVerificationRequest{RegistrationID: reg.RegistrationID}); !errors.As(err, &rlErr) {
		t.Fatalf("expected RateLimitError during cooldown, got %v", err)
	}

	// Advance past cooldown; mail failure must NOT invalidate old code.
	*now = now.Add(61 * time.Second)
	sender.err = errors.New("smtp down")
	if _, err := svc.ResendVerification(ctx, ResendVerificationRequest{RegistrationID: reg.RegistrationID}); !errors.Is(err, ErrMailUnavailable) {
		t.Fatalf("expected ErrMailUnavailable, got %v", err)
	}
	sender.err = nil

	// Successful resend invalidates first code.
	if _, err := svc.ResendVerification(ctx, ResendVerificationRequest{RegistrationID: reg.RegistrationID}); err != nil {
		t.Fatalf("ResendVerification: %v", err)
	}
	newCode := sender.lastCode()
	if sender.count() != 2 {
		t.Fatalf("expected 2 sent emails, got %d", sender.count())
	}

	// 5th wrong attempt (even using old code) triggers lockout because failed_attempts was NOT reset.
	if firstCode != newCode {
		if _, err := svc.VerifyEmail(ctx, VerifyEmailRequest{RegistrationID: reg.RegistrationID, Code: firstCode}); !errors.As(err, &rlErr) {
			t.Fatalf("expected lockout on 5th failure with old code, got %v", err)
		}
	}
}

func TestService_DisabledUserRevealedOnlyAfterValidPassword(t *testing.T) {
	ctx := context.Background()
	svc, repo, sender, _ := newTestService(t)

	reg, err := svc.Register(ctx, RegisterRequest{
		DisplayName: "An",
		Email:       "disabled@example.com",
		Password:    "a sufficiently long passphrase",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyEmail(ctx, VerifyEmailRequest{RegistrationID: reg.RegistrationID, Code: sender.lastCode()}); err != nil {
		t.Fatal(err)
	}
	uid := repo.usersByMail["disabled@example.com"]
	u := repo.users[uid]
	u.Status = "disabled"
	repo.users[uid] = u

	// Wrong password must still return 401 UNAUTHENTICATED, not 403.
	if _, err := svc.Login(ctx, LoginRequest{Email: "disabled@example.com", Password: "wrong passphrase here"}); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected ErrUnauthenticated for wrong password on disabled user, got %v", err)
	}
	// Correct password returns 403 FORBIDDEN.
	if _, err := svc.Login(ctx, LoginRequest{Email: "disabled@example.com", Password: "a sufficiently long passphrase"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for valid password on disabled user, got %v", err)
	}
}

func TestService_CommonPasswordBlocked(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _ := newTestService(t)

	_, err := svc.Register(ctx, RegisterRequest{
		DisplayName: "An",
		Email:       "weak@example.com",
		Password:    "password1234567",
	})
	var valErr *ValidationError
	if !errors.As(err, &valErr) || valErr.FieldErrors["password"] == "" {
		t.Fatalf("expected validation error for common password, got %v", err)
	}
}

func TestService_RegisterMailFailureCleansAttempt(t *testing.T) {
	ctx := context.Background()
	svc, repo, sender, _ := newTestService(t)
	sender.err = errors.New("smtp refused")

	_, err := svc.Register(ctx, RegisterRequest{
		DisplayName: "An",
		Email:       "mailfail@example.com",
		Password:    "a sufficiently long passphrase",
	})
	if !errors.Is(err, ErrMailUnavailable) {
		t.Fatalf("expected ErrMailUnavailable, got %v", err)
	}
	if len(repo.attempts) != 0 {
		t.Fatalf("expected unmailed attempt removed, found %d", len(repo.attempts))
	}
}
