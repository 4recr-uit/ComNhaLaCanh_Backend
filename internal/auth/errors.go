package auth

import (
	"errors"
	"time"
)

var (
	// ErrInvalidCode indicates a wrong, expired, already used, or unknown verification code.
	ErrInvalidCode = errors.New("invalid or expired verification code")
	// ErrUnauthenticated indicates invalid credentials or an invalid/expired/revoked session token.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrForbidden indicates a verified credential or active session belongs to a disabled account.
	ErrForbidden = errors.New("account disabled")
	// ErrMailUnavailable indicates the mail sender could not accept the verification message.
	ErrMailUnavailable = errors.New("mail service unavailable")
	// ErrUnavailable indicates a backing store dependency is temporarily unavailable.
	ErrUnavailable = errors.New("auth service unavailable")
)

// ValidationError carries field-level messages for HTTP 400 INVALID_INPUT responses.
type ValidationError struct {
	Message     string
	FieldErrors map[string]string
}

func (e *ValidationError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return "validation failed"
}

// RateLimitError carries RetryAfter for HTTP 429 RATE_LIMITED responses.
type RateLimitError struct {
	Message    string
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return "rate limited"
}
