package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/auth"
	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

// Only the external Google exchange is replaced in this test. Sessions use real PostgreSQL.
type fixtureGoogleVerifier struct{}

func (fixtureGoogleVerifier) Verify(_ context.Context, raw string) (auth.GoogleIdentity, error) {
	nonce, ok := strings.CutPrefix(raw, "verified-fixture:")
	if !ok {
		return auth.GoogleIdentity{}, auth.ErrUnauthenticated
	}
	return auth.GoogleIdentity{Subject: "fixture-subject", Email: "fixture@gmail.com", DisplayName: "Fixture User", Nonce: nonce}, nil
}

func authRequest(t *testing.T, h http.Handler, method, path, body, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("auth response can be cached")
	}
	return w
}

type rateLimitAuthService struct{}

func (rateLimitAuthService) Challenge(context.Context) (auth.GoogleChallenge, error) {
	return auth.GoogleChallenge{}, nil
}
func (rateLimitAuthService) Login(context.Context, auth.GoogleLoginRequest) (auth.LoginResponse, error) {
	return auth.LoginResponse{}, nil
}
func (rateLimitAuthService) Register(context.Context, auth.RegisterRequest) (auth.LoginResponse, error) {
	return auth.LoginResponse{}, nil
}
func (rateLimitAuthService) LoginEmail(context.Context, auth.LoginRequest) (auth.LoginResponse, error) {
	return auth.LoginResponse{}, nil
}
func (rateLimitAuthService) Refresh(context.Context, string) (auth.TokenResponse, error) {
	return auth.TokenResponse{}, nil
}
func (rateLimitAuthService) Logout(context.Context, string) error { return nil }
func (rateLimitAuthService) Me(context.Context, string) (auth.User, error) {
	return auth.User{ID: "profile-user"}, nil
}

