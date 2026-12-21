package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"comnhalacanh-backend/internal/auth"
	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

type captureRecoveryMail struct{ tokens chan string }

func (m captureRecoveryMail) SendPasswordReset(_ context.Context, _ string, token string) error {
	m.tokens <- token
	return nil
}
func TestPasswordRecoveryHTTPPostgres(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool := testdb.New(t)
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, pool, list); err != nil {
		t.Fatal(err)
	}
	ds, err := catalog.LoadDatasetFromFile("../../data/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := catalog.NewMemoryStore(ds)
	if err != nil {
		t.Fatal(err)
	}
	store := auth.NewPostgresStore(pool)
	authService := auth.NewService(store, nil)
	mail := captureRecoveryMail{make(chan string, 1)}
	recovery := auth.NewRecovery(store, mail, auth.NewPasswordHasher(1), nil)
	go recovery.Run(ctx)
	h := NewHandler(ServerConfig{Store: cat, Auth: authService, Recovery: recovery, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	call := func(path, body, bearer string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := authRequest(t, h, http.MethodPost, path, body, bearer)
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
	registered := call("/v1/auth/register", `{"displayName":"An","email":"an@example.com","password":"a sufficiently long password"}`, "", 201)
	var session auth.LoginResponse
	if err = json.Unmarshal(registered.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	secondLogin := call("/v1/auth/login", `{"email":"an@example.com","password":"a sufficiently long password"}`, "", 200)
	var second auth.LoginResponse
	if err := json.Unmarshal(secondLogin.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	call("/v1/auth/forgot-password", `{"email":"an@example.com"}`, "", 204)
	var token string
	select {
	case token = <-mail.tokens:
	case <-time.After(5 * time.Second):
		t.Fatal("mail not dispatched")
	}
	body := `{"token":"` + token + `","password":"another long password"}`
	call("/v1/auth/reset-password", body, "", 204)
	call("/v1/auth/reset-password", body, "", 400)
	for _, old := range []auth.LoginResponse{session, second} {
		if w := authRequest(t, h, http.MethodGet, "/v1/me", "", old.AccessToken); w.Code != http.StatusUnauthorized {
			t.Fatalf("old access token accepted after reset: status %d", w.Code)
		}
		call("/v1/auth/refresh", `{"refreshToken":"`+old.RefreshToken+`"}`, "", 401)
	}
	call("/v1/auth/login", `{"email":"an@example.com","password":"a sufficiently long password"}`, "", 401)
	call("/v1/auth/login", `{"email":"an@example.com","password":"another long password"}`, "", 200)
}
