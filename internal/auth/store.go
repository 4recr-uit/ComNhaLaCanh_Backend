package auth

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound       = errors.New("auth record not found")
	ErrEmailExists    = errors.New("email already registered")
	ErrInvalidAccount = errors.New("invalid verified account input")
)

// Store is the account foundation. Existing callers may depend on this minimal interface.
type Store interface {
	CreateVerifiedEmailUser(context.Context, VerifiedEmailUser) (User, error)
	FindEmailAccount(context.Context, string) (EmailAccount, error)
	UserByID(context.Context, string) (User, error)
}

// RegistrationAttempt mirrors a row in registration_attempts.
type RegistrationAttempt struct {
	ID                  string
	Email               string
	EmailNormalized     string
	DisplayName         string
	PendingPasswordHash string
	CodeHMAC            []byte
	CodeVersion         int
	CodeExpiresAt       time.Time
	AttemptExpiresAt    time.Time
	FailedAttempts      int
	ResendCount         int
	ResendAfter         time.Time
	CompletedAt         *time.Time
	UserID              string
}

// VerifyAction describes the atomic state transition returned by VerifyRegistrationAttempt.
type VerifyAction int

const (
	VerifyRejectInvalid VerifyAction = iota
	VerifyRejectRateLimited
	VerifyIncrementFailure
	VerifyAlreadyCompleted
	VerifyComplete
)

// VerifyDecision is produced while holding the row lock on registration_attempts.
type VerifyDecision struct {
	Action     VerifyAction
	RetryAfter time.Duration
}

// RegistrationStore persists and atomically verifies email registration challenges.
type RegistrationStore interface {
	CreateRegistrationAttempt(ctx context.Context, attempt RegistrationAttempt) error
	DeleteRegistrationAttempt(ctx context.Context, id string) error
	GetRegistrationAttempt(ctx context.Context, id string) (RegistrationAttempt, error)
	VerifyRegistrationAttempt(ctx context.Context, id string, now time.Time, decide func(RegistrationAttempt) VerifyDecision) (VerifyDecision, error)
	RotateRegistrationCode(ctx context.Context, id string, expectedVersion int, newHMAC []byte, newCodeExpiresAt, newResendAfter time.Time) (bool, error)
}

// SessionCreate carries the hashed tokens for a newly created login session.
type SessionCreate struct {
	SessionID        string
	UserID           string
	CreatedAt        time.Time
	SessionExpiresAt time.Time
	AccessTokenID    string
	AccessTokenHash  []byte
	AccessExpiresAt  time.Time
	RefreshTokenID   string
	RefreshTokenHash []byte
}

// SessionRotation reports the result of rotating a refresh token inside a transaction.
type SessionRotation struct {
	SessionID        string
	UserID           string
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
	Reused           bool
}

// SessionStore persists opaque sessions and hashed tokens.
type SessionStore interface {
	CreateSessionWithTokens(ctx context.Context, s SessionCreate) error
	RotateRefreshToken(ctx context.Context, refreshHash []byte, now time.Time, newAccessID string, newAccessHash []byte, newRefreshID string, newRefreshHash []byte, accessTTL time.Duration) (SessionRotation, error)
	RevokeSessionByRefreshHash(ctx context.Context, refreshHash []byte, now time.Time) error
	FindActiveAccessSession(ctx context.Context, accessHash []byte, now time.Time) (User, error)
}

// CleanupStore prunes expired registration, rate-limit, access-token, and expired session rows.
type CleanupStore interface {
	CleanupExpired(ctx context.Context, now time.Time) (int64, error)
}

// Repository combines all auth persistence capabilities.
type Repository interface {
	Store
	RegistrationStore
	SessionStore
	CleanupStore
}
