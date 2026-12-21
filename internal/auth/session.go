package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"regexp"
	"time"
)

const ChallengeTTL = 5 * time.Minute

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type GoogleLoginRequest struct {
	IDToken     string `json:"idToken"`
	ChallengeID string `json:"challengeId"`
}
type GoogleChallenge struct {
	ChallengeID string `json:"challengeId"`
	Nonce       string `json:"nonce"`
	ExpiresIn   int    `json:"expiresIn"`
}

type SessionStore interface {
	Store
	CreateGoogleChallenge(context.Context, GoogleChallenge) error
	LoginGoogle(context.Context, string, GoogleIdentity) (LoginResponse, error)
	RegisterEmail(context.Context, EmailUser) (LoginResponse, error)
	LoginEmail(context.Context, string, string) (LoginResponse, error)
	RefreshSession(context.Context, string) (TokenResponse, error)
	RevokeSession(context.Context, string) error
	Authenticate(context.Context, string) (User, error)
}

type Service struct {
	store    SessionStore
	google   GoogleVerifier
	password *PasswordHasher
}

func NewService(store SessionStore, google GoogleVerifier) *Service {
	return &Service{store: store, google: google, password: NewPasswordHasher(4)}
}
func (s *Service) Challenge(ctx context.Context) (GoogleChallenge, error) {
	if s.google == nil {
		return GoogleChallenge{}, ErrUnavailable
	}
	id, err := newID()
	if err != nil {
		return GoogleChallenge{}, err
	}
	nonce, err := randomToken()
	if err != nil {
		return GoogleChallenge{}, err
	}
	result := GoogleChallenge{ChallengeID: id, Nonce: nonce, ExpiresIn: int(ChallengeTTL / time.Second)}
	return result, s.store.CreateGoogleChallenge(ctx, result)
}
func (s *Service) Login(ctx context.Context, input GoogleLoginRequest) (LoginResponse, error) {
	if s.google == nil {
		return LoginResponse{}, ErrUnavailable
	}
	if !uuidPattern.MatchString(input.ChallengeID) || len(input.IDToken) < 1 || len(input.IDToken) > 16384 {
		return LoginResponse{}, ErrInvalidInput
	}
	identity, err := s.google.Verify(ctx, input.IDToken)
	if err != nil {
		return LoginResponse{}, err
	}
	return s.store.LoginGoogle(ctx, input.ChallengeID, identity)
}

func (s *Service) Register(ctx context.Context, input RegisterRequest) (LoginResponse, error) {
	if fields := ValidateRegistration(input.DisplayName, input.Email, input.Password); len(fields) > 0 {
		return LoginResponse{}, &ValidationError{FieldErrors: fields}
	}
	hash, err := s.password.Hash(ctx, input.Password)
	if err != nil {
		return LoginResponse{}, err
	}
	return s.store.RegisterEmail(ctx, EmailUser{
		DisplayName:  input.DisplayName,
		Email:        input.Email,
		PasswordHash: hash,
	})
}

func (s *Service) LoginEmail(ctx context.Context, input LoginRequest) (LoginResponse, error) {
	if fields := ValidateLogin(input.Email, input.Password); len(fields) > 0 {
		return LoginResponse{}, &ValidationError{FieldErrors: fields}
	}
	account, err := s.store.FindEmailAccount(ctx, input.Email)
	if errors.Is(err, ErrNotFound) {
		// Run a bounded Argon2id verification so missing accounts resemble bad passwords.
		if _, verifyErr := s.password.Verify(ctx, input.Password, dummyLoginHash); verifyErr != nil {
			return LoginResponse{}, ErrUnavailable
		}
		return LoginResponse{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResponse{}, err
	}
	valid, err := s.password.Verify(ctx, input.Password, account.PasswordHash)
	if err != nil {
		return LoginResponse{}, ErrUnavailable
	}
	if !valid {
		return LoginResponse{}, ErrInvalidCredentials
	}
	if account.User.Status != "active" {
		return LoginResponse{}, ErrDisabled
	}
	return s.store.LoginEmail(ctx, account.User.ID, account.PasswordHash)
}

func (s *Service) Refresh(ctx context.Context, token string) (TokenResponse, error) {
	if !validToken(token) {
		return TokenResponse{}, ErrUnauthenticated
	}
	return s.store.RefreshSession(ctx, token)
}
func (s *Service) Logout(ctx context.Context, token string) error {
	if !validToken(token) {
		return ErrInvalidInput
	}
	return s.store.RevokeSession(ctx, token)
}
func (s *Service) Me(ctx context.Context, token string) (User, error) {
	if !validToken(token) {
		return User{}, ErrUnauthenticated
	}
	return s.store.Authenticate(ctx, token)
}
func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
func validToken(raw string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	return err == nil && len(raw) == 43 && len(b) == 32
}
func tokenHash(raw string) []byte { sum := sha256.Sum256([]byte(raw)); return sum[:] }

const dummyLoginHash = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
