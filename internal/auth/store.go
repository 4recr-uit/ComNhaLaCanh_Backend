package auth

import (
	"context"
	"errors"
)

var (
	ErrNotFound       = errors.New("auth record not found")
	ErrEmailExists    = errors.New("email already registered")
	ErrInvalidAccount = errors.New("invalid email account input")
)

// Store persists email/password accounts. SessionStore owns shared sessions for
// Google and email authentication.
type Store interface {
	CreateEmailUser(context.Context, EmailUser) (User, error)
	FindEmailAccount(context.Context, string) (EmailAccount, error)
	UserByID(context.Context, string) (User, error)
}
