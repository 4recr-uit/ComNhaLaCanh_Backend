package main

import (
	"context"
	"encoding/base64"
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
	authEnabled := envBoolOrDefault("AUTH_ENABLED", false)
	trustedProxies := splitCSV(os.Getenv("TRUSTED_PROXIES"))

	dbCfg, err := database.ResolveConfig(os.Getenv)
	if err != nil {
		logger.Error("invalid storage configuration", "error", database.SafeError(err))
		os.Exit(1)
	}
	if authEnabled && dbCfg.Mode != database.StoragePostgres {
		logger.Error("AUTH_ENABLED=true requires PostgreSQL storage; refusing in-memory accounts")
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

	var (
		authSvc    httpapi.AuthService
		readyCheck func(ctx context.Context) error
	)
	authRL := httpapi.DefaultAuthRateLimitConfig()
	authRL.RegisterPerIPMin = envIntOrDefault("AUTH_RATE_REGISTER_PER_IP_MIN", authRL.RegisterPerIPMin)
	authRL.RegisterPerEmailHour = envIntOrDefault("AUTH_RATE_REGISTER_PER_EMAIL_HOUR", authRL.RegisterPerEmailHour)
	authRL.VerifyPerIPMin = envIntOrDefault("AUTH_RATE_VERIFY_PER_IP_MIN", authRL.VerifyPerIPMin)
	authRL.ResendPerIPMin = envIntOrDefault("AUTH_RATE_RESEND_PER_IP_MIN", authRL.ResendPerIPMin)
	authRL.LoginPerIPMin = envIntOrDefault("AUTH_RATE_LOGIN_PER_IP_MIN", authRL.LoginPerIPMin)
	authRL.LoginMaxFailPerEmail = envIntOrDefault("AUTH_RATE_LOGIN_MAX_FAIL_PER_EMAIL", authRL.LoginMaxFailPerEmail)
	authRL.LoginFailWindow = time.Duration(envIntOrDefault("AUTH_RATE_LOGIN_FAIL_WINDOW_SECONDS", int(authRL.LoginFailWindow.Seconds()))) * time.Second
	authRL.RefreshPerIPMin = envIntOrDefault("AUTH_RATE_REFRESH_PER_IP_MIN", authRL.RefreshPerIPMin)
	authRL.LogoutPerIPMin = envIntOrDefault("AUTH_RATE_LOGOUT_PER_IP_MIN", authRL.LogoutPerIPMin)
	authRL.MePerIPMin = envIntOrDefault("AUTH_RATE_ME_PER_IP_MIN", authRL.MePerIPMin)

	if authEnabled {
		authStore := auth.NewPostgresStore(pool)
		checkCtx, checkCancel := context.WithTimeout(ctx, 5*time.Second)
		if err := authStore.CheckReady(checkCtx); err != nil {
			checkCancel()
			logger.Error("auth schema check failed", "error", err)
			os.Exit(1)
		}
		checkCancel()

		otpSecret, err := parseSecretEnv("AUTH_OTP_HMAC_SECRET")
		if err != nil {
			logger.Error("invalid auth secret configuration", "error", err)
			os.Exit(1)
		}

		smtpSender, err := mail.NewSMTPSender(mail.SMTPConfig{
			Host:              os.Getenv("SMTP_HOST"),
			Port:              envIntOrDefault("SMTP_PORT", 1025),
			From:              os.Getenv("SMTP_FROM"),
			Username:          os.Getenv("SMTP_USERNAME"),
			Password:          os.Getenv("SMTP_PASSWORD"),
			Timeout:           time.Duration(envIntOrDefault("SMTP_TIMEOUT_SECONDS", 10)) * time.Second,
			RequireTLS:        envBoolOrDefault("SMTP_REQUIRE_TLS", false),
			AllowInsecureAuth: envBoolOrDefault("SMTP_ALLOW_INSECURE_AUTH", false),
		})
		if err != nil {
			logger.Error("invalid SMTP configuration", "error", err)
			os.Exit(1)
		}

		authCfg := auth.DefaultConfig()
		authCfg.OTPSecret = otpSecret
		authCfg.AccessTokenTTL = time.Duration(envIntOrDefault("AUTH_ACCESS_TOKEN_TTL_SECONDS", int(authCfg.AccessTokenTTL.Seconds()))) * time.Second
		authCfg.SessionTTL = time.Duration(envIntOrDefault("AUTH_SESSION_TTL_SECONDS", int(authCfg.SessionTTL.Seconds()))) * time.Second
		authCfg.VerificationTTL = time.Duration(envIntOrDefault("AUTH_VERIFICATION_TTL_SECONDS", int(authCfg.VerificationTTL.Seconds()))) * time.Second
		authCfg.RegistrationTTL = time.Duration(envIntOrDefault("AUTH_REGISTRATION_TTL_SECONDS", int(authCfg.RegistrationTTL.Seconds()))) * time.Second
		authCfg.ResendCooldown = time.Duration(envIntOrDefault("AUTH_RESEND_COOLDOWN_SECONDS", int(authCfg.ResendCooldown.Seconds()))) * time.Second
		authCfg.MaxVerificationAttempts = envIntOrDefault("AUTH_MAX_VERIFICATION_ATTEMPTS", authCfg.MaxVerificationAttempts)
		authCfg.MaxResendCount = envIntOrDefault("AUTH_MAX_RESEND_COUNT", authCfg.MaxResendCount)
		authCfg.HashConcurrency = envIntOrDefault("AUTH_HASH_CONCURRENCY", authCfg.HashConcurrency)
		authCfg.CleanupInterval = time.Duration(envIntOrDefault("AUTH_CLEANUP_INTERVAL_SECONDS", int(authCfg.CleanupInterval.Seconds()))) * time.Second

		realAuthSvc, err := auth.NewService(authStore, auth.NewPasswordHasher(authCfg.HashConcurrency), smtpSender, authCfg, logger)
		if err != nil {
			logger.Error("failed to initialize auth service", "error", err)
			os.Exit(1)
		}
		authSvc = realAuthSvc
		if rc, ok := store.(httpapi.ReadinessChecker); ok {
			readyCheck = func(ctx context.Context) error {
				if err := rc.CheckReady(ctx); err != nil {
					return err
				}
				return authStore.CheckReady(ctx)
			}
		} else {
			readyCheck = authStore.CheckReady
		}

		if authCfg.CleanupInterval > 0 {
			go runAuthCleanup(ctx, realAuthSvc, authCfg.CleanupInterval, logger)
		}
		logger.Info("email auth enabled")
	} else {
		logger.Info("email auth disabled")
	}

	handler := httpapi.NewHandler(httpapi.ServerConfig{
		Store:          store,
		ChatClient:     chatClient,
		RatePerMin:     ratePerMin,
		Logger:         logger,
		ReadyCheck:     readyCheck,
		AuthService:    authSvc,
		AuthRateLimits: &authRL,
		TrustedProxies: trustedProxies,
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
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	default:
		return fallback
	}
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseSecretEnv(key string) ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil, fmt.Errorf("%s is required when AUTH_ENABLED=true", key)
	}
	var secret []byte
	if strings.HasPrefix(raw, "base64:") {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(raw, "base64:"))
		if err != nil {
			return nil, fmt.Errorf("%s has invalid base64 encoding", key)
		}
		secret = decoded
	} else {
		secret = []byte(raw)
	}
	if len(secret) < auth.MinOTPSecretBytes {
		return nil, fmt.Errorf("%s must be at least %d bytes", key, auth.MinOTPSecretBytes)
	}
	return secret, nil
}

func runAuthCleanup(ctx context.Context, svc *auth.Service, interval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			deleted, err := svc.CleanupExpired(cCtx)
			cancel()
			if err != nil {
				logger.Warn("auth cleanup failed", "error", err)
			} else if deleted > 0 {
				logger.Info("auth cleanup completed", "deleted", deleted)
			}
		}
	}
}
