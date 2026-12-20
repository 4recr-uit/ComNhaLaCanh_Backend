package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

type ctxKeyRequestID struct{}

// RequestIDFromContext extracts the request ID attached by middleware.
func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyRequestID{}).(string); ok {
		return v
	}
	return ""
}

func newRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// withRequestID attaches an X-Request-Id header and context value.
func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if reqID == "" || len(reqID) > 64 {
			reqID = newRequestID()
		}
		w.Header().Set("X-Request-Id", reqID)
		ctx := context.WithValue(r.Context(), ctxKeyRequestID{}, reqID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// withRecover catches panics and returns a generic 500 UNKNOWN envelope without leaking stack traces.
func withRecover(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("http panic recovered", "requestId", RequestIDFromContext(r.Context()))
				writeError(w, r, http.StatusInternalServerError, CodeUnknown, "Đã xảy ra lỗi hệ thống. Vui lòng thử lại sau.", nil, true)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// withSecurityAndCORS adds baseline security and CORS headers.
func withSecurityAndCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Request-Id, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// withSafeAccessLog logs only non-sensitive metadata (method, path without query, status, duration, requestId).
func withSafeAccessLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logger.Info("http_request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"durationMs", time.Since(start).Milliseconds(),
			"requestId", RequestIDFromContext(r.Context()),
		)
	})
}

// RateLimiter implements a simple per-IP token-bucket rate limiter.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*tokenBucket
	perMin  int
	nowFn   func() time.Time
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

// NewRateLimiter creates a per-IP limiter allowing perMin requests per minute (<= 0 disables limiting).
func NewRateLimiter(perMin int) *RateLimiter {
	return &RateLimiter{
		buckets: make(map[string]*tokenBucket),
		perMin:  perMin,
		nowFn:   time.Now,
	}
}

// Allow consumes 1 token for key and returns (allowed, retryAfterSeconds).
func (rl *RateLimiter) Allow(key string) (bool, int) {
	if rl == nil || rl.perMin <= 0 {
		return true, 0
	}

	now := rl.nowFn()
	ratePerSec := float64(rl.perMin) / 60.0
	capacity := float64(rl.perMin)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	b, ok := rl.buckets[key]
	if !ok {
		b = &tokenBucket{tokens: capacity, last: now}
		rl.buckets[key] = b
	} else {
		elapsed := now.Sub(b.last).Seconds()
		if elapsed > 0 {
			b.tokens = min(capacity, b.tokens+elapsed*ratePerSec)
			b.last = now
		}
	}

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, 0
	}

	waitSec := int((1.0-b.tokens)/ratePerSec) + 1
	return false, waitSec
}

func isHealthEndpoint(path string) bool {
	return path == "/healthz" || path == "/readyz"
}

func isAuthEndpoint(path string) bool {
	return strings.HasPrefix(path, "/v1/auth/") || path == "/v1/me"
}

func withRateLimit(rl *RateLimiter, proxies trustedProxyList, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isHealthEndpoint(r.URL.Path) || isAuthEndpoint(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		ip := proxies.clientIP(r)
		if ok, retryAfter := rl.Allow(ip); !ok {
			w.Header().Set("Retry-After", itoa(retryAfter))
			writeError(w, r, http.StatusTooManyRequests, CodeRateLimited, "Bạn thao tác hơi nhanh, vui lòng thử lại sau ít giây.", nil, true)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type trustedProxyList []netip.Prefix

func parseTrustedProxies(raw []string) trustedProxyList {
	var out trustedProxyList
	for _, item := range raw {
		s := strings.TrimSpace(item)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p)
			continue
		}
		if addr, err := netip.ParseAddr(s); err == nil {
			addr = addr.Unmap()
			bits := 128
			if addr.Is4() {
				bits = 32
			}
			out = append(out, netip.PrefixFrom(addr, bits))
		}
	}
	return out
}

func (tp trustedProxyList) trustsRemote(remoteAddr string) bool {
	if len(tp) == 0 {
		return false
	}
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil && h != "" {
		host = h
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range tp {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func (tp trustedProxyList) clientIP(r *http.Request) string {
	if tp.trustsRemote(r.RemoteAddr) {
		if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
			if idx := strings.IndexByte(fwd, ','); idx >= 0 {
				return strings.TrimSpace(fwd[:idx])
			}
			return fwd
		}
		if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
			return realIP
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func itoa(v int) string {
	if v <= 0 {
		return "1"
	}
	const digits = "0123456789"
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = digits[v%10]
		v /= 10
	}
	return string(buf[i:])
}
