package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"comnhalacanh-backend/internal/auth"
)

const maxAuthBodyBytes = 16 << 10 // 16 KiB

// AuthService defines the subset of auth.Service operations used by HTTP handlers.
type AuthService interface {
	Register(ctx context.Context, req auth.RegisterRequest) (auth.RegistrationResponse, error)
	VerifyEmail(ctx context.Context, req auth.VerifyEmailRequest) (auth.VerificationResponse, error)
	ResendVerification(ctx context.Context, req auth.ResendVerificationRequest) (auth.ResendVerificationResponse, error)
	Login(ctx context.Context, req auth.LoginRequest) (auth.LoginResponse, error)
	Refresh(ctx context.Context, req auth.RefreshRequest) (auth.TokenResponse, error)
	Logout(ctx context.Context, req auth.LogoutRequest) error
	Authenticate(ctx context.Context, accessToken string) (auth.User, error)
}

// AuthHandlers serves the 7 email authentication and profile endpoints.
type AuthHandlers struct {
	svc            AuthService
	limiter        *authRateLimiter
	trustedProxies trustedProxyList
}

// AuthRateLimitConfig configures per-endpoint auth throttling.
type AuthRateLimitConfig struct {
	RegisterPerIPMin     int
	RegisterPerEmailHour int
	VerifyPerIPMin       int
	ResendPerIPMin       int
	LoginPerIPMin        int
	LoginMaxFailPerEmail int
	LoginFailWindow      time.Duration
	RefreshPerIPMin      int
	LogoutPerIPMin       int
	MePerIPMin           int
}

// DefaultAuthRateLimitConfig returns conservative starting limits from AUTH_EMAIL_PLAN.md.
func DefaultAuthRateLimitConfig() AuthRateLimitConfig {
	return AuthRateLimitConfig{
		RegisterPerIPMin:     10,
		RegisterPerEmailHour: 3,
		VerifyPerIPMin:       20,
		ResendPerIPMin:       10,
		LoginPerIPMin:        20,
		LoginMaxFailPerEmail: 5,
		LoginFailWindow:      15 * time.Minute,
		RefreshPerIPMin:      60,
		LogoutPerIPMin:       60,
		MePerIPMin:           120,
	}
}

func NewAuthHandlers(svc AuthService, rlCfg AuthRateLimitConfig, proxies trustedProxyList) *AuthHandlers {
	return &AuthHandlers{
		svc:            svc,
		limiter:        newAuthRateLimiter(rlCfg),
		trustedProxies: proxies,
	}
}

func setNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}

func (h *AuthHandlers) Register(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)
	ip := h.trustedProxies.clientIP(r)
	if ok, retry := h.limiter.allowIP("register", ip); !ok {
		writeRateLimited(w, r, retry)
		return
	}

	var req auth.RegisterRequest
	if err := decodeStrictAuthJSON(w, r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Dữ liệu đăng ký không hợp lệ.", nil, false)
		return
	}

	// Only charge the per-email bucket when the email shape is valid so garbage inputs cannot exhaust it.
	if auth.ValidEmail(req.Email) {
		if ok, retry := h.limiter.allowEmailRegister(auth.NormalizeEmail(req.Email)); !ok {
			writeRateLimited(w, r, retry)
			return
		}
	}

	resp, err := h.svc.Register(r.Context(), req)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, resp)
}

func (h *AuthHandlers) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)
	ip := h.trustedProxies.clientIP(r)
	if ok, retry := h.limiter.allowIP("verify", ip); !ok {
		writeRateLimited(w, r, retry)
		return
	}

	var req auth.VerifyEmailRequest
	if err := decodeStrictAuthJSON(w, r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Dữ liệu xác minh không hợp lệ.", nil, false)
		return
	}

	resp, err := h.svc.VerifyEmail(r.Context(), req)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *AuthHandlers) ResendVerification(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)
	ip := h.trustedProxies.clientIP(r)
	if ok, retry := h.limiter.allowIP("resend", ip); !ok {
		writeRateLimited(w, r, retry)
		return
	}

	var req auth.ResendVerificationRequest
	if err := decodeStrictAuthJSON(w, r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Dữ liệu gửi lại mã không hợp lệ.", nil, false)
		return
	}

	resp, err := h.svc.ResendVerification(r.Context(), req)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, resp)
}

