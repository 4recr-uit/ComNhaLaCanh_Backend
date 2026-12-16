package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/chat"
	"comnhalacanh-backend/internal/httpapi"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	port := envOrDefault("PORT", "8080")
	seedFile := envOrDefault("SEED_FILE", "data/seed.json")
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	chatMode := strings.ToLower(envOrDefault("CHAT_MODE", "local"))
	qwenBaseURL := strings.TrimSpace(os.Getenv("QWEN_BASE_URL"))
	qwenAPIKey := strings.TrimSpace(os.Getenv("QWEN_API_KEY"))
	qwenModel := envOrDefault("QWEN_MODEL", "Qwen/Qwen4-35B-A3B")
	qwenTimeoutSec := envIntOrDefault("QWEN_TIMEOUT_SECONDS", 20)
	ratePerMin := envIntOrDefault("RATE_LIMIT_PER_MIN", 120)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var (
		store catalog.Store
		pool  *pgxpool.Pool
	)

	if databaseURL != "" {
		var err error
		pool, err = pgxpool.New(ctx, databaseURL)
		if err != nil {
			logger.Error("failed to connect to PostgreSQL", "error", err)
			os.Exit(1)
		}
		defer pool.Close()

		if err := pool.Ping(ctx); err != nil {
			logger.Error("failed to ping PostgreSQL", "error", err)
			os.Exit(1)
		}
		store = catalog.NewPostgresStore(pool)
		logger.Info("catalog storage initialized", "backend", "postgres")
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

	handler := httpapi.NewHandler(httpapi.ServerConfig{
		Store:      store,
		ChatClient: chatClient,
		RatePerMin: ratePerMin,
		Logger:     logger,
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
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
