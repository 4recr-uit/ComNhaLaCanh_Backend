package auth

import (
	"context"
	"errors"
	"testing"
)

type recoveryStoreFake struct {
	email     string
	job       *RecoveryJob
	hash      string
	completed bool
}

func (f *recoveryStoreFake) EnqueueRecovery(_ context.Context, email string) error {
	f.email = email
	f.job = &RecoveryJob{Email: email}
	return nil
}
func (f *recoveryStoreFake) ClaimRecovery(context.Context) (*RecoveryJob, error) {
	j := f.job
	f.job = nil
	return j, nil
}
func (f *recoveryStoreFake) CompleteRecovery(context.Context, *RecoveryJob) error {
	f.completed = true
	return nil
}
func (f *recoveryStoreFake) RetryRecovery(_ context.Context, j *RecoveryJob) error {
	f.job = j
	return nil
}
func (f *recoveryStoreFake) CreatePasswordReset(context.Context, string, string) (bool, error) {
	return true, nil
}
func (f *recoveryStoreFake) ResetPassword(_ context.Context, _ string, hash string) error {
	f.hash = hash
	return nil
}

type recoveryMailerFake struct {
	email string
	fail  bool
}

func (f *recoveryMailerFake) SendPasswordReset(_ context.Context, email, token string) error {
	f.email = email
	if f.fail {
		return errors.New("failure")
	}
	return nil
}
func TestRecoveryQueueAndReset(t *testing.T) {
	ctx := context.Background()
	store := &recoveryStoreFake{}
	mailer := &recoveryMailerFake{fail: true}
	svc := NewRecovery(store, mailer, NewPasswordHasher(1), nil)
	if err := svc.Request(ctx, " AN@example.com "); err != nil || store.email != "an@example.com" {
		t.Fatal(err, store.email)
	}
	svc.processOne(ctx)
	if store.job == nil || store.completed {
		t.Fatal("failed email should be retried")
	}
	mailer.fail = false
	svc.processOne(ctx)
	if !store.completed || mailer.email != "an@example.com" {
		t.Fatal("email was not sent")
	}
	if err := svc.Request(ctx, "invalid"); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	token, _ := randomToken()
	if err := svc.Reset(ctx, token, "a sufficiently long password"); err != nil {
		t.Fatal(err)
	}
	if ok, err := NewPasswordHasher(1).Verify(ctx, "a sufficiently long password", store.hash); err != nil || !ok {
		t.Fatal("bad hash")
	}
	if err := svc.Reset(ctx, token, "short"); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
}
