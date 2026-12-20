package auth

import (
	"context"
	"google.golang.org/api/idtoken"
	"testing"
	"time"
)

func TestGoogleClaimsValidation(t *testing.T) {
	now := time.Now()
	audience := "123456-test.apps.googleusercontent.com"
	cases := []struct {
		name   string
		change func(*idtoken.Payload)
	}{
		{"issuer", func(p *idtoken.Payload) { p.Issuer = "https://example.com" }},
		{"audience", func(p *idtoken.Payload) { p.Audience = "another-app" }},
		{"expired", func(p *idtoken.Payload) { p.Expires = now.Unix() }},
		{"future issued", func(p *idtoken.Payload) { p.IssuedAt = now.Add(2 * time.Minute).Unix() }},
		{"no subject", func(p *idtoken.Payload) { p.Subject = "" }},
		{"unverified email", func(p *idtoken.Payload) { p.Claims["email_verified"] = false }},
		{"string verified", func(p *idtoken.Payload) { p.Claims["email_verified"] = "true" }},
		{"missing nonce", func(p *idtoken.Payload) { delete(p.Claims, "nonce") }},
		{"bad email", func(p *idtoken.Payload) { p.Claims["email"] = "not an email" }},
	}
	valid := func() *idtoken.Payload {
		nonce, _ := randomToken()
		return &idtoken.Payload{Issuer: "https://accounts.google.com", Audience: audience, Subject: "google-subject", IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix(),
			Claims: map[string]any{"email": "user@gmail.com", "email_verified": true, "nonce": nonce, "name": "Nguyễn An"}}
	}
	if got, err := googleIdentity(valid(), audience, now); err != nil || got.Subject != "google-subject" {
		t.Fatal("valid claims rejected", err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := valid()
			tc.change(p)
			if _, err := googleIdentity(p, audience, now); err == nil {
				t.Fatal("invalid claims accepted")
			}
		})
	}
	p := valid()
	p.Claims["name"] = ""
	if identity, err := googleIdentity(p, audience, now); err != nil || !ValidDisplayName(identity.DisplayName) {
		t.Fatal("missing Google name should use fallback")
	}
}

func TestGoogleVerifierRejectsMalformedTokenAndConfiguration(t *testing.T) {
	if _, err := NewGoogleTokenVerifier(context.Background(), ""); err == nil {
		t.Fatal("empty audience accepted")
	}
	v, err := NewGoogleTokenVerifier(context.Background(), "123456-test.apps.googleusercontent.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Verify(context.Background(), "not-a-google-id-token"); err == nil {
		t.Fatal("malformed token accepted")
	}
}
