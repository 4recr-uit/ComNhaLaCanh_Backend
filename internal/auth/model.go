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

// EmailUser is an internal persistence input, never an HTTP request.
// Email registration does not verify mailbox ownership in the current product scope.
type EmailUser struct {
	DisplayName  string
	Email        string
	PasswordHash string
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
type RefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}
type LogoutRequest = RefreshRequest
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
