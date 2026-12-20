package auth

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"comnhalacanh-backend/internal/mail"
)

// Register creates a pending registration challenge and dispatches a 6-digit OTP email.
// It never creates an active user before verification and returns a neutral response even
// when the email is already registered.
func (s *Service) Register(ctx context.Context, req RegisterRequest) (RegistrationResponse, error) {
	fields := ValidateRegistration(req.DisplayName, req.Email, req.Password)
	if _, hasPwdErr := fields["password"]; !hasPwdErr && IsCommonPassword(req.Password) {
		fields["password"] = "Mật khẩu quá phổ biến, vui lòng chọn mật khẩu khác."
	}
	if len(fields) > 0 {
		return RegistrationResponse{}, &ValidationError{
			Message:     "Thông tin đăng ký chưa hợp lệ.",
			FieldErrors: fields,
		}
	}

	displayName := strings.TrimSpace(req.DisplayName)
	displayEmail := strings.TrimSpace(req.Email)
	normalizedEmail := NormalizeEmail(req.Email)

	// Always hash password before checking existence so timing stays uniform.
	pwHash, err := s.hasher.Hash(ctx, req.Password)
	if err != nil {
		if errors.Is(err, ErrInvalidPassword) {
			return RegistrationResponse{}, &ValidationError{
				Message:     "Thông tin đăng ký chưa hợp lệ.",
				FieldErrors: map[string]string{"password": "Mật khẩu cần có từ 15 đến 128 ký tự."},
			}
		}
		return RegistrationResponse{}, ErrUnavailable
	}

	_, findErr := s.repo.FindEmailAccount(ctx, normalizedEmail)
	emailAlreadyExists := findErr == nil
	if findErr != nil && !errors.Is(findErr, ErrNotFound) {
		return RegistrationResponse{}, ErrUnavailable
	}

	regID, err := newID()
	if err != nil {
		return RegistrationResponse{}, ErrUnavailable
	}
	code, err := GenerateOTPCode()
	if err != nil {
		return RegistrationResponse{}, ErrUnavailable
	}

	now := s.now()
	attemptExpiresAt := now.Add(s.cfg.RegistrationTTL)
	codeExpiresAt := now.Add(s.cfg.VerificationTTL)
	if codeExpiresAt.After(attemptExpiresAt) {
		codeExpiresAt = attemptExpiresAt
	}
	resendAfter := now.Add(s.cfg.ResendCooldown)

	// When the email already exists, store an attempt with empty PendingPasswordHash so
	// verification can never overwrite the existing account.
	pendingHash := pwHash
	if emailAlreadyExists {
		pendingHash = ""
	}

	attempt := RegistrationAttempt{
		ID:                  regID,
		Email:               displayEmail,
		EmailNormalized:     normalizedEmail,
		DisplayName:         displayName,
		PendingPasswordHash: pendingHash,
		CodeHMAC:            ComputeCodeHMAC(s.cfg.OTPSecret, regID, 1, code),
		CodeVersion:         1,
		CodeExpiresAt:       codeExpiresAt,
		AttemptExpiresAt:    attemptExpiresAt,
		FailedAttempts:      0,
		ResendCount:         0,
		ResendAfter:         resendAfter,
	}

	if err := s.repo.CreateRegistrationAttempt(ctx, attempt); err != nil {
		return RegistrationResponse{}, ErrUnavailable
	}

	var mailErr error
	if emailAlreadyExists {
		// Never email a 6-digit OTP that verification will always reject.
		// Inform the mailbox owner to sign in while keeping the HTTP response neutral.
		mailErr = s.mailer.SendAccountExistsNotice(ctx, mail.AccountExistsEmail{
			To:          displayEmail,
			DisplayName: displayName,
		})
	} else {
		mailErr = s.mailer.SendVerification(ctx, mail.VerificationEmail{
			To:          displayEmail,
			DisplayName: displayName,
			Code:        code,
			ExpiresIn:   codeExpiresAt.Sub(now),
		})
	}
	if mailErr != nil {
		// Remove the unmailed attempt so the user can retry immediately.
		_ = s.repo.DeleteRegistrationAttempt(context.Background(), regID)
		s.logger.Warn("auth_mail_send_failed", "event", "register_verification")
		return RegistrationResponse{}, ErrMailUnavailable
	}

	expiresIn := max(1, int(codeExpiresAt.Sub(now).Seconds()))
	resendSec := max(0, int(s.cfg.ResendCooldown.Seconds()))
	return RegistrationResponse{
		RegistrationID: regID,
		ExpiresIn:      expiresIn,
		ResendAfter:    resendSec,
		Message:        neutralRegisterMessage,
	}, nil
}

