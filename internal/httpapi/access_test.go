package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"comnhalacanh-backend/internal/auth"
	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/chat"
	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

const accessChatBody = `{"turnId":"access-1","recipeId":"thit-kho-trung","servings":2,"message":"Hướng dẫn nấu món này"}`

type countedInference struct{ calls atomic.Int32 }

func (c *countedInference) Generate(ctx context.Context, input chat.InferenceInput) (chat.ModelReply, error) {
	c.calls.Add(1)
	return chat.NewLocalGroundedClient().Generate(ctx, input)
}

type rejectedChatAccount struct {
	chatTestAccounts
	err error
}

func (s rejectedChatAccount) Me(context.Context, string) (auth.User, error) {
	return auth.User{}, s.err
}

func accessHandler(t *testing.T, accounts AuthService, client chat.InferenceClient) http.Handler {
	t.Helper()
	ds, err := catalog.LoadDatasetFromFile("../../data/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	store, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	return NewHandler(ServerConfig{Auth: accounts, Store: store, ChatClient: client,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

func TestChatAuthenticatesBeforeReadingContentOrCallingInference(t *testing.T) {
	client := &countedInference{}
	h := accessHandler(t, chatTestAccounts{}, client)
	for _, header := range []string{"", "Basic test-chat-access", "Bearer", "Bearer a b", "Bearer invalid-token"} {
		r := httptest.NewRequest("POST", "/v1/chat", strings.NewReader("invalid JSON"))
		r.Header.Set("Authorization", header)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var envelope ErrorEnvelope
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if w.Code != 401 || envelope.Error.Code != CodeUnauthenticated || envelope.Error.Retryable || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("header %q: %d %s", header, w.Code, w.Body.String())
		}
	}
	if client.calls.Load() != 0 {
		t.Fatal("guest triggered inference")
	}
	if w := authRequest(t, h, "POST", "/v1/chat", accessChatBody, "test-chat-access"); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if client.calls.Load() != 1 {
		t.Fatal("authenticated chat did not reach inference once")
	}
	for _, path := range []string{"/v1/ingredients", "/v1/recipes", "/v1/recipes/thit-kho-trung?servings=2"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatalf("public API %s: %d", path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/recommendations", strings.NewReader(`{"servings":2}`)))
	if w.Code != 200 {
		t.Fatalf("guest recommendation rejected: %d %s", w.Code, w.Body.String())
	}
}

func TestChatNeverFallsBackToAnonymousAccess(t *testing.T) {
	for _, c := range []struct {
		name     string
		accounts AuthService
		token    string
		status   int
	}{
		{"guest without auth service", nil, "", 401},
		{"auth not configured", nil, "test-chat-access", 503},
		{"expired or revoked", rejectedChatAccount{err: auth.ErrUnauthenticated}, "test-chat-access", 401},
		{"disabled", rejectedChatAccount{err: auth.ErrDisabled}, "test-chat-access", 403},
		{"auth unavailable", rejectedChatAccount{err: auth.ErrUnavailable}, "test-chat-access", 503},
	} {
		t.Run(c.name, func(t *testing.T) {
			client := &countedInference{}
			w := authRequest(t, accessHandler(t, c.accounts, client), "POST", "/v1/chat", accessChatBody, c.token)
			if w.Code != c.status || client.calls.Load() != 0 {
				t.Fatal(w.Code, w.Body.String(), client.calls.Load())
			}
		})
	}
}

func TestChatPostgresSessionExpiryRefreshRevocationAndAccountIsolation(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	list, _ := migrations.Embedded()
	if err := migrations.Apply(ctx, pool, list); err != nil {
		t.Fatal(err)
	}
	svc := auth.NewService(auth.NewPostgresStore(pool), nil)
	client := &countedInference{}
	h := accessHandler(t, svc, client)
	register := func(email string) auth.LoginResponse {
		result, err := svc.Register(ctx, auth.RegisterRequest{DisplayName: "Access Test", Email: email, Password: "a sufficiently long access test password"})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	a, b := register("chat-a@example.test"), register("chat-b@example.test")
	check := func(token string, status int) {
		t.Helper()
		before := client.calls.Load()
		w := authRequest(t, h, "POST", "/v1/chat", accessChatBody, token)
		if w.Code != status {
			t.Fatalf("got %d want %d: %s", w.Code, status, w.Body.String())
		}
		if status != 200 && client.calls.Load() != before {
			t.Fatal("unauthorized request reached AI")
		}
	}
	check("", 401)
	check("invalid", 401)
	check(a.AccessToken, 200)
	check(b.AccessToken, 200)
	if _, err := pool.Exec(ctx, `UPDATE auth_tokens SET created_at=now()-interval '2 hours', expires_at=now()-interval '1 hour' WHERE kind='access' AND session_id IN (SELECT id FROM auth_sessions WHERE user_id=$1)`, a.User.ID); err != nil {
		t.Fatal(err)
	}
	check(a.AccessToken, 401)
	rotated, err := svc.Refresh(ctx, a.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	check(rotated.AccessToken, 200)
	if err := svc.Logout(ctx, rotated.RefreshToken); err != nil {
		t.Fatal(err)
	}
	check(rotated.AccessToken, 401)
	check(b.AccessToken, 200)
	if _, err := pool.Exec(ctx, `UPDATE users SET status='disabled' WHERE id=$1`, b.User.ID); err != nil {
		t.Fatal(err)
	}
	check(b.AccessToken, 401)
}
