package auth

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"comnhalacanh-backend/internal/mail"
)

const (
	neutralRegisterMessage = "Kiểm tra email để tiếp tục."
	invalidCredsMessage    = "Email hoặc mật khẩu không đúng."
	disabledAccountMessage = "Tài khoản hiện không khả dụng."
	invalidCodeMessage     = "Mã xác minh không hợp lệ hoặc đã hết hạn."
)

// Service implements email registration, verification, login, refresh rotation, logout, and access auth.
type Service struct {
	repo      Repository
	hasher    *PasswordHasher
	mailer    mail.Sender
	cfg       Config
	logger    *slog.Logger
	nowFn     func() time.Time
	dummyHash string
}

// NewService validates configuration and constructs a ready-to-use auth Service.
func NewService(repo Repository, hasher *PasswordHasher, mailer mail.Sender, cfg Config, logger *slog.Logger) (*Service, error) {
	if repo == nil {
		return nil, errors.New("auth repository is required")
	}
	if mailer == nil {
		return nil, errors.New("mail sender is required")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if hasher == nil {
		hasher = NewPasswordHasher(cfg.HashConcurrency)
	}
	if logger == nil {
		logger = slog.Default()
	}

	// Precompute a valid Argon2id hash once so unknown-email logins perform equal work.
	dummyHash, err := hasher.Hash(context.Background(), "dummy-timing-equalization-password-never-used")
	if err != nil {
		return nil, err
	}

	return &Service{
		repo:      repo,
		hasher:    hasher,
		mailer:    mailer,
		cfg:       cfg,
		logger:    logger,
		nowFn:     time.Now,
		dummyHash: dummyHash,
	}, nil
}

func (s *Service) now() time.Time {
	return s.nowFn().UTC()
}

// CleanupExpired removes expired registration attempts, rate-limit buckets, expired access tokens,
// and sessions that have passed their absolute expiry.
func (s *Service) CleanupExpired(ctx context.Context) (int64, error) {
	return s.repo.CleanupExpired(ctx, s.now())
}
