package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"

	"comnhalacanh-backend/internal/auth"
)

type RecoveryService interface {
	Request(context.Context, string) error
	Reset(context.Context, string, string) error
}

func mountRecovery(mux *http.ServeMux, service RecoveryService) {
	peerLimit := NewRateLimiter(10)
	emailLimit := NewRateLimiter(1)
	peer := func(r *http.Request) string {
		p, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return r.RemoteAddr
		}
		return p
	}
	allow := func(w http.ResponseWriter, r *http.Request) bool {
		if service == nil {
			writeError(w, r, 503, CodeServiceUnavailable, "Khôi phục mật khẩu chưa sẵn sàng.", nil, true)
			return false
		}
		if ok, after := peerLimit.Allow(peer(r)); !ok {
			w.Header().Set("Retry-After", itoa(after))
			writeError(w, r, 429, CodeRateLimited, "Vui lòng thử lại sau.", nil, true)
			return false
		}
		return true
	}
	mux.HandleFunc("POST /v1/auth/forgot-password", func(w http.ResponseWriter, r *http.Request) {
		if !allow(w, r) {
			return
		}
		var input struct {
			Email string `json:"email"`
		}
		if !readAuthJSON(w, r, &input) {
			return
		}
		if !auth.ValidEmail(input.Email) {
			authError(w, r, auth.ErrInvalidInput)
			return
		}
		sum := sha256.Sum256([]byte(auth.NormalizeEmail(input.Email)))
		if ok, after := emailLimit.Allow(hex.EncodeToString(sum[:])); !ok {
			w.Header().Set("Retry-After", itoa(after))
			writeError(w, r, 429, CodeRateLimited, "Vui lòng thử lại sau.", nil, true)
			return
		}
		if err := service.Request(r.Context(), input.Email); err != nil {
			authError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /v1/auth/reset-password", func(w http.ResponseWriter, r *http.Request) {
		if !allow(w, r) {
			return
		}
		var input struct {
			Token    string `json:"token"`
			Password string `json:"password"`
		}
		if !readAuthJSON(w, r, &input) {
			return
		}
		if err := service.Reset(r.Context(), input.Token, input.Password); err != nil {
			authError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
