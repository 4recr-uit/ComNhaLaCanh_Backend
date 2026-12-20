package auth

import (
	"context"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"google.golang.org/api/idtoken"
	"google.golang.org/api/option"
)

var (
	ErrUnauthenticated    = errors.New("authentication required")
	ErrDisabled           = errors.New("account disabled")
	ErrUnavailable        = errors.New("authentication unavailable")
	ErrInvalidInput       = errors.New("invalid authentication input")
	ErrInvalidCredentials = errors.New("invalid email or password")
)

var webClientPattern = regexp.MustCompile(`^[0-9]+-[A-Za-z0-9_-]+\.apps\.googleusercontent\.com$`)

type GoogleIdentity struct{ Subject, Email, DisplayName, Nonce string }
type GoogleVerifier interface {
	Verify(context.Context, string) (GoogleIdentity, error)
}
type GoogleTokenVerifier struct {
	validator *idtoken.Validator
	audience  string
}

func NewGoogleTokenVerifier(ctx context.Context, audience string) (*GoogleTokenVerifier, error) {
	audience = strings.TrimSpace(audience)
	if !webClientPattern.MatchString(audience) {
		return nil, ErrInvalidInput
	}
	validator, err := idtoken.NewValidator(ctx, option.WithHTTPClient(&http.Client{Timeout: 10 * time.Second}))
	if err != nil {
		return nil, err
	}
	return &GoogleTokenVerifier{validator: validator, audience: audience}, nil
}

func (v *GoogleTokenVerifier) Verify(ctx context.Context, raw string) (GoogleIdentity, error) {
	// The established Google library verifies the signature using cached Google keys.
	payload, err := v.validator.Validate(ctx, raw, v.audience)
	if err != nil {
		var networkError net.Error
		if errors.As(err, &networkError) || errors.Is(err, context.DeadlineExceeded) {
			return GoogleIdentity{}, ErrUnavailable
		}
		return GoogleIdentity{}, ErrUnauthenticated
	}
	return googleIdentity(payload, v.audience, time.Now())
}

func googleIdentity(p *idtoken.Payload, audience string, now time.Time) (GoogleIdentity, error) {
	if p == nil || p.Audience != audience || (p.Issuer != "accounts.google.com" && p.Issuer != "https://accounts.google.com") ||
		p.Expires <= now.Unix() || p.IssuedAt <= 0 || p.IssuedAt > now.Add(time.Minute).Unix() ||
		p.Subject == "" || len(p.Subject) > 255 {
		return GoogleIdentity{}, ErrUnauthenticated
	}
	email, _ := p.Claims["email"].(string)
	verified, _ := p.Claims["email_verified"].(bool)
	nonce, _ := p.Claims["nonce"].(string)
	name, _ := p.Claims["name"].(string)
	if !verified || !ValidEmail(email) || !validToken(nonce) {
		return GoogleIdentity{}, ErrUnauthenticated
	}
	if !ValidDisplayName(name) {
		name = "Người dùng Google"
	}
	return GoogleIdentity{Subject: p.Subject, Email: strings.TrimSpace(email), DisplayName: strings.TrimSpace(name), Nonce: nonce}, nil
}
