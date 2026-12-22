package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/chat"
	"comnhalacanh-backend/internal/notebook"
	"comnhalacanh-backend/internal/nutrition"
	"comnhalacanh-backend/internal/recommendation"
)

// ReadinessChecker is optionally implemented by catalog stores to verify runtime readiness.
type ReadinessChecker interface {
	CheckReady(ctx context.Context) error
}

// ServerConfig wires dependencies and runtime limits for the HTTP router.
type ServerConfig struct {
	NutritionBundle *nutrition.MVPBundle
	NutritionFlags  nutrition.MVPFlags
	Auth            AuthService
	Recovery        RecoveryService
	Notebook        notebook.Store
	Store           catalog.Store
	ChatClient      chat.InferenceClient
	RatePerMin      int
	Logger          *slog.Logger
	ReadyCheck      func(ctx context.Context) error
}

// NewHandler constructs the full HTTP handler chain with routing and middleware.
func NewHandler(cfg ServerConfig) http.Handler {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	engine := recommendation.NewEngine(cfg.Store)
	chatClient := cfg.ChatClient
	if chatClient == nil {
		chatClient = chat.NewLocalGroundedClient()
	}
	chatSvc := chat.NewService(cfg.Store, engine, chatClient)
	chatSvc.SetNutrition(cfg.NutritionBundle, cfg.NutritionFlags)
	h := NewHandlers(cfg.Store, engine, chatSvc)
	h.logger = logger
	h.nutritionBundle = cfg.NutritionBundle
	h.nutritionFlags = cfg.NutritionFlags
	if cfg.ReadyCheck != nil {
		h.readyCheck = cfg.ReadyCheck
	} else if rc, ok := cfg.Store.(ReadinessChecker); ok {
		h.readyCheck = rc.CheckReady
	}

	mux := http.NewServeMux()
	mountAuth(mux, cfg.Auth)
	mountRecovery(mux, cfg.Recovery)
	mountNotebook(mux, cfg.Auth, cfg.Notebook)
	mux.HandleFunc("GET /healthz", h.Healthz)
	mux.HandleFunc("GET /readyz", h.Readyz)
	mux.HandleFunc("GET /v1/ingredients", h.SearchIngredients)
	mux.HandleFunc("GET /v1/recipes", h.ListRecipes)
	mux.HandleFunc("GET /v1/recipes/{id}", h.GetRecipe)
	mux.HandleFunc("POST /v1/recommendations", h.Recommend)
	mux.HandleFunc("POST /v1/chat", requireAccount(cfg.Auth, h.Chat))

	limiter := NewRateLimiter(cfg.RatePerMin)

	var handler http.Handler = mux
	handler = withRateLimit(limiter, handler)
	handler = withRecover(logger, handler)
	handler = withSafeAccessLog(logger, handler)
	handler = withSecurityAndCORS(handler)
	handler = withRequestID(handler)
	return handler
}
