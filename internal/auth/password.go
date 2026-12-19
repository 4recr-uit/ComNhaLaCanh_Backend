package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

var (
	ErrInvalidPassword = errors.New("password outside allowed bounds")
	ErrInvalidHash     = errors.New("invalid or unsupported password hash")
)

const (
	argonMemory     = 19 * 1024
	argonIterations = 2
	argonThreads    = 1
	saltBytes       = 16
	keyBytes        = 32
)

// PasswordHasher bounds concurrent memory-hard work. Reuse one instance per process.
type PasswordHasher struct{ slots chan struct{} }

func NewPasswordHasher(maxConcurrent int) *PasswordHasher {
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	return &PasswordHasher{slots: make(chan struct{}, maxConcurrent)}
}

func (h *PasswordHasher) Hash(ctx context.Context, password string) (string, error) {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < MinPasswordLength || utf8.RuneCountInString(password) > MaxPasswordLength {
		return "", ErrInvalidPassword
	}
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.release()
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonIterations, argonMemory, argonThreads, keyBytes)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonIterations, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify only bounds input size; it does not apply the new-registration minimum.
// Hashes may evolve within strict resource ceilings, avoiding attacker-chosen allocations.
func (h *PasswordHasher) Verify(ctx context.Context, password, encoded string) (bool, error) {
	if !utf8.ValidString(password) || password == "" || utf8.RuneCountInString(password) > MaxPasswordLength {
		return false, ErrInvalidPassword
	}
	p, err := parseHash(encoded)
	if err != nil {
		return false, err
	}
	if err := h.acquire(ctx); err != nil {
		return false, err
	}
	defer h.release()
	key := argon2.IDKey([]byte(password), p.salt, p.iterations, p.memory, p.threads, keyBytes)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(key, p.key) == 1, nil
}

func (h *PasswordHasher) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case h.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (h *PasswordHasher) release() { <-h.slots }

type hashParameters struct {
	memory, iterations uint32
	threads            uint8
	salt, key          []byte
}

func parseHash(encoded string) (hashParameters, error) {
	var p hashParameters
	if len(encoded) > 256 {
		return p, ErrInvalidHash
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v=19" {
		return p, ErrInvalidHash
	}
	params := strings.Split(parts[3], ",")
	if len(params) != 3 {
		return p, ErrInvalidHash
	}
	values := make([]uint64, 3)
	for i, prefix := range []string{"m=", "t=", "p="} {
		if !strings.HasPrefix(params[i], prefix) {
			return p, ErrInvalidHash
		}
		v, err := strconv.ParseUint(strings.TrimPrefix(params[i], prefix), 10, 32)
		if err != nil {
			return p, ErrInvalidHash
		}
		values[i] = v
	}
	if values[0] < argonMemory || values[0] > 64*1024 || values[1] < 2 || values[1] > 4 || values[2] < 1 || values[2] > 4 {
		return p, ErrInvalidHash
	}
	p.memory, p.iterations, p.threads = uint32(values[0]), uint32(values[1]), uint8(values[2])
	var err error
	p.salt, err = base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil || len(p.salt) != saltBytes {
		return hashParameters{}, ErrInvalidHash
	}
	p.key, err = base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil || len(p.key) != keyBytes {
		return hashParameters{}, ErrInvalidHash
	}
	return p, nil
}
