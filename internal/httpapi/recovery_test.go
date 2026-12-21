package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeRecovery struct{}

func (fakeRecovery) Request(context.Context, string) error       { return nil }
func (fakeRecovery) Reset(context.Context, string, string) error { return nil }
func TestRecoveryEndpoints(t *testing.T) {
	mux := http.NewServeMux()
	mountRecovery(mux, fakeRecovery{})
	send := func(path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	if w := send("/v1/auth/forgot-password", `{"email":"test@example.com"}`); w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	if w := send("/v1/auth/forgot-password", `{"email":"test@example.com"}`); w.Code != 429 {
		t.Fatal(w.Code, w.Body)
	}
	if w := send("/v1/auth/reset-password", `{"token":"test","password":"test"}`); w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	if w := send("/v1/auth/reset-password", `{"token":"test","password":"test","extra":true}`); w.Code != 400 {
		t.Fatal(w.Code, w.Body)
	}
}
