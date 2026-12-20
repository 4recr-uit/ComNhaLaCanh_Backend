package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
)

const (
	// TokenByteLength is the raw entropy size for opaque access and refresh tokens.
	TokenByteLength = 32
	// EncodedTokenLength is the base64url (unpadded) length of a 32-byte token.
	EncodedTokenLength = 43
	// OTPDigits is the fixed length of email verification codes.
	OTPDigits = 6
)

var (
	tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	otpPattern   = regexp.MustCompile(`^[0-9]{6}$`)
	uuidPattern  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	otpModulus   = big.NewInt(1_000_000)
)

// GenerateOpaqueToken returns a 32-byte cryptographically random token encoded
// as unpadded base64url (43 chars) together with its SHA-256 digest.
func GenerateOpaqueToken() (token string, hash []byte, err error) {
	raw := make([]byte, TokenByteLength)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	return token, sum[:], nil
}

// HashToken validates the opaque token format and returns its SHA-256 digest.
func HashToken(token string) ([]byte, bool) {
	if !tokenPattern.MatchString(token) {
		return nil, false
	}
	sum := sha256.Sum256([]byte(token))
	return sum[:], true
}

// ValidOpaqueToken reports whether token matches the exact 43-char base64url contract.
func ValidOpaqueToken(token string) bool {
	return tokenPattern.MatchString(token)
}

// GenerateOTPCode returns a 6-digit decimal string generated with crypto/rand.
// Leading zeros are preserved.
func GenerateOTPCode() (string, error) {
	n, err := rand.Int(rand.Reader, otpModulus)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// ValidOTPCode reports whether code is exactly 6 ASCII digits.
func ValidOTPCode(code string) bool {
	return otpPattern.MatchString(code)
}

// ValidUUID reports whether id is a syntactically valid UUID string.
func ValidUUID(id string) bool {
	return uuidPattern.MatchString(id)
}

// ComputeCodeHMAC binds an OTP code to its registrationId and codeVersion using HMAC-SHA256.
func ComputeCodeHMAC(secret []byte, registrationID string, codeVersion int, code string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("otp-v1\x00"))
	mac.Write([]byte(registrationID))
	mac.Write([]byte("\x00"))
	mac.Write([]byte(strconv.Itoa(codeVersion)))
	mac.Write([]byte("\x00"))
	mac.Write([]byte(code))
	return mac.Sum(nil)
}

// VerifyCodeHMAC compares the computed HMAC with expected in constant time.
func VerifyCodeHMAC(secret []byte, registrationID string, codeVersion int, code string, expected []byte) bool {
	if len(expected) != sha256.Size || !ValidOTPCode(code) || !ValidUUID(registrationID) || codeVersion <= 0 {
		return false
	}
	actual := ComputeCodeHMAC(secret, registrationID, codeVersion, code)
	return hmac.Equal(actual, expected)
}

// ComputeRateLimitKey computes a keyed HMAC-SHA256 digest for rate-limit storage
// so raw IP addresses and emails are never persisted in auth_rate_limits.
func ComputeRateLimitKey(secret []byte, purpose, identifier string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("rl-v1\x00"))
	mac.Write([]byte(purpose))
	mac.Write([]byte("\x00"))
	mac.Write([]byte(identifier))
	return mac.Sum(nil)
}
