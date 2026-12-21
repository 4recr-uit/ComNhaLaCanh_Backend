package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/auth"
	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/notebook"
	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
)

func TestNotebookHTTPPostgresContractAndAccessControl(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	list, _ := migrations.Embedded()
	if err := migrations.Apply(ctx, pool, list); err != nil {
		t.Fatal(err)
	}
	ds, _ := catalog.LoadDatasetFromFile("../../data/seed.json")
	cat, _ := catalog.NewMemoryStore(ds)
	svc := auth.NewService(auth.NewPostgresStore(pool), nil)
	h := NewHandler(ServerConfig{Auth: svc, Notebook: notebook.NewPostgresStore(pool), Store: cat, RatePerMin: 1000, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	a, err := svc.Register(ctx, auth.RegisterRequest{DisplayName: "Notebook A", Email: "notebook-a@example.test", Password: "a long notebook test password"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Register(ctx, auth.RegisterRequest{DisplayName: "Notebook B", Email: "notebook-b@example.test", Password: "a long notebook test password"})
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"", "invalid-token"} {
		for _, method := range []string{"GET", "POST"} {
			if w := authRequest(t, h, method, "/v1/me/favorites", `{}`, token); w.Code != 401 {
				t.Fatal("unauthorized request accepted", w.Code)
			}
		}
	}
	fixture, err := os.ReadFile("../../contracts/notebook-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Cases []struct {
			Operation, Path, Method string
			Status                  int
			Request, Response       json.RawMessage
		}
	}
	if err = json.Unmarshal(fixture, &contract); err != nil {
		t.Fatal(err)
	}
	for _, c := range contract.Cases {
		t.Run(c.Operation, func(t *testing.T) {
			w := authRequest(t, h, c.Method, c.Path, string(c.Request), a.AccessToken)
			if w.Code != c.Status {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			var got, want map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(c.Response, &want); err != nil {
				t.Fatal(err)
			}
			if e, ok := got["error"].(map[string]any); ok {
				delete(e, "requestId")
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v want %v", got, want)
			}
		})
	}
	for _, body := range []string{
		`{"operationId":"00000000-0000-4000-8000-000000000004","recipeId":"dish","baseRevision":2}`,
		`{"operationId":"00000000-0000-4000-8000-000000000004","recipeId":"dish","saved":false}`,
		`{"operationId":"bad","recipeId":"dish","saved":false,"baseRevision":2}`,
		`{"operationId":"00000000-0000-4000-8000-000000000004","recipeId":"dish","saved":false,"baseRevision":2,"userId":"other"}`,
		`{"operationId":"00000000-0000-4000-8000-000000000004","recipeId":"dish","saved":null,"baseRevision":2}`,
		`{}`, `{} {}`, strings.Repeat("x", 21*1024),
	} {
		if w := authRequest(t, h, "POST", "/v1/me/favorites", body, a.AccessToken); w.Code != 400 {
			t.Fatalf("invalid request %d", w.Code)
		}
	}
	add := `{"operationId":"00000000-0000-4000-8000-000000000004","recipeId":"missing-from-catalog","saved":true,"baseRevision":2}`
	if w := authRequest(t, h, "POST", "/v1/me/favorites", add, a.AccessToken); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	other := authRequest(t, h, "GET", "/v1/me/favorites", "", b.AccessToken)
	if !strings.Contains(other.Body.String(), `"savedIds":[]`) {
		t.Fatal("account data leaked", other.Body.String())
	}
	if err := svc.Logout(ctx, a.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if w := authRequest(t, h, "POST", "/v1/me/favorites", add, a.AccessToken); w.Code != 401 {
		t.Fatal("revoked session accepted", w.Code)
	}
	if _, err = pool.Exec(ctx, `UPDATE users SET status='disabled' WHERE id=$1`, b.User.ID); err != nil {
		t.Fatal(err)
	}
	if w := authRequest(t, h, "GET", "/v1/me/favorites", "", b.AccessToken); w.Code != 401 {
		t.Fatal("disabled user accepted", w.Code)
	}
}

func TestNotebookUnavailableAndNoStore(t *testing.T) {
	mux := http.NewServeMux()
	mountNotebook(mux, nil, nil)
	if w := authRequest(t, mux, "GET", "/v1/me/favorites", "", ""); w.Code != 503 {
		t.Fatal(w.Code)
	}
}
