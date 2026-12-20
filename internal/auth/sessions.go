package auth

import (
	"context"
	"errors"
	"time"
)

// Login verifies email/password credentials, equalizing timing when the email does not exist,
// and creates a new opaque session with a 15-minute access token and 30-day absolute refresh token.
func (s *Service) Login(ctx context.Context, req LoginRequest) (LoginResponse, error) {
	fields := ValidateLogin(req.Email, req.Password)
	if len(fields) > 0 {
		return LoginResponse{}, &ValidationError{
			Message:     "Thông tin đăng nhập chưa hợp lệ.",
			FieldErrors: fields,
		}
	}

	account, findErr := s.repo.FindEmailAccount(ctx, NormalizeEmail(req.Email))
	if findErr != nil && !errors.Is(findErr, ErrNotFound) {
		return LoginResponse{}, ErrUnavailable
	}

	if errors.Is(findErr, ErrNotFound) {
		// Equalize Argon2id work to reduce user-enumeration timing signal.
		_, _ = s.hasher.Verify(ctx, req.Password, s.dummyHash)
		return LoginResponse{}, ErrUnauthenticated
	}

	match, err := s.hasher.Verify(ctx, req.Password, account.PasswordHash)
	if err != nil {
		if errors.Is(err, ErrInvalidPassword) || errors.Is(err, ErrInvalidHash) {
			return LoginResponse{}, ErrUnauthenticated
		}
		return LoginResponse{}, ErrUnavailable
	}
	if !match {
		return LoginResponse{}, ErrUnauthenticated
	}

	// Only reveal disabled status after verifying the correct password.
	if account.User.Status != "active" {
		return LoginResponse{}, ErrForbidden
	}

	now := s.now()
	sessionID, err := newID()
	if err != nil {
		return LoginResponse{}, ErrUnavailable
	}
	accessID, err := newID()
	if err != nil {
		return LoginResponse{}, ErrUnavailable
	}
	refreshID, err := newID()
	if err != nil {
		return LoginResponse{}, ErrUnavailable
	}
	accessToken, accessHash, err := GenerateOpaqueToken()
	if err != nil {
		return LoginResponse{}, ErrUnavailable
	}
	refreshToken, refreshHash, err := GenerateOpaqueToken()
	if err != nil {
		return LoginResponse{}, ErrUnavailable
	}

	sessionExpiresAt := now.Add(s.cfg.SessionTTL)
	accessExpiresAt := now.Add(s.cfg.AccessTokenTTL)
	if accessExpiresAt.After(sessionExpiresAt) {
		accessExpiresAt = sessionExpiresAt
	}

	if err := s.repo.CreateSessionWithTokens(ctx, SessionCreate{
		SessionID:        sessionID,
		UserID:           account.User.ID,
		CreatedAt:        now,
		SessionExpiresAt: sessionExpiresAt,
		AccessTokenID:    accessID,
		AccessTokenHash:  accessHash,
		AccessExpiresAt:  accessExpiresAt,
		RefreshTokenID:   refreshID,
		RefreshTokenHash: refreshHash,
	}); err != nil {
		return LoginResponse{}, ErrUnavailable
	}

	return LoginResponse{
		User: User{
			ID:            account.User.ID,
			DisplayName:   account.User.DisplayName,
			Email:         account.User.Email,
			EmailVerified: account.User.EmailVerified,
		},
		TokenResponse: TokenResponse{
			TokenType:        "Bearer",
			AccessToken:      accessToken,
			ExpiresIn:        clampExpiresIn(accessExpiresAt.Sub(now), s.cfg.AccessTokenTTL),
			RefreshToken:     refreshToken,
			RefreshExpiresAt: sessionExpiresAt.UTC(),
		},
	}, nil
}

// Refresh rotates a refresh token inside a single transaction without extending the session's
// absolute expiry. Presenting an already consumed refresh token revokes the entire session.
func (s *Service) Refresh(ctx context.Context, req RefreshRequest) (TokenResponse, error) {
	refreshHash, ok := HashToken(req.RefreshToken)
	if !ok {
		return TokenResponse{}, &ValidationError{
			Message:     "Refresh token không hợp lệ.",
			FieldErrors: map[string]string{"refreshToken": "Định dạng refresh token không hợp lệ."},
		}
	}

	accessID, err := newID()
	if err != nil {
		return TokenResponse{}, ErrUnavailable
	}
	refreshID, err := newID()
	if err != nil {
		return TokenResponse{}, ErrUnavailable
	}
	newAccessToken, newAccessHash, err := GenerateOpaqueToken()
	if err != nil {
		return TokenResponse{}, ErrUnavailable
	}
	newRefreshToken, newRefreshHash, err := GenerateOpaqueToken()
	if err != nil {
		return TokenResponse{}, ErrUnavailable
	}

	now := s.now()
	rot, err := s.repo.RotateRefreshToken(
		ctx,
		refreshHash,
		now,
		accessID,
		newAccessHash,
		refreshID,
		newRefreshHash,
		s.cfg.AccessTokenTTL,
	)
	if err != nil {
		if errors.Is(err, ErrUnauthenticated) || errors.Is(err, ErrForbidden) {
			return TokenResponse{}, err
		}
		return TokenResponse{}, ErrUnavailable
	}

	return TokenResponse{
		TokenType:        "Bearer",
		AccessToken:      newAccessToken,
		ExpiresIn:        clampExpiresIn(rot.AccessExpiresAt.Sub(now), s.cfg.AccessTokenTTL),
		RefreshToken:     newRefreshToken,
		RefreshExpiresAt: rot.RefreshExpiresAt.UTC(),
	}, nil
}

// Logout revokes the session bound to refreshToken. It is idempotent and succeeds even if
// the token is unknown or already revoked.
func (s *Service) Logout(ctx context.Context, req LogoutRequest) error {
	refreshHash, ok := HashToken(req.RefreshToken)
	if !ok {
		return &ValidationError{
			Message:     "Refresh token không hợp lệ.",
			FieldErrors: map[string]string{"refreshToken": "Định dạng refresh token không hợp lệ."},
		}
	}
	if err := s.repo.RevokeSessionByRefreshHash(ctx, refreshHash, s.now()); err != nil {
		return ErrUnavailable
	}
	return nil
}

// Authenticate validates an opaque Bearer access token and returns the active user from the session.
func (s *Service) Authenticate(ctx context.Context, accessToken string) (User, error) {
	accessHash, ok := HashToken(accessToken)
	if !ok {
		return User{}, ErrUnauthenticated
	}
	user, err := s.repo.FindActiveAccessSession(ctx, accessHash, s.now())
	if err != nil {
		if errors.Is(err, ErrUnauthenticated) || errors.Is(err, ErrForbidden) {
			return User{}, err
		}
		return User{}, ErrUnavailable
	}
	return User{
		ID:            user.ID,
		DisplayName:   user.DisplayName,
		Email:         user.Email,
		EmailVerified: user.EmailVerified,
	}, nil
}

func clampExpiresIn(rem, maxTTL time.Duration) int {
	sec := int(rem.Seconds())
	if sec < 1 {
		return 1
	}
	maxSec := int(maxTTL.Seconds())
	if sec > maxSec {
		return maxSec
	}
	return sec
}
