package auth

import (
	"context"
	"errors"
	"time"
)

type RecoveryStore interface {
	CreatePasswordReset(context.Context, string, string) (bool, error)
	ResetPassword(context.Context, string, string) error
	EnqueueRecovery(context.Context, string) error
	ClaimRecovery(context.Context) (*RecoveryJob, error)
	CompleteRecovery(context.Context, *RecoveryJob) error
	RetryRecovery(context.Context, *RecoveryJob) error
}
type ResetMailer interface {
	SendPasswordReset(context.Context, string, string) error
}
type Recovery struct {
	store    RecoveryStore
	mailer   ResetMailer
	password *PasswordHasher
	report   func(error)
}

func NewRecovery(store RecoveryStore, mailer ResetMailer, password *PasswordHasher, report func(error)) *Recovery {
	if report == nil {
		report = func(error) {}
	}
	return &Recovery{store: store, mailer: mailer, password: password, report: report}
}
func (s *Recovery) Request(ctx context.Context, email string) error {
	if !ValidEmail(email) {
		return ErrInvalidInput
	}
	return s.store.EnqueueRecovery(ctx, NormalizeEmail(email))
}
func (s *Recovery) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.processOne(ctx)
		}
	}
}
func (s *Recovery) processOne(ctx context.Context) {
	jobCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	j, err := s.store.ClaimRecovery(jobCtx)
	if err != nil {
		s.report(errors.New("password recovery claim failed"))
		return
	}
	if j == nil {
		return
	}
	token, err := randomToken()
	if err == nil {
		var ok bool
		ok, err = s.store.CreatePasswordReset(jobCtx, j.Email, token)
		if err == nil && ok {
			err = s.mailer.SendPasswordReset(jobCtx, j.Email, token)
		}
	}
	if err != nil {
		s.report(errors.New("password recovery job failed"))
		if retryErr := s.store.RetryRecovery(jobCtx, j); retryErr != nil {
			s.report(errors.New("password recovery retry scheduling failed"))
		}
		return
	}
	if err = s.store.CompleteRecovery(jobCtx, j); err != nil {
		s.report(errors.New("password recovery completion failed"))
	}
}
func (s *Recovery) Reset(ctx context.Context, token, password string) error {
	if !validToken(token) {
		return ErrInvalidInput
	}
	hash, err := s.password.Hash(ctx, password)
	if errors.Is(err, ErrInvalidPassword) {
		return ErrInvalidInput
	}
	if err != nil {
		return err
	}
	return s.store.ResetPassword(ctx, token, hash)
}
