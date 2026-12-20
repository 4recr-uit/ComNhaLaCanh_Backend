package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"comnhalacanh-backend/internal/auth"
	"comnhalacanh-backend/internal/catalog"
)

type fixtureCase struct {
	Operation string          `json:"operation"`
	Method    string          `json:"method"`
	Path      string          `json:"path"`
	Status    int             `json:"status"`
	Request   json.RawMessage `json:"request"`
	Response  json.RawMessage `json:"response"`
}

type fixtureFile struct {
	Cases []fixtureCase `json:"cases"`
}

type stubAuthService struct {
	registerFn func(context.Context, auth.RegisterRequest) (auth.RegistrationResponse, error)
	verifyFn   func(context.Context, auth.VerifyEmailRequest) (auth.VerificationResponse, error)
	resendFn   func(context.Context, auth.ResendVerificationRequest) (auth.ResendVerificationResponse, error)
	loginFn    func(context.Context, auth.LoginRequest) (auth.LoginResponse, error)
	refreshFn  func(context.Context, auth.RefreshRequest) (auth.TokenResponse, error)
	logoutFn   func(context.Context, auth.LogoutRequest) error
	authFn     func(context.Context, string) (auth.User, error)
}

func (s *stubAuthService) Register(ctx context.Context, r auth.RegisterRequest) (auth.RegistrationResponse, error) {
	return s.registerFn(ctx, r)
}
func (s *stubAuthService) VerifyEmail(ctx context.Context, r auth.VerifyEmailRequest) (auth.VerificationResponse, error) {
	return s.verifyFn(ctx, r)
}
func (s *stubAuthService) ResendVerification(ctx context.Context, r auth.ResendVerificationRequest) (auth.ResendVerificationResponse, error) {
	return s.resendFn(ctx, r)
}
func (s *stubAuthService) Login(ctx context.Context, r auth.LoginRequest) (auth.LoginResponse, error) {
	return s.loginFn(ctx, r)
}
func (s *stubAuthService) Refresh(ctx context.Context, r auth.RefreshRequest) (auth.TokenResponse, error) {
	return s.refreshFn(ctx, r)
}
func (s *stubAuthService) Logout(ctx context.Context, r auth.LogoutRequest) error {
	return s.logoutFn(ctx, r)
}
func (s *stubAuthService) Authenticate(ctx context.Context, t string) (auth.User, error) {
	return s.authFn(ctx, t)
}

