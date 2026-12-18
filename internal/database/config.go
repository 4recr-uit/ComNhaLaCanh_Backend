package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// StorageMode controls how the backend selects its catalog storage.
type StorageMode string

const (
	StorageAuto     StorageMode = "auto"
	StoragePostgres StorageMode = "postgres"
	StorageMemory   StorageMode = "memory"
)

// ResolvedConfig holds the resolved storage backend and sanitized connection details.
type ResolvedConfig struct {
	Mode   StorageMode
	DSN    string
	Source string
}

var (
	uriCredentialRe = regexp.MustCompile(`(postgres(?:ql)?://)([^/\s@]+)@`)
	kvPasswordRe    = regexp.MustCompile(`(?i)\bpassword\s*=\s*(?:'[^']*'|\S+)`)
)

// SafeError returns a credential-redacted error message safe for logs and stderr.
func SafeError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	msg = uriCredentialRe.ReplaceAllString(msg, "${1}[REDACTED]@")
	msg = kvPasswordRe.ReplaceAllString(msg, "password=[REDACTED]")
	return msg
}

// ResolveConfig resolves STORAGE_MODE and PostgreSQL connection settings from getenv.
// When STORAGE_MODE=postgres, it fails fast if no valid PostgreSQL configuration is present,
// preventing accidental fallback to MemoryStore in production.
func ResolveConfig(getenv func(string) string) (ResolvedConfig, error) {
	if getenv == nil {
		return ResolvedConfig{}, errors.New("getenv function cannot be nil")
	}

	rawMode := strings.ToLower(strings.TrimSpace(getenv("STORAGE_MODE")))
	var mode StorageMode
	switch rawMode {
	case "", "auto":
		mode = StorageAuto
	case "postgres", "postgresql":
		mode = StoragePostgres
	case "memory":
		return ResolvedConfig{
			Mode:   StorageMemory,
			Source: "SEED_FILE",
		}, nil
	default:
		return ResolvedConfig{}, fmt.Errorf("invalid STORAGE_MODE %q: must be auto, postgres, or memory", rawMode)
	}

	dsn, source, err := ResolvePostgresDSN(getenv)
	if err != nil {
		return ResolvedConfig{}, err
	}

	if dsn != "" {
		return ResolvedConfig{
			Mode:   StoragePostgres,
			DSN:    dsn,
			Source: source,
		}, nil
	}

	if mode == StoragePostgres {
		return ResolvedConfig{}, errors.New("STORAGE_MODE=postgres requires DATABASE_URL or POSTGRES_HOST, POSTGRES_USER, POSTGRES_PASSWORD, and POSTGRES_DB")
	}

	return ResolvedConfig{
		Mode:   StorageMemory,
		Source: "SEED_FILE",
	}, nil
}

// ResolvePostgresDSN resolves a validated PostgreSQL DSN from DATABASE_URL or discrete POSTGRES_* / PG* variables.
// Returns ("", "", nil) when neither DATABASE_URL nor POSTGRES_HOST/PGHOST is configured.
func ResolvePostgresDSN(getenv func(string) string) (string, string, error) {
	if getenv == nil {
		return "", "", errors.New("getenv function cannot be nil")
	}

	if rawURL := strings.TrimSpace(getenv("DATABASE_URL")); rawURL != "" {
		if _, err := pgxpool.ParseConfig(rawURL); err != nil {
			return "", "", fmt.Errorf("invalid DATABASE_URL: %s", SafeError(err))
		}
		return rawURL, "DATABASE_URL", nil
	}

	host := firstNonEmpty(getenv, "POSTGRES_HOST", "PGHOST")
	if host == "" {
		return "", "", nil
	}

	port := firstNonEmptyDefault(getenv, "5432", "POSTGRES_PORT", "PGPORT")
	user := firstNonEmpty(getenv, "POSTGRES_USER", "PGUSER")
	password := firstNonEmptyRaw(getenv, "POSTGRES_PASSWORD", "PGPASSWORD")
	dbName := firstNonEmpty(getenv, "POSTGRES_DB", "PGDATABASE")
	sslMode := firstNonEmptyDefault(getenv, "disable", "POSTGRES_SSLMODE", "PGSSLMODE")
	allowEmptyPass := strings.EqualFold(strings.TrimSpace(getenv("POSTGRES_ALLOW_EMPTY_PASSWORD")), "true")

	var missing []string
	if user == "" {
		missing = append(missing, "POSTGRES_USER")
	}
	if dbName == "" {
		missing = append(missing, "POSTGRES_DB")
	}
	if password == "" && !allowEmptyPass {
		missing = append(missing, "POSTGRES_PASSWORD")
	}
	if len(missing) > 0 {
		return "", "", fmt.Errorf("incomplete PostgreSQL configuration (POSTGRES_HOST is set): missing %s", strings.Join(missing, ", "))
	}

	dsn, err := BuildPostgresURL(host, port, user, password, dbName, sslMode)
	if err != nil {
		return "", "", err
	}
	if _, err := pgxpool.ParseConfig(dsn); err != nil {
		return "", "", fmt.Errorf("invalid constructed PostgreSQL DSN: %s", SafeError(err))
	}
	return dsn, "POSTGRES_*", nil
}

