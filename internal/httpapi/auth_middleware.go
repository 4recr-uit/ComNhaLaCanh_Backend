package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"comnhalacanh-backend/internal/auth"
)

type ctxKeyAuthUser struct{}

// AuthUserFromContext retrieves the authenticated user attached by RequireAuth middleware.
func AuthUserFromContext(ctx context.Context) (auth.User, bool) {
	u, ok := ctx.Value(ctxKeyAuthUser{}).(auth.User)
	return u, ok
}

// RequireAuth validates an opaque Bearer access token, checks active session and user status,
// and injects the resolved auth.User into request context.
func (h *AuthHandlers) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setNoStore(w)
		ip := h.trustedProxies.clientIP(r)
		if ok, retry := h.limiter.allowIP("me", ip); !ok {
			writeRateLimited(w, r, retry)
			return
		}

		token, ok := parseBearerToken(r.Header.Get("Authorization"))
		if !ok {
			writeError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "Vui lòng đăng nhập để tiếp tục.", nil, false)
			return
		}

		user, err := h.svc.Authenticate(r.Context(), token)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrUnauthenticated):
				writeError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "Phiên đăng nhập không hợp lệ hoặc đã hết hạn.", nil, false)
			case errors.Is(err, auth.ErrForbidden):
				writeError(w, r, http.StatusForbidden, CodeForbidden, "Tài khoản hiện không khả dụng.", nil, false)
			default:
				writeAuthError(w, r, err)
			}
			return
		}

		ctx := context.WithValue(r.Context(), ctxKeyAuthUser{}, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func parseBearerToken(header string) (string, bool) {
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	if !auth.ValidOpaqueToken(parts[1]) {
		return "", false
	}
	return parts[1], true
}
