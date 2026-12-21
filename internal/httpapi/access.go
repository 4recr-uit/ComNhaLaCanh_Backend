package httpapi

import (
	"net/http"
	"strings"
)

// Authenticate before reading chat content or invoking inference. No anonymous
// fallback is allowed when the account service is unavailable.
func requireAccount(accounts AuthService, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "Đăng nhập để dùng Bếp AI.", nil, false)
			return
		}
		if accounts == nil {
			writeError(w, r, http.StatusServiceUnavailable, CodeServiceUnavailable, "Chưa thể kiểm tra phiên đăng nhập. Vui lòng thử lại sau.", nil, true)
			return
		}
		if _, err := accounts.Me(r.Context(), parts[1]); err != nil {
			authError(w, r, err)
			return
		}
		next(w, r)
	}
}