// BuildPostgresURL constructs an RFC 3986 percent-encoded PostgreSQL connection URI,
// safely handling passwords with special characters.
func BuildPostgresURL(host, port, user, password, dbName, sslMode string) (string, error) {
	host = strings.TrimSpace(host)
	port = strings.TrimSpace(port)
	user = strings.TrimSpace(user)
	dbName = strings.TrimSpace(dbName)
	sslMode = strings.TrimSpace(sslMode)

	if host == "" {
		return "", errors.New("postgres host is required")
	}
	if port == "" {
		port = "5432"
	}
	if user == "" {
		return "", errors.New("postgres user is required")
	}
	if dbName == "" {
		return "", errors.New("postgres database name is required")
	}

	var userInfo *url.Userinfo
	if password != "" {
		userInfo = url.UserPassword(user, password)
	} else {
		userInfo = url.User(user)
	}

	u := &url.URL{
		Scheme: "postgres",
		User:   userInfo,
		Host:   net.JoinHostPort(host, port),
		Path:   "/" + strings.TrimPrefix(dbName, "/"),
	}
	if sslMode != "" {
		q := url.Values{}
		q.Set("sslmode", sslMode)
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// ConnectWithRetry establishes and pings a pgxpool.Pool with bounded linear backoff.
func ConnectWithRetry(ctx context.Context, dsn string, maxAttempts int, retryBaseDelay time.Duration, logger *slog.Logger) (*pgxpool.Pool, error) {
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	if retryBaseDelay <= 0 {
		retryBaseDelay = time.Second
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		pool, err := pgxpool.New(attemptCtx, dsn)
		if err == nil {
			err = pool.Ping(attemptCtx)
			if err != nil {
				pool.Close()
			}
		}
		cancel()

		if err == nil {
			return pool, nil
		}
		lastErr = err

		if ctx.Err() != nil || attempt == maxAttempts {
			return nil, fmt.Errorf("postgres unavailable after %d attempt(s): %s", attempt, SafeError(lastErr))
		}

		wait := time.Duration(attempt) * retryBaseDelay
		if logger != nil {
			logger.Warn("waiting for PostgreSQL connection",
				"attempt", attempt,
				"maxAttempts", maxAttempts,
				"retryIn", wait.String(),
				"error", SafeError(lastErr),
			)
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("postgres connection cancelled after %d attempt(s): %s", attempt, SafeError(ctx.Err()))
		case <-time.After(wait):
		}
	}

	return nil, fmt.Errorf("postgres unavailable: %s", SafeError(lastErr))
}

func firstNonEmpty(getenv func(string) string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func firstNonEmptyRaw(getenv func(string) string, keys ...string) string {
	for _, k := range keys {
		if v := getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func firstNonEmptyDefault(getenv func(string) string, fallback string, keys ...string) string {
	if v := firstNonEmpty(getenv, keys...); v != "" {
		return v
	}
	return fallback
}