func TestProfileRateLimitIsPerBearerAndDoesNotConsumeAuthPeerBucket(t *testing.T) {
	ds, err := catalog.LoadDatasetFromFile("../../data/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(ServerConfig{
		Store:  store,
		Auth:   rateLimitAuthService{},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	for i := 0; i < 61; i++ {
		w := authRequest(t, h, "GET", "/v1/me", "", "access-token-one")
		if i < 60 && w.Code != 200 {
			t.Fatalf("profile request %d returned %d before the per-token limit", i+1, w.Code)
		}
		if i == 60 && (w.Code != 429 || w.Header().Get("Retry-After") == "") {
			t.Fatalf("profile request beyond the per-token limit returned %d without Retry-After", w.Code)
		}
	}
	if w := authRequest(t, h, "GET", "/v1/me", "", "access-token-two"); w.Code != 200 {
		t.Fatalf("another bearer token shared the profile bucket: %d", w.Code)
	}
	if w := authRequest(t, h, "POST", "/v1/auth/google/challenge", "", ""); w.Code != 200 {
		t.Fatalf("profile polling consumed the shared auth bucket: %d", w.Code)
	}
}

func TestGoogleHTTPLoginRefreshMeLogout(t *testing.T) {
	pool := testdb.New(t)
	list, _ := migrations.Embedded()
	if err := migrations.Apply(context.Background(), pool, list); err != nil {
		t.Fatal(err)
	}
	ds, err := catalog.LoadDatasetFromFile("../../data/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	catalogStore, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(ServerConfig{Store: catalogStore, Auth: auth.NewService(auth.NewPostgresStore(pool), fixtureGoogleVerifier{}), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	request := func(method, path, body, token string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := authRequest(t, h, method, path, body, token)
		if w.Code != status {
			t.Fatalf("%s %s: status %d want %d", method, path, w.Code, status)
		}
		return w
	}
	c := auth.GoogleChallenge{}
	if err = json.Unmarshal(request("POST", "/v1/auth/google/challenge", "", "", 200).Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(auth.GoogleLoginRequest{IDToken: "verified-fixture:" + c.Nonce, ChallengeID: c.ChallengeID})
	var login auth.LoginResponse
	if err = json.Unmarshal(request("POST", "/v1/auth/google", string(payload), "", 200).Body.Bytes(), &login); err != nil {
		t.Fatal(err)
	}
	var me auth.User
	if err = json.Unmarshal(request("GET", "/v1/me", "", login.AccessToken, 200).Body.Bytes(), &me); err != nil || me.ID != login.User.ID {
		t.Fatal("me does not match login")
	}
	request("GET", "/v1/me", "", "", 401)
	request("POST", "/v1/auth/google", string(payload), "", 401)
	body, _ := json.Marshal(auth.RefreshRequest{RefreshToken: login.RefreshToken})
	var rotated auth.TokenResponse
	if err = json.Unmarshal(request("POST", "/v1/auth/refresh", string(body), "", 200).Body.Bytes(), &rotated); err != nil {
		t.Fatal(err)
	}
	logout, _ := json.Marshal(auth.LogoutRequest{RefreshToken: rotated.RefreshToken})
	request("POST", "/v1/auth/logout", string(logout), "", 204)
	request("POST", "/v1/auth/logout", string(logout), "", 204)
	request("GET", "/v1/me", "", rotated.AccessToken, 401)
	request("POST", "/v1/auth/refresh", string(logout), "", 401)
	for _, body := range []string{`{}`, `{"refreshToken":"bad"}`, `{"refreshToken":"bad","unexpected":1}`, `{} {}`, strings.Repeat("x", 21000)} {
		w := authRequest(t, h, "POST", "/v1/auth/refresh", body, "")
		if w.Code != 400 && w.Code != 401 {
			t.Fatal("invalid body accepted")
		}
	}
	// Profile polling is limited per bearer token and cannot consume the shared auth bucket.
	var profileLimited bool
	for i := 0; i < 65; i++ {
		w := authRequest(t, h, "GET", "/v1/me", "", login.AccessToken)
		if w.Code == 429 {
			profileLimited = true
			if w.Header().Get("Retry-After") == "" {
				t.Fatal("profile rate limit omitted Retry-After")
			}
		} else if w.Code != 401 {
			t.Fatalf("unexpected profile response while checking per-token limit: %d", w.Code)
		}
	}
	if !profileLimited {
		t.Fatal("profile rate limit missing")
	}
	request("POST", "/v1/auth/google/challenge", "", "", 200)

	// A forged forwarded IP cannot evade the dedicated auth limit.
	var limited bool
	for i := 0; i < 65; i++ {
		r := httptest.NewRequest("POST", "/v1/auth/google/challenge", nil)
		r.Header.Set("X-Forwarded-For", string(rune(i+65)))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == 429 {
			limited = true
			if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Retry-After") == "" {
				t.Fatal("bad rate limit headers")
			}
		}
	}
	if !limited {
		t.Fatal("auth rate limit missing")
	}
}

func TestEmailHTTPRegistrationLoginAndProviderCollision(t *testing.T) {
	pool := testdb.New(t)
	list, _ := migrations.Embedded()
	if err := migrations.Apply(context.Background(), pool, list); err != nil {
		t.Fatal(err)
	}
	ds, err := catalog.LoadDatasetFromFile("../../data/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	catalogStore, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	postgres := auth.NewPostgresStore(pool)
	h := NewHandler(ServerConfig{Store: catalogStore, Auth: auth.NewService(postgres, nil), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	googleHandler := NewHandler(ServerConfig{Store: catalogStore, Auth: auth.NewService(postgres, fixtureGoogleVerifier{}), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	request := func(method, path, body, token string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := authRequest(t, h, method, path, body, token)
		if w.Code != status {
			t.Fatalf("%s %s: status %d want %d; body %s", method, path, w.Code, status, w.Body.String())
		}
		return w
	}
	password := "a sufficiently long password"
	registerBody, _ := json.Marshal(auth.RegisterRequest{DisplayName: "Email User", Email: "fixture@gmail.com", Password: password})
	var registered auth.LoginResponse
	if err = json.Unmarshal(request("POST", "/v1/auth/register", string(registerBody), "", 201).Body.Bytes(), &registered); err != nil {
		t.Fatal(err)
	}
	if registered.User.EmailVerified || registered.User.Email != "fixture@gmail.com" {
		t.Fatal("email registration did not return an unverified account")
	}
	var current auth.User
	if err = json.Unmarshal(request("GET", "/v1/me", "", registered.AccessToken, 200).Body.Bytes(), &current); err != nil || current.ID != registered.User.ID || current.EmailVerified {
		t.Fatal("registration did not create a usable shared session")
	}

	wrongBody, _ := json.Marshal(auth.LoginRequest{Email: "fixture@gmail.com", Password: "wrong password"})
	wrong := request("POST", "/v1/auth/login", string(wrongBody), "", 401)
	unknownBody, _ := json.Marshal(auth.LoginRequest{Email: "missing@example.com", Password: "wrong password"})
	unknown := request("POST", "/v1/auth/login", string(unknownBody), "", 401)
	var failure func(*httptest.ResponseRecorder) (string, string)
	failure = func(w *httptest.ResponseRecorder) (string, string) {
		var envelope struct {
			Error struct {
				Code, Message string
			} `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Error.Code, envelope.Error.Message
	}
	if codeA, messageA := failure(wrong); codeA != "UNAUTHENTICATED" {
		t.Fatal("wrong password returned unexpected error", codeA, messageA)
	} else if codeB, messageB := failure(unknown); codeB != codeA || messageB != messageA {
		t.Fatal("unknown email and wrong password responses differ")
	}

	loginBody, _ := json.Marshal(auth.LoginRequest{Email: "FIXTURE@gmail.com", Password: password})
	var loggedIn auth.LoginResponse
	if err = json.Unmarshal(request("POST", "/v1/auth/login", string(loginBody), "", 200).Body.Bytes(), &loggedIn); err != nil || loggedIn.User.ID != registered.User.ID {
		t.Fatal("email login did not return the registered account")
	}
	request("POST", "/v1/auth/register", string(registerBody), "", 409)

	if w := authRequest(t, h, "POST", "/v1/auth/google/challenge", "", ""); w.Code != 503 {
		t.Fatal("Google challenge should be unavailable without Google configuration", w.Code)
	}
	challengeBody := authRequest(t, googleHandler, "POST", "/v1/auth/google/challenge", "", "").Body.Bytes()
	var challenge auth.GoogleChallenge
	if err = json.Unmarshal(challengeBody, &challenge); err != nil {
		t.Fatal(err)
	}
	googleBody, _ := json.Marshal(auth.GoogleLoginRequest{IDToken: "verified-fixture:" + challenge.Nonce, ChallengeID: challenge.ChallengeID})
	if w := authRequest(t, googleHandler, "POST", "/v1/auth/google", string(googleBody), ""); w.Code != 409 {
		t.Fatal("Google email collision should return conflict", w.Code)
	}
	var identityCount, userCount int
	if err = pool.QueryRow(context.Background(), `SELECT count(*) FROM auth_identities`).Scan(&identityCount); err != nil || identityCount != 0 {
		t.Fatal("email collision linked a Google identity", err)
	}
	if err = pool.QueryRow(context.Background(), `SELECT count(*) FROM users`).Scan(&userCount); err != nil || userCount != 1 {
		t.Fatal("email collision created a duplicate user", err)
	}
}

func TestAuthUnavailableWithoutConfiguration(t *testing.T) {
	h := setupTestServer(t, nil, 0)
	for _, path := range []string{"/v1/auth/google/challenge", "/v1/auth/google", "/v1/auth/register", "/v1/auth/login", "/v1/auth/refresh", "/v1/auth/logout"} {
		if w := authRequest(t, h, "POST", path, `{}`, ""); w.Code != 503 {
			t.Fatal(path, w.Code)
		}
	}
}
