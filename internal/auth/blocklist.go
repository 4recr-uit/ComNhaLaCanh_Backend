package auth

import "strings"

// commonPasswords is a compact local blocklist of well-known weak passwords/passphrases
// that meet the 15-code-point minimum length. Matched case-insensitively after trim.
var commonPasswords = map[string]struct{}{
	"123456789012345":         {},
	"1234567890123456":        {},
	"12345678901234567890":    {},
	"0123456789012345":        {},
	"password1234567":         {},
	"password12345678":        {},
	"passwordpassword":        {},
	"qwertyuiopasdfg":         {},
	"qwertyuiopasdfgh":        {},
	"qwerty123456789":         {},
	"qwerty1234567890":        {},
	"letmein12345678":         {},
	"iloveyou1234567":         {},
	"admin1234567890":         {},
	"welcome12345678":         {},
	"abc123456789012":         {},
	"abcdefghijklmno":         {},
	"abcdefghijklmnop":        {},
	"matkhaucuatoi12":         {},
	"matkhau123456789":        {},
	"comnhalacanh123":         {},
	"comnhalacanh1234":        {},
	"thisisapassword":         {},
	"correcthorsebatterystap": {},
}

// IsCommonPassword reports whether password matches the local weak-password blocklist.
func IsCommonPassword(password string) bool {
	normalized := strings.ToLower(strings.TrimSpace(password))
	_, blocked := commonPasswords[normalized]
	return blocked
}
