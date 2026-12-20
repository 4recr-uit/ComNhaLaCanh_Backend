package mail

import (
	"context"
	"errors"
	"time"
)

// ErrUnavailable indicates the mail transport could not accept the message.
var ErrUnavailable = errors.New("mail transport unavailable")

// VerificationEmail contains the data required to deliver a 6-digit verification code.
// Implementations must never log Code or To.
type VerificationEmail struct {
	To          string
	DisplayName string
	Code        string
	ExpiresIn   time.Duration
}

// AccountExistsEmail notifies a mailbox owner that a registration attempt used an
// already-registered address, directing them to sign in without issuing a dead OTP.
type AccountExistsEmail struct {
	To          string
	DisplayName string
}

// Sender abstracts outbound email delivery so tests can substitute a fake sender.
type Sender interface {
	SendVerification(ctx context.Context, msg VerificationEmail) error
	SendAccountExistsNotice(ctx context.Context, msg AccountExistsEmail) error
}
