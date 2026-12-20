package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"

	"comnhalacanh-backend/internal/auth"
)

type AuthService interface {
	Challenge(context.Context) (auth.GoogleChallenge, error)
	Login(context.Context, auth.GoogleLoginRequest) (auth.LoginResponse, error)
	Register(context.Context, auth.RegisterRequest) (auth.LoginResponse, error)
	LoginEmail(context.Context, auth.LoginRequest) (auth.LoginResponse, error)
	Refresh(context.Context, string) (auth.TokenResponse, error)
	Logout(context.Context, string) error
	Me(context.Context, string) (auth.User, error)
}

func mountAuth(mux *http.ServeMux, service AuthService) {
	// Use the socket peer, not untrusted forwarded headers. Behind a proxy this is
	// a conservative shared limit for auth operations. Profile polling has its own
	// limit keyed by a hash of the bearer token so it cannot starve login or refresh.
	limiter := NewRateLimiter(60)
	profileLimiter := NewRateLimiter(60)
	credentialLimiter := NewRateLimiter(10)
	peerKey := func(r *http.Request) string {
		peer, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			peer = r.RemoteAddr
		}
		return "peer:" + peer
	}
	wrapWithLimiter := func(routeLimiter *RateLimiter, key func(*http.Request) string) func(http.HandlerFunc) http.HandlerFunc {
		return func(next http.HandlerFunc) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				if service == nil {
					writeError(w, r, 503, CodeServiceUnavailable, "Đăng nhập chưa sẵn sàng. Vui lòng thử lại sau.", nil, true)
					return
				}
				if ok, after := routeLimiter.Allow(key(r)); !ok {
					w.Header().Set("Retry-After", itoa(after))
					writeError(w, r, 429, CodeRateLimited, "Vui lòng thử lại sau ít giây.", nil, true)
					return
				}
				next(w, r)
			}
		}
	}
	wrap := wrapWithLimiter(limiter, peerKey)
	profileKey := func(r *http.Request) string {
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			sum := sha256.Sum256([]byte(parts[1]))
			return "bearer:" + hex.EncodeToString(sum[:])
		}
		return peerKey(r)
	}
	wrapProfile := wrapWithLimiter(profileLimiter, profileKey)
	limitCredential := func(w http.ResponseWriter, r *http.Request, email string) bool {
		peer, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			peer = r.RemoteAddr
		}
		keyBytes := sha256.Sum256([]byte(peer + "\x00" + auth.NormalizeEmail(email)))
		if ok, after := credentialLimiter.Allow(hex.EncodeToString(keyBytes[:])); !ok {
			w.Header().Set("Retry-After", itoa(after))
			writeError(w, r, 429, CodeRateLimited, "Vui lòng thử lại sau ít giây.", nil, true)
			return false
		}
		return true
	}
	mux.HandleFunc("POST /v1/auth/google/challenge", wrap(func(w http.ResponseWriter, r *http.Request) {
		result, err := service.Challenge(r.Context())
		if err != nil {
			authError(w, r, err)
			return
		}
		writeJSON(w, 200, result)
	}))
	mux.HandleFunc("POST /v1/auth/google", wrap(func(w http.ResponseWriter, r *http.Request) {
		var input auth.GoogleLoginRequest
		if !readAuthJSON(w, r, &input) {
			return
		}
		result, err := service.Login(r.Context(), input)
		if err != nil {
			authError(w, r, err)
			return
		}
		writeJSON(w, 200, result)
	}))
	mux.HandleFunc("POST /v1/auth/register", wrap(func(w http.ResponseWriter, r *http.Request) {
		var input auth.RegisterRequest
		if !readAuthJSON(w, r, &input) {
			return
		}
		if !limitCredential(w, r, input.Email) {
			return
		}
		result, err := service.Register(r.Context(), input)
		if err != nil {
			authError(w, r, err)
			return
		}
		writeJSON(w, 201, result)
	}))
	mux.HandleFunc("POST /v1/auth/login", wrap(func(w http.ResponseWriter, r *http.Request) {
		var input auth.LoginRequest
		if !readAuthJSON(w, r, &input) {
			return
		}
		if !limitCredential(w, r, input.Email) {
			return
		}
		result, err := service.LoginEmail(r.Context(), input)
		if err != nil {
			authError(w, r, err)
			return
		}
		writeJSON(w, 200, result)
	}))
	mux.HandleFunc("POST /v1/auth/refresh", wrap(func(w http.ResponseWriter, r *http.Request) {
		var input auth.RefreshRequest
		if !readAuthJSON(w, r, &input) {
			return
		}
		result, err := service.Refresh(r.Context(), input.RefreshToken)
		if err != nil {
			authError(w, r, err)
			return
		}
		writeJSON(w, 200, result)
	}))
	mux.HandleFunc("POST /v1/auth/logout", wrap(func(w http.ResponseWriter, r *http.Request) {
		var input auth.LogoutRequest
		if !readAuthJSON(w, r, &input) {
			return
		}
		if err := service.Logout(r.Context(), input.RefreshToken); err != nil {
			authError(w, r, err)
			return
		}
		w.WriteHeader(204)
	}))
	mux.HandleFunc("GET /v1/me", wrapProfile(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			authError(w, r, auth.ErrUnauthenticated)
			return
		}
		user, err := service.Me(r.Context(), parts[1])
		if err != nil {
			authError(w, r, err)
			return
		}
		writeJSON(w, 200, user)
	}))
}

func readAuthJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		authError(w, r, auth.ErrInvalidInput)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 20*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(out); err != nil {
		authError(w, r, auth.ErrInvalidInput)
		return false
	}
	if decoder.Decode(new(any)) != io.EOF {
		authError(w, r, auth.ErrInvalidInput)
		return false
	}
	return true
}

func authError(w http.ResponseWriter, r *http.Request, err error) {
	var validation *auth.ValidationError
	if errors.As(err, &validation) {
		writeError(w, r, 400, CodeInvalidInput, "Thông tin đăng nhập không hợp lệ.", validation.FieldErrors, false)
		return
	}
	switch {
	case errors.Is(err, auth.ErrInvalidInput):
		writeError(w, r, 400, CodeInvalidInput, "Thông tin đăng nhập không hợp lệ.", nil, false)
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, r, 401, CodeUnauthenticated, "Email hoặc mật khẩu không đúng.", nil, false)
	case errors.Is(err, auth.ErrUnauthenticated):
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, r, 401, CodeUnauthenticated, "Phiên đã hết hạn. Vui lòng đăng nhập lại.", nil, false)
	case errors.Is(err, auth.ErrDisabled):
		writeError(w, r, 403, CodeForbidden, "Tài khoản hiện không thể đăng nhập.", nil, false)
	case errors.Is(err, auth.ErrEmailExists):
		writeError(w, r, 409, CodeConflict, "Email đã thuộc một tài khoản khác. Hãy đăng nhập bằng phương thức hiện có.", nil, false)
	default:
		writeError(w, r, 503, CodeServiceUnavailable, "Không thể đăng nhập lúc này. Vui lòng thử lại.", nil, true)
	}
}
