package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPasswordHashRoundTripAndSalt(t *testing.T) {
	h := NewPasswordHasher(2)
	password := "  bếp nhà 🍲 của tôi  "
	a, err := h.Hash(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Hash(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	if a == b || strings.Contains(a, password) {
		t.Fatal("hash must use unique salts and not expose password")
	}
	for _, tc := range []struct {
		value string
		want  bool
	}{{password, true}, {strings.TrimSpace(password), false}, {"wrong", false}} {
		got, err := h.Verify(context.Background(), tc.value, a)
		if err != nil || got != tc.want {
			t.Fatalf("verify: match=%v error=%v", got, err)
		}
	}
}

func TestPasswordRejectsHostileHashesBeforeAllocation(t *testing.T) {
	h := NewPasswordHasher(1)
	good, err := h.Hash(context.Background(), "a sufficiently long password")
	if err != nil {
		t.Fatal(err)
	}
	for _, encoded := range []string{"", "bcrypt", good + "$extra", strings.Replace(good, "m=19456", "m=4294967295", 1), strings.Replace(good, "t=2", "t=0", 1), strings.Replace(good, "p=1", "p=256", 1), strings.Replace(good, "v=19", "v=16", 1), good[:len(good)-1], strings.Repeat("x", 257)} {
		if _, err := h.Verify(context.Background(), "password", encoded); !errors.Is(err, ErrInvalidHash) {
			t.Fatalf("expected bounded parse failure, got %v", err)
		}
	}
}

func TestPasswordUnicodeBoundsAndCancellation(t *testing.T) {
	h := NewPasswordHasher(1)
	for _, password := range []string{strings.Repeat("🍲", 14), strings.Repeat("🍲", 129), string([]byte{0xff})} {
		if _, err := h.Hash(context.Background(), password); !errors.Is(err, ErrInvalidPassword) {
			t.Fatal("invalid password accepted")
		}
	}
	if _, err := h.Hash(context.Background(), strings.Repeat("🍲", 15)); err != nil {
		t.Fatal(err)
	}
	h.slots <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.Hash(ctx, "a sufficiently long password"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation not propagated: %v", err)
	}
	<-h.slots
}
