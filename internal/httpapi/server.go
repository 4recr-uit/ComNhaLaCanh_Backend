package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/chat"
	"comnhalacanh-backend/internal/recommendation"
)

// ReadinessChecker is optionally implemented by catalog stores to verify runtime readiness.
type ReadinessChecker interface {
	CheckReady(ctx context.Context) error
}

// ServerConfig wires dependencies and runtime limits for the HTTP router.
type ServerConfig struct {
	Store          catalog.Store
	ChatClient     chat.InferenceClient
	RatePerMin     int
	Logger         *slog.Logger
	ReadyCheck     func(ctx context.Context) error
	AuthService    AuthService
	AuthRateLimits *AuthRateLimitConfig
	TrustedProxies []string
}

// NewHandler constructs the full HTTP handler chain with routing and middleware.
func NewHandler(cfg ServerConfig) http.Handler {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	proxies := parseTrustedProxies(cfg.TrustedProxies)

	engine := recommendation.NewEngine(cfg.Store)
	chatClient := cfg.ChatClient
	if chatClient == nil {
		chatClient = chat.NewLocalGroundedClient()
	}
	chatSvc := chat.NewService(cfg.Store, engine, chatClient)
	h := NewHandlers(cfg.Store, engine, chatSvc)
	if cfg.ReadyCheck != nil {
		h.readyCheck = cfg.ReadyCheck
	} else if rc, ok := cfg.Store.(ReadinessChecker); ok {
		h.readyCheck = rc.CheckReady
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.Healthz)
	mux.HandleFunc("GET /readyz", h.Readyz)
	mux.HandleFunc("GET /v1/ingredients", h.SearchIngredients)
	mux.HandleFunc("GET /v1/recipes", h.ListRecipes)
	mux.HandleFunc("GET /v1/recipes/{id}", h.GetRecipe)
	mux.HandleFunc("POST /v1/recommendations", h.Recommend)
	mux.HandleFunc("POST /v1/chat", h.Chat)

	if cfg.AuthService != nil {
		rlCfg := DefaultAuthRateLimitConfig()
		if cfg.AuthRateLimits != nil {
			rlCfg = *cfg.AuthRateLimits
		}
		ah := NewAuthHandlers(cfg.AuthService, rlCfg, proxies)
		mux.HandleFunc("POST /v1/auth/register", ah.Register)
		mux.HandleFunc("POST /v1/auth/verify-email", ah.VerifyEmail)
		mux.HandleFunc("POST /v1/auth/resend-verification", ah.ResendVerification)
		mux.HandleFunc("POST /v1/auth/login", ah.Login)
		mux.HandleFunc("POST /v1/auth/refresh", ah.Refresh)
		mux.HandleFunc("POST /v1/auth/logout", ah.Logout)
		mux.Handle("GET /v1/me", ah.RequireAuth(http.HandlerFunc(ah.Me)))
	}

	limiter := NewRateLimiter(cfg.RatePerMin)

	var handler http.Handler = mux
	handler = withRateLimit(limiter, proxies, handler)
	handler = withRecover(logger, handler)
	handler = withSafeAccessLog(logger, handler)
	handler = withSecurityAndCORS(handler)
	handler = withRequestID(handler)
	return handler
}
