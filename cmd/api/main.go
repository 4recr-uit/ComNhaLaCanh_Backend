package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"comnhalacanh-backend/internal/auth"
	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/chat"
	"comnhalacanh-backend/internal/database"
	"comnhalacanh-backend/internal/httpapi"
	"comnhalacanh-backend/internal/mail"
	"comnhalacanh-backend/internal/notebook"
	"comnhalacanh-backend/internal/nutrition"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "Probe local HTTP health endpoint and exit")
	healthcheckPath := flag.String("healthcheck-path", "/healthz", "Path used by -healthcheck probe")
	flag.Parse()

	port := envOrDefault("PORT", "8080")
	if *healthcheck {
		os.Exit(runHealthcheck(port, *healthcheckPath))
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	seedFile := envOrDefault("SEED_FILE", "data/seed.json")
	chatMode := strings.ToLower(envOrDefault("CHAT_MODE", "local"))
	qwenBaseURL := strings.TrimSpace(os.Getenv("QWEN_BASE_URL"))
	qwenAPIKey := strings.TrimSpace(os.Getenv("QWEN_API_KEY"))
	qwenModel := envOrDefault("QWEN_MODEL", chat.DefaultQwenModel)
	qwenTimeoutSec := envIntOrDefault("QWEN_TIMEOUT_SECONDS", 20)
	writeTimeoutSec := envIntOrDefault("HTTP_WRITE_TIMEOUT_SECONDS", 30)
	if qwenTimeoutSec+10 > writeTimeoutSec {
		writeTimeoutSec = qwenTimeoutSec + 10
	}
	ratePerMin := envIntOrDefault("RATE_LIMIT_PER_MIN", 120)
	dbRetries := envIntOrDefault("DB_CONNECT_RETRIES", 5)

	dbCfg, err := database.ResolveConfig(os.Getenv)
	if err != nil {
		logger.Error("invalid storage configuration", "error", database.SafeError(err))
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var (
		store catalog.Store
		pool  *pgxpool.Pool
	)

	if dbCfg.Mode == database.StoragePostgres {
		pool, err = database.ConnectWithRetry(ctx, dbCfg.DSN, dbRetries, time.Second, logger)
		if err != nil {
			logger.Error("failed to connect to PostgreSQL", "source", dbCfg.Source, "error", database.SafeError(err))
			os.Exit(1)
		}
		defer pool.Close()

		store = catalog.NewPostgresStore(pool)
		logger.Info("catalog storage initialized", "backend", "postgres", "source", dbCfg.Source)
	} else {
		ds, err := catalog.LoadDatasetFromFile(seedFile)
		if err != nil {
			logger.Error("failed to load seed dataset", "file", seedFile, "error", err)
			os.Exit(1)
		}
		memStore, err := catalog.NewMemoryStore(ds)
		if err != nil {
			logger.Error("failed to initialize memory store", "error", err)
			os.Exit(1)
		}
		store = memStore
		logger.Info("catalog storage initialized", "backend", "memory", "seedFile", seedFile, "recipes", len(ds.Recipes), "ingredients", len(ds.Ingredients))
	}

	var chatClient chat.InferenceClient
	if chatMode == "qwen" && qwenBaseURL != "" {
		chatClient = chat.NewQwenClient(qwenBaseURL, qwenAPIKey, qwenModel, time.Duration(qwenTimeoutSec)*time.Second)
		logger.Info("chat client initialized", "mode", "qwen", "model", qwenModel)
	} else {
		chatClient = chat.NewLocalGroundedClient()
		logger.Info("chat client initialized", "mode", "local")
	}

	var authService httpapi.AuthService
	var recoveryService httpapi.RecoveryService
	var notebookStore notebook.Store
	if pool != nil {
		notebookStore = notebook.NewPostgresStore(pool)
		var verifier auth.GoogleVerifier
		if clientID := strings.TrimSpace(os.Getenv("GOOGLE_WEB_CLIENT_ID")); clientID != "" {
			verifier, err = auth.NewGoogleTokenVerifier(ctx, clientID)
			if err != nil {
				logger.Error("invalid GOOGLE_WEB_CLIENT_ID configuration")
				os.Exit(1)
			}
		} else {
			logger.Warn("Google authentication disabled: GOOGLE_WEB_CLIENT_ID is empty")
		}
		store := auth.NewPostgresStore(pool)
		authService = auth.NewService(store, verifier)
		key := strings.TrimSpace(os.Getenv("RESEND_API_KEY"))
		from := strings.TrimSpace(os.Getenv("RESEND_FROM"))
		resetURL := strings.TrimSpace(os.Getenv("PASSWORD_RESET_URL"))
		if key != "" || from != "" || resetURL != "" {
			sender, e := mail.NewResend(key, from, resetURL)
			if e != nil {
				logger.Error("invalid password recovery configuration")
				os.Exit(1)
			}
			recovery := auth.NewRecovery(store, sender, auth.NewPasswordHasher(2), func(error) { logger.Error("password recovery job failed") })
			recoveryService = recovery
			go recovery.Run(ctx)
		}
	} else if strings.TrimSpace(os.Getenv("GOOGLE_WEB_CLIENT_ID")) != "" {
		logger.Warn("Authentication disabled: PostgreSQL is required")
	}
	nutritionFlags := nutrition.MVPFlags{
		Enabled:         envBoolOrDefault("NUTRITION_MVP_ENABLED", false),
		AllowCandidates: envBoolOrDefault("NUTRITION_MVP_ALLOW_CANDIDATES", false),
	}
	var nutritionBundle *nutrition.MVPBundle
	if nutritionFlags.Enabled {
		bundlePath := strings.TrimSpace(os.Getenv("NUTRITION_MVP_BUNDLE_FILE"))
		if bundlePath != "" {
			nutritionBundle = loadNutritionBundle(logger, bundlePath)
			if nutritionBundle != nil {
				logger.Info("nutrition MVP bundle loaded", "file", bundlePath, "allowCandidates", nutritionFlags.AllowCandidates, "profiles", len(nutritionBundle.Profiles), "conversions", len(nutritionBundle.Conversions))
			}
		} else {
			logger.Warn("NUTRITION_MVP_ENABLED=true but NUTRITION_MVP_BUNDLE_FILE is empty; nutrition will stay hidden")
		}
	}

	handler := httpapi.NewHandler(httpapi.ServerConfig{
		NutritionBundle: nutritionBundle,
		NutritionFlags:  nutritionFlags,
		Auth:            authService,
		Recovery:        recoveryService,
		Notebook:        notebookStore,
		Store:           store,
		ChatClient:      chatClient,
		RatePerMin:      ratePerMin,
		Logger:          logger,
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      time.Duration(writeTimeoutSec) * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("HTTP server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server exited with error", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown error", "error", err)
			os.Exit(1)
		}
		logger.Info("server stopped cleanly")
	}
}

// loadNutritionBundle loads the nutrition MVP bundle. On any failure it logs an
// ERROR with the path and cause and returns nil, so the API keeps running and
// nutrition reports insufficient_data instead of exiting.
func loadNutritionBundle(logger *slog.Logger, path string) *nutrition.MVPBundle {
	bundle, err := nutrition.LoadMVPBundle(path)
	if err != nil {
		logger.Error("nutrition MVP bundle failed to load; nutrition will report insufficient_data", "file", path, "error", err)
		return nil
	}
	return bundle
}

func runHealthcheck(port, path string) int {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%s%s", port, path))
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envIntOrDefault(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

func envBoolOrDefault(key string, fallback bool) bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch raw {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