func (h *AuthHandlers) Login(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)
	ip := h.trustedProxies.clientIP(r)
	if ok, retry := h.limiter.allowIP("login", ip); !ok {
		writeRateLimited(w, r, retry)
		return
	}

	var req auth.LoginRequest
	if err := decodeStrictAuthJSON(w, r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Dữ liệu đăng nhập không hợp lệ.", nil, false)
		return
	}

	normEmail := auth.NormalizeEmail(req.Email)
	if auth.ValidEmail(req.Email) {
		if ok, retry := h.limiter.checkLoginEmailAllowed(normEmail); !ok {
			writeRateLimited(w, r, retry)
			return
		}
	}

	resp, err := h.svc.Login(r.Context(), req)
	if err != nil {
		if errors.Is(err, auth.ErrUnauthenticated) && auth.ValidEmail(req.Email) {
			h.limiter.recordLoginFailure(normEmail)
		}
		writeAuthError(w, r, err)
		return
	}

	if auth.ValidEmail(req.Email) {
		h.limiter.resetLoginFailures(normEmail)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *AuthHandlers) Refresh(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)
	ip := h.trustedProxies.clientIP(r)
	if ok, retry := h.limiter.allowIP("refresh", ip); !ok {
		writeRateLimited(w, r, retry)
		return
	}

	var req auth.RefreshRequest
	if err := decodeStrictAuthJSON(w, r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Dữ liệu làm mới phiên không hợp lệ.", nil, false)
		return
	}

	resp, err := h.svc.Refresh(r.Context(), req)
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *AuthHandlers) Logout(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)
	ip := h.trustedProxies.clientIP(r)
	if ok, retry := h.limiter.allowIP("logout", ip); !ok {
		writeRateLimited(w, r, retry)
		return
	}

	var req auth.LogoutRequest
	if err := decodeStrictAuthJSON(w, r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Dữ liệu đăng xuất không hợp lệ.", nil, false)
		return
	}

	if err := h.svc.Logout(r.Context(), req); err != nil {
		writeAuthError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandlers) Me(w http.ResponseWriter, r *http.Request) {
	setNoStore(w)
	user, ok := AuthUserFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "Phiên đăng nhập không hợp lệ.", nil, false)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func decodeStrictAuthJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

func writeRateLimited(w http.ResponseWriter, r *http.Request, retryAfter int) {
	if retryAfter < 1 {
		retryAfter = 1
	}
	w.Header().Set("Retry-After", itoa(retryAfter))
	writeError(w, r, http.StatusTooManyRequests, CodeRateLimited, "Bạn thao tác quá nhanh, vui lòng thử lại sau.", nil, true)
}

func writeAuthError(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *auth.ValidationError
	if errors.As(err, &valErr) {
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, valErr.Message, valErr.FieldErrors, false)
		return
	}
	var rlErr *auth.RateLimitError
	if errors.As(err, &rlErr) {
		sec := int(math.Ceil(rlErr.RetryAfter.Seconds()))
		if sec < 1 {
			sec = 1
		}
		w.Header().Set("Retry-After", itoa(sec))
		writeError(w, r, http.StatusTooManyRequests, CodeRateLimited, rlErr.Message, nil, true)
		return
	}
	switch {
	case errors.Is(err, auth.ErrInvalidCode):
		writeError(w, r, http.StatusBadRequest, CodeInvalidInput, "Mã xác minh không hợp lệ hoặc đã hết hạn.", nil, false)
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "Email hoặc mật khẩu không đúng.", nil, false)
	case errors.Is(err, auth.ErrForbidden):
		writeError(w, r, http.StatusForbidden, CodeForbidden, "Tài khoản hiện không khả dụng.", nil, false)
	case errors.Is(err, auth.ErrMailUnavailable):
		writeError(w, r, http.StatusServiceUnavailable, CodeServiceUnavailable, "Không thể gửi email xác minh lúc này. Vui lòng thử lại sau.", nil, true)
	case errors.Is(err, auth.ErrUnavailable):
		writeError(w, r, http.StatusServiceUnavailable, CodeServiceUnavailable, "Dịch vụ tài khoản tạm thời không khả dụng. Vui lòng thử lại sau.", nil, true)
	default:
		writeError(w, r, http.StatusInternalServerError, CodeUnknown, "Đã xảy ra lỗi hệ thống. Vui lòng thử lại sau.", nil, true)
	}
}