// VerifyEmail atomically validates the OTP code and creates the user account on success.
// Retrying the exact code of an already completed registration within its TTL returns verified.
func (s *Service) VerifyEmail(ctx context.Context, req VerifyEmailRequest) (VerificationResponse, error) {
	fields := map[string]string{}
	regID := strings.TrimSpace(req.RegistrationID)
	if !ValidUUID(regID) {
		fields["registrationId"] = "Mã lượt đăng ký không hợp lệ."
	}
	if !ValidOTPCode(req.Code) {
		fields["code"] = "Mã xác minh gồm đúng 6 chữ số."
	}
	if len(fields) > 0 {
		return VerificationResponse{}, &ValidationError{
			Message:     "Thông tin xác minh chưa hợp lệ.",
			FieldErrors: fields,
		}
	}

	now := s.now()
	decision, err := s.repo.VerifyRegistrationAttempt(ctx, regID, now, func(a RegistrationAttempt) VerifyDecision {
		// Idempotent retry when a prior verify response was lost within attempt TTL.
		if a.CompletedAt != nil {
			if now.Before(a.AttemptExpiresAt) && VerifyCodeHMAC(s.cfg.OTPSecret, a.ID, a.CodeVersion, req.Code, a.CodeHMAC) {
				return VerifyDecision{Action: VerifyAlreadyCompleted}
			}
			return VerifyDecision{Action: VerifyRejectInvalid}
		}

		if !now.Before(a.AttemptExpiresAt) {
			return VerifyDecision{Action: VerifyRejectInvalid}
		}
		if a.FailedAttempts >= s.cfg.MaxVerificationAttempts {
			retry := a.AttemptExpiresAt.Sub(now)
			if retry < time.Second {
				retry = time.Second
			}
			return VerifyDecision{Action: VerifyRejectRateLimited, RetryAfter: retry}
		}
		if !now.Before(a.CodeExpiresAt) {
			return VerifyDecision{Action: VerifyRejectInvalid}
		}

		if !VerifyCodeHMAC(s.cfg.OTPSecret, a.ID, a.CodeVersion, req.Code, a.CodeHMAC) {
			if a.FailedAttempts+1 >= s.cfg.MaxVerificationAttempts {
				retry := a.AttemptExpiresAt.Sub(now)
				if retry < time.Second {
					retry = time.Second
				}
				return VerifyDecision{Action: VerifyIncrementFailure, RetryAfter: retry}
			}
			return VerifyDecision{Action: VerifyIncrementFailure}
		}

		return VerifyDecision{Action: VerifyComplete}
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return VerificationResponse{}, ErrInvalidCode
		}
		return VerificationResponse{}, ErrUnavailable
	}

	switch decision.Action {
	case VerifyComplete, VerifyAlreadyCompleted:
		return VerificationResponse{Status: "verified"}, nil
	case VerifyRejectRateLimited:
		return VerificationResponse{}, &RateLimitError{
			Message:    "Bạn đã nhập sai mã quá nhiều lần. Vui lòng thử lại sau.",
			RetryAfter: decision.RetryAfter,
		}
	case VerifyIncrementFailure:
		if decision.RetryAfter > 0 {
			return VerificationResponse{}, &RateLimitError{
				Message:    "Bạn đã nhập sai mã quá nhiều lần. Vui lòng thử lại sau.",
				RetryAfter: decision.RetryAfter,
			}
		}
		return VerificationResponse{}, ErrInvalidCode
	default:
		return VerificationResponse{}, ErrInvalidCode
	}
}