func newTestCatalogStore(t *testing.T) catalog.Store {
	t.Helper()
	ds, err := catalog.LoadDatasetFromFile(filepath.Join("..", "..", "data", "seed.json"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func loadAuthFixture(t *testing.T) fixtureFile {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "contracts", "auth-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f fixtureFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestAuthRoutesMatchSharedFixture(t *testing.T) {
	fix := loadAuthFixture(t)
	byOp := map[string]fixtureCase{}
	for _, c := range fix.Cases {
		byOp[c.Operation] = c
	}

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	stub := &stubAuthService{
		registerFn: func(_ context.Context, req auth.RegisterRequest) (auth.RegistrationResponse, error) {
			var out auth.RegistrationResponse
			_ = json.Unmarshal(byOp["register"].Response, &out)
			return out, nil
		},
		verifyFn: func(_ context.Context, req auth.VerifyEmailRequest) (auth.VerificationResponse, error) {
			var out auth.VerificationResponse
			_ = json.Unmarshal(byOp["verify"].Response, &out)
			return out, nil
		},
		resendFn: func(_ context.Context, req auth.ResendVerificationRequest) (auth.ResendVerificationResponse, error) {
			var out auth.ResendVerificationResponse
			_ = json.Unmarshal(byOp["resend"].Response, &out)
			return out, nil
		},
		loginFn: func(_ context.Context, req auth.LoginRequest) (auth.LoginResponse, error) {
			var out auth.LoginResponse
			_ = json.Unmarshal(byOp["login"].Response, &out)
			return out, nil
		},
		refreshFn: func(_ context.Context, req auth.RefreshRequest) (auth.TokenResponse, error) {
			var out auth.TokenResponse
			_ = json.Unmarshal(byOp["refresh"].Response, &out)
			return out, nil
		},
		logoutFn: func(_ context.Context, req auth.LogoutRequest) error {
			return nil
		},
		authFn: func(_ context.Context, tok string) (auth.User, error) {
			var out auth.User
			_ = json.Unmarshal(byOp["me"].Response, &out)
			return out, nil
		},
	}

	h := NewHandler(ServerConfig{
		Store:       newTestCatalogStore(t),
		Logger:      logger,
		AuthService: stub,
	})

	for _, c := range fix.Cases {
		if c.Operation == "login_invalid" {
			continue
		}
		t.Run(c.Operation, func(t *testing.T) {
			var body io.Reader
			if len(c.Request) > 0 {
				body = bytes.NewReader(c.Request)
			}
			req := httptest.NewRequest(c.Method, c.Path, body)
			req.Header.Set("Content-Type", "application/json")
			if c.Operation == "me" {
				req.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != c.Status {
				t.Fatalf("status got %d want %d body=%s", rec.Code, c.Status, rec.Body.String())
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
				t.Fatalf("expected Cache-Control: no-store, got %q", cc)
			}
			if c.Status == http.StatusNoContent {
				if rec.Body.Len() != 0 {
					t.Fatalf("expected empty 204 body, got %q", rec.Body.String())
				}
				return
			}
			var got, want any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode got: %v", err)
			}
			if err := json.Unmarshal(c.Response, &want); err != nil {
				t.Fatalf("decode want: %v", err)
			}
			gotBytes, _ := json.Marshal(got)
			wantBytes, _ := json.Marshal(want)
			if string(gotBytes) != string(wantBytes) {
				t.Fatalf("body mismatch:\ngot:  %s\nwant: %s", gotBytes, wantBytes)
			}
		})
	}

	// Ensure logs never leak sensitive values.
	logs := logBuf.String()
	for _, secret := range []string{
		"An+Kitchen@example.com",
		"bếp nhà của chúng ta",
		"012345",
		strings.Repeat("A", 43),
		strings.Repeat("B", 43),
		strings.Repeat("C", 43),
		strings.Repeat("D", 43),
	} {
		if strings.Contains(logs, secret) {
			t.Fatalf("log leaked sensitive value %q", secret)
		}
	}
}

func TestAuthHandlers_StrictJSONAndNoStoreOnErrors(t *testing.T) {
	stub := &stubAuthService{
		loginFn: func(_ context.Context, _ auth.LoginRequest) (auth.LoginResponse, error) {
			return auth.LoginResponse{}, auth.ErrUnauthenticated
		},
	}
	h := NewHandler(ServerConfig{
		Store:       newTestCatalogStore(t),
		Logger:      slog.New(slog.NewJSONHandler(io.Discard, nil)),
		AuthService: stub,
	})

	// Unknown field rejected.
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"a@b.com","password":"x","extra":1}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unknown field: status=%d cc=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}

	// Trailing data rejected.
	req = httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"a@b.com","password":"x"}{}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("trailing data: status=%d", rec.Code)
	}

	// Oversized body rejected.
	big := `{"email":"a@b.com","password":"` + strings.Repeat("x", 20000) + `"}`
	req = httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(big))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized body: status=%d", rec.Code)
	}

	// /v1/me without Authorization header returns 401 with no-store.
	req = httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("/v1/me no auth: status=%d cc=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}

	// Login failure rate limiting returns 429 with Retry-After.
	rl := DefaultAuthRateLimitConfig()
	rl.LoginMaxFailPerEmail = 2
	rl.LoginFailWindow = time.Minute
	hRL := NewHandler(ServerConfig{
		Store:          newTestCatalogStore(t),
		Logger:         slog.New(slog.NewJSONHandler(io.Discard, nil)),
		AuthService:    stub,
		AuthRateLimits: &rl,
	})
	for i := 0; i < 2; i++ {
		req = httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"user@example.com","password":"wrong"}`))
		rec = httptest.NewRecorder()
		hRL.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, rec.Code)
		}
	}
	req = httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"user@example.com","password":"wrong"}`))
	rec = httptest.NewRecorder()
	hRL.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After, got status=%d retry=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestTrustedProxies_ClientIP(t *testing.T) {
	proxies := parseTrustedProxies([]string{"10.0.0.0/8", "127.0.0.1"})

	// Untrusted source cannot spoof X-Forwarded-For.
	r1 := httptest.NewRequest(http.MethodGet, "/", nil)
	r1.RemoteAddr = "203.0.113.5:12345"
	r1.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := proxies.clientIP(r1); got != "203.0.113.5" {
		t.Fatalf("untrusted spoofed IP got %q", got)
	}

	// Trusted proxy forwards real client IP.
	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.RemoteAddr = "10.0.0.2:443"
	r2.Header.Set("X-Forwarded-For", "198.51.100.7, 10.0.0.2")
	if got := proxies.clientIP(r2); got != "198.51.100.7" {
		t.Fatalf("trusted forwarded IP got %q", got)
	}
}

func TestAuthDisabled_PublicCatalogStillWorks(t *testing.T) {
	h := NewHandler(ServerConfig{
		Store:  newTestCatalogStore(t),
		Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)),
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/recipes", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for guest /v1/recipes, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for /v1/me when auth disabled, got %d", rec.Code)
	}
}
