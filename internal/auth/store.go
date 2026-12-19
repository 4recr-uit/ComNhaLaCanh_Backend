package auth

import (
	"context"
	"errors"
)

var (
	ErrNotFound       = errors.New("auth record not found")
	ErrEmailExists    = errors.New("email already registered")
	ErrInvalidAccount = errors.New("invalid verified account input")
)

// Store is the account foundation. Registration challenge and session operations
// will extend it in milestones 3–4; no unverified-account HTTP route is exposed.
type Store interface {
	CreateVerifiedEmailUser(context.Context, VerifiedEmailUser) (User, error)
	FindEmailAccount(context.Context, string) (EmailAccount, error)
	UserByID(context.Context, string) (User, error)
}