// ResendVerification issues a new OTP code and invalidates the old one without resetting
// failed_attempts or extending attempt_expires_at. If mail delivery fails, the previous code
// remains valid and cooldown is not consumed.
func (s *Service) ResendVerification(ctx context.Context, req ResendVerificationRequest) (ResendVerificationResponse, error) {
	regID := strings.TrimSpace(req.RegistrationID)
	if !ValidUUID(regID) {
		return ResendVerificationResponse{}, &ValidationError{
			Message:     "Thông tin gửi lại mã chưa hợp lệ.",
			FieldErrors: map[string]string{"registrationId": "Mã lượt đăng ký không hợp lệ."},
		}
	}

	now := s.now()
	a, err := s.repo.GetRegistrationAttempt(ctx, regID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ResendVerificationResponse{}, ErrInvalidCode
		}
		return ResendVerificationResponse{}, ErrUnavailable
	}

	if a.CompletedAt != nil || !now.Before(a.AttemptExpiresAt) {
		return ResendVerificationResponse{}, ErrInvalidCode
	}
	if a.FailedAttempts >= s.cfg.MaxVerificationAttempts || a.ResendCount >= s.cfg.MaxResendCount {
		retry := a.AttemptExpiresAt.Sub(now)
		if retry < time.Second {
			retry = time.Second
		}
		return ResendVerificationResponse{}, &RateLimitError{
			Message:    "Bạn đã vượt quá số lần gửi lại mã. Vui lòng thử lại sau.",
			RetryAfter: retry,
		}
	}
	if now.Before(a.ResendAfter) {
		retry := a.ResendAfter.Sub(now)
		return ResendVerificationResponse{}, &RateLimitError{
			Message:    "Vui lòng chờ trước khi yêu cầu gửi lại mã.",
			RetryAfter: time.Duration(math.Ceil(retry.Seconds())) * time.Second,
		}
	}

	newCode, err := GenerateOTPCode()
	if err != nil {
		return ResendVerificationResponse{}, ErrUnavailable
	}
	newVersion := a.CodeVersion + 1
	newCodeExpiresAt := now.Add(s.cfg.VerificationTTL)
	if newCodeExpiresAt.After(a.AttemptExpiresAt) {
		newCodeExpiresAt = a.AttemptExpiresAt
	}
	newResendAfter := now.Add(s.cfg.ResendCooldown)

	var mailErr error
	if a.PendingPasswordHash == "" {
		// Existing-email attempts must never send an unusable OTP on resend either.
		mailErr = s.mailer.SendAccountExistsNotice(ctx, mail.AccountExistsEmail{
			To:          a.Email,
			DisplayName: a.DisplayName,
		})
	} else {
		mailErr = s.mailer.SendVerification(ctx, mail.VerificationEmail{
			To:          a.Email,
			DisplayName: a.DisplayName,
			Code:        newCode,
			ExpiresIn:   newCodeExpiresAt.Sub(now),
		})
	}
	if mailErr != nil {
		s.logger.Warn("auth_mail_send_failed", "event", "resend_verification")
		return ResendVerificationResponse{}, ErrMailUnavailable
	}

	newHMAC := ComputeCodeHMAC(s.cfg.OTPSecret, a.ID, newVersion, newCode)
	updated, err := s.repo.RotateRegistrationCode(ctx, a.ID, a.CodeVersion, newHMAC, newCodeExpiresAt, newResendAfter)
	if err != nil {
		return ResendVerificationResponse{}, ErrUnavailable
	}
	if !updated {
		return ResendVerificationResponse{}, ErrInvalidCode
	}

	expiresIn := max(1, int(newCodeExpiresAt.Sub(now).Seconds()))
	resendSec := max(0, int(s.cfg.ResendCooldown.Seconds()))
	return ResendVerificationResponse{
		ExpiresIn:   expiresIn,
		ResendAfter: resendSec,
	}, nil
}
