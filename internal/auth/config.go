package auth

import (
	"errors"
	"time"
)

const (
	// MinOTPSecretBytes is the minimum allowed length for the OTP HMAC secret.
	MinOTPSecretBytes = 32
	// DefaultMaxResendCount limits resends per registration attempt.
	DefaultMaxResendCount = 5
	// DefaultHashConcurrency bounds simultaneous Argon2id operations.
	DefaultHashConcurrency = 2
	// DefaultCleanupInterval controls background pruning of expired auth rows.
	DefaultCleanupInterval = 15 * time.Minute
)

// Config holds runtime settings for the authentication service.
type Config struct {
	OTPSecret               []byte
	AccessTokenTTL          time.Duration
	SessionTTL              time.Duration
	VerificationTTL         time.Duration
	RegistrationTTL         time.Duration
	ResendCooldown          time.Duration
	MaxVerificationAttempts int
	MaxResendCount          int
	HashConcurrency         int
	CleanupInterval         time.Duration
}

// DefaultConfig returns the agreed policy defaults without any secret.
func DefaultConfig() Config {
	return Config{
		AccessTokenTTL:          AccessTokenTTL,
		SessionTTL:              SessionTTL,
		VerificationTTL:         VerificationTTL,
		RegistrationTTL:         RegistrationTTL,
		ResendCooldown:          ResendCooldown,
		MaxVerificationAttempts: MaxVerificationAttempts,
		MaxResendCount:          DefaultMaxResendCount,
		HashConcurrency:         DefaultHashConcurrency,
		CleanupInterval:         DefaultCleanupInterval,
	}
}

// Validate checks that required secrets and bounds are configured safely.
func (c Config) Validate() error {
	if len(c.OTPSecret) < MinOTPSecretBytes {
		return errors.New("auth OTP HMAC secret must be at least 32 bytes")
	}
	if c.AccessTokenTTL <= 0 || c.AccessTokenTTL > AccessTokenTTL {
		return errors.New("access token TTL must be between 1s and 900s")
	}
	if c.SessionTTL <= 0 || c.SessionTTL < c.AccessTokenTTL {
		return errors.New("session TTL must be positive and >= access token TTL")
	}
	if c.VerificationTTL <= 0 || c.RegistrationTTL <= 0 || c.VerificationTTL > c.RegistrationTTL {
		return errors.New("verification TTL must be positive and <= registration TTL")
	}
	if c.ResendCooldown < 0 {
		return errors.New("resend cooldown cannot be negative")
	}
	if c.MaxVerificationAttempts <= 0 {
		return errors.New("max verification attempts must be positive")
	}
	if c.MaxResendCount < 0 {
		return errors.New("max resend count cannot be negative")
	}
	return nil
}
