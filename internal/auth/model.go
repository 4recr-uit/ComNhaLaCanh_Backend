package auth

import "time"

type User struct {
	ID            string    `json:"id"`
	DisplayName   string    `json:"displayName"`
	Email         string    `json:"email"`
	EmailVerified bool      `json:"emailVerified"`
	Status        string    `json:"-"`
	CreatedAt     time.Time `json:"-"`
}

type EmailAccount struct {
	User              User
	PasswordHash      string `json:"-"`
	PasswordUpdatedAt time.Time
}

// VerifiedEmailUser is an internal persistence input, never an HTTP request.
// The registration service must establish mailbox ownership before constructing it.
type VerifiedEmailUser struct {
	DisplayName  string
	Email        string
	PasswordHash string
	VerifiedAt   time.Time
}

type RegisterRequest struct {
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Password    string `json:"password"`
}
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}
type VerifyEmailRequest struct {
	RegistrationID string `json:"registrationId"`
	Code           string `json:"code"`
}
type ResendVerificationRequest struct {
	RegistrationID string `json:"registrationId"`
}
type RefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}
type LogoutRequest = RefreshRequest
type RegistrationResponse struct {
	RegistrationID string `json:"registrationId"`
	ExpiresIn      int    `json:"expiresIn"`
	ResendAfter    int    `json:"resendAfter"`
	Message        string `json:"message"`
}
type ResendVerificationResponse struct {
	ExpiresIn   int `json:"expiresIn"`
	ResendAfter int `json:"resendAfter"`
}
type VerificationResponse struct {
	Status string `json:"status"`
}
type TokenResponse struct {
	TokenType        string    `json:"tokenType"`
	AccessToken      string    `json:"accessToken"`
	ExpiresIn        int       `json:"expiresIn"`
	RefreshToken     string    `json:"refreshToken"`
	RefreshExpiresAt time.Time `json:"refreshExpiresAt"`
}
type LoginResponse struct {
	User User `json:"user"`
	TokenResponse
}
