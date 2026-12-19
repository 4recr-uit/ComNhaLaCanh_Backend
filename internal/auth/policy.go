package auth

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MinPasswordLength       = 15
	MaxPasswordLength       = 128
	MaxDisplayNameLength    = 100
	MaxEmailLength          = 254
	AccessTokenTTL          = 15 * time.Minute
	SessionTTL              = 30 * 24 * time.Hour
	VerificationTTL         = 10 * time.Minute
	RegistrationTTL         = 30 * time.Minute
	ResendCooldown          = time.Minute
	MaxVerificationAttempts = 5
)

// This application deliberately treats ASCII email addresses case-insensitively.
// No provider-specific dot or plus-tag transformations are performed.
var emailPattern = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+/=?^_` + "`" + `{|}~.-]+@[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)+$`)

func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func ValidEmail(email string) bool {
	email = strings.TrimSpace(email)
	if len(email) > MaxEmailLength || !emailPattern.MatchString(email) {
		return false
	}
	local, domain, _ := strings.Cut(email, "@")
	if len(local) > 64 || strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) > 63 {
			return false
		}
	}
	return true
}

func ValidateRegistration(displayName, email, password string) map[string]string {
	fields := ValidateLogin(email, password)
	if !ValidDisplayName(displayName) {
		fields["displayName"] = "Tên cần có từ 1 đến 100 ký tự và không chứa ký tự điều khiển."
	}
	if utf8.ValidString(password) && utf8.RuneCountInString(password) < MinPasswordLength {
		fields["password"] = "Mật khẩu cần có từ 15 đến 128 ký tự."
	}
	return fields
}

func ValidDisplayName(displayName string) bool {
	name := strings.TrimSpace(displayName)
	return name != "" && utf8.ValidString(displayName) && utf8.RuneCountInString(name) <= MaxDisplayNameLength && strings.IndexFunc(displayName, unicode.IsControl) < 0
}

func ValidateLogin(email, password string) map[string]string {
	fields := map[string]string{}
	if !ValidEmail(email) {
		fields["email"] = "Nhập địa chỉ email hợp lệ."
	}
	if password == "" || !utf8.ValidString(password) || utf8.RuneCountInString(password) > MaxPasswordLength {
		fields["password"] = "Nhập mật khẩu từ 1 đến 128 ký tự."
	}
	return fields
}
