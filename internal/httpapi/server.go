package httpapi

import (
	"log/slog"
	"net/http"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/chat"
	"comnhalacanh-backend/internal/recommendation"
)

// ServerConfig wires dependencies and runtime limits for the HTTP router.
type ServerConfig struct {
	Store       catalog.Store
	ChatClient  chat.InferenceClient
	RatePerMin  int
	Logger      *slog.Logger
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
	h := NewHandlers(cfg.Store, engine, chatSvc)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.Healthz)
	mux.HandleFunc("GET /v1/ingredients", h.SearchIngredients)
	mux.HandleFunc("GET /v1/recipes", h.ListRecipes)
	mux.HandleFunc("GET /v1/recipes/{id}", h.GetRecipe)
	mux.HandleFunc("POST /v1/recommendations", h.Recommend)
	mux.HandleFunc("POST /v1/chat", h.Chat)

	limiter := NewRateLimiter(cfg.RatePerMin)

	var handler http.Handler = mux
	handler = withRateLimit(limiter, handler)
	handler = withRecover(logger, handler)
	handler = withSafeAccessLog(logger, handler)
	handler = withSecurityAndCORS(handler)
	handler = withRequestID(handler)
	return handler
}