type windowCounter struct {
	count   int
	resetAt time.Time
}

type authRateLimiter struct {
	mu         sync.Mutex
	cfg        AuthRateLimitConfig
	ipLimiters map[string]*RateLimiter
	regEmails  map[string]*windowCounter
	loginFails map[string]*windowCounter
	nowFn      func() time.Time
}

func newAuthRateLimiter(cfg AuthRateLimitConfig) *authRateLimiter {
	return &authRateLimiter{
		cfg: cfg,
		ipLimiters: map[string]*RateLimiter{
			"register": NewRateLimiter(cfg.RegisterPerIPMin),
			"verify":   NewRateLimiter(cfg.VerifyPerIPMin),
			"resend":   NewRateLimiter(cfg.ResendPerIPMin),
			"login":    NewRateLimiter(cfg.LoginPerIPMin),
			"refresh":  NewRateLimiter(cfg.RefreshPerIPMin),
			"logout":   NewRateLimiter(cfg.LogoutPerIPMin),
			"me":       NewRateLimiter(cfg.MePerIPMin),
		},
		regEmails:  make(map[string]*windowCounter),
		loginFails: make(map[string]*windowCounter),
		nowFn:      time.Now,
	}
}

func (l *authRateLimiter) allowIP(purpose, ip string) (bool, int) {
	rl, ok := l.ipLimiters[purpose]
	if !ok {
		return true, 0
	}
	return rl.Allow(strings.TrimSpace(ip))
}

func (l *authRateLimiter) allowEmailRegister(normalizedEmail string) (bool, int) {
	if l.cfg.RegisterPerEmailHour <= 0 {
		return true, 0
	}
	now := l.nowFn()
	l.mu.Lock()
	defer l.mu.Unlock()
	c, ok := l.regEmails[normalizedEmail]
	if !ok || !now.Before(c.resetAt) {
		l.regEmails[normalizedEmail] = &windowCounter{count: 1, resetAt: now.Add(time.Hour)}
		return true, 0
	}
	if c.count >= l.cfg.RegisterPerEmailHour {
		return false, max(1, int(math.Ceil(c.resetAt.Sub(now).Seconds())))
	}
	c.count++
	return true, 0
}

func (l *authRateLimiter) checkLoginEmailAllowed(normalizedEmail string) (bool, int) {
	if l.cfg.LoginMaxFailPerEmail <= 0 || l.cfg.LoginFailWindow <= 0 {
		return true, 0
	}
	now := l.nowFn()
	l.mu.Lock()
	defer l.mu.Unlock()
	c, ok := l.loginFails[normalizedEmail]
	if !ok || !now.Before(c.resetAt) {
		return true, 0
	}
	if c.count >= l.cfg.LoginMaxFailPerEmail {
		return false, max(1, int(math.Ceil(c.resetAt.Sub(now).Seconds())))
	}
	return true, 0
}

func (l *authRateLimiter) recordLoginFailure(normalizedEmail string) {
	if l.cfg.LoginMaxFailPerEmail <= 0 || l.cfg.LoginFailWindow <= 0 {
		return
	}
	now := l.nowFn()
	l.mu.Lock()
	defer l.mu.Unlock()
	c, ok := l.loginFails[normalizedEmail]
	if !ok || !now.Before(c.resetAt) {
		l.loginFails[normalizedEmail] = &windowCounter{count: 1, resetAt: now.Add(l.cfg.LoginFailWindow)}
		return
	}
	c.count++
}

func (l *authRateLimiter) resetLoginFailures(normalizedEmail string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.loginFails, normalizedEmail)
}
