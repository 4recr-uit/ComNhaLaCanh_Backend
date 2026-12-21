package mail

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestResendPasswordReset(t *testing.T) {
	s, err := NewResend("test-key", "no-reply@mail.hdatuan.dev", "https://hdatuan.dev/reset-password")
	if err != nil {
		t.Fatal(err)
	}
	s.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.resend.com/emails" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatal("incorrect request")
		}
		var payload struct {
			From string   `json:"from"`
			To   []string `json:"to"`
			Text string   `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.From != "no-reply@mail.hdatuan.dev" || len(payload.To) != 1 || payload.To[0] != "a@example.com" || !strings.Contains(payload.Text, "https://hdatuan.dev/reset-password?token=token123") {
			t.Fatal("incorrect payload")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header)}, nil
	})
	if err = s.SendPasswordReset(context.Background(), "a@example.com", "token123"); err != nil {
		t.Fatal(err)
	}
}
func TestResendRejectsUnsafeConfiguration(t *testing.T) {
	for _, u := range []string{"http://hdatuan.dev/reset", "https://user@hdatuan.dev/reset", "https://hdatuan.dev/reset?token=x", "https://hdatuan.dev/reset#fragment", "https://hdatuan.dev/reset", "https://mail.hdatuan.dev/reset-password"} {
		if _, err := NewResend("key", "sender", u); err == nil {
			t.Fatalf("accepted %s", u)
		}
	}
}
