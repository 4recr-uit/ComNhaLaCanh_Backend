package database

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func mapGetenv(m map[string]string) func(string) string {
	return func(k string) string {
		return m[k]
	}
}

func TestResolveConfig_Modes(t *testing.T) {
	t.Run("auto empty defaults to memory", func(t *testing.T) {
		cfg, err := ResolveConfig(mapGetenv(map[string]string{}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Mode != StorageMemory {
			t.Fatalf("got mode %q, want %q", cfg.Mode, StorageMemory)
		}
	})

	t.Run("postgres mode fails fast when missing env", func(t *testing.T) {
		_, err := ResolveConfig(mapGetenv(map[string]string{
			"STORAGE_MODE": "postgres",
		}))
		if err == nil {
			t.Fatal("expected error when STORAGE_MODE=postgres with empty env")
		}
	})

	t.Run("memory mode ignores postgres host", func(t *testing.T) {
		cfg, err := ResolveConfig(mapGetenv(map[string]string{
			"STORAGE_MODE":  "memory",
			"POSTGRES_HOST": "postgres",
		}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Mode != StorageMemory {
			t.Fatalf("got mode %q, want %q", cfg.Mode, StorageMemory)
		}
	})

	t.Run("invalid storage mode errors", func(t *testing.T) {
		_, err := ResolveConfig(mapGetenv(map[string]string{
			"STORAGE_MODE": "sqlite",
		}))
		if err == nil {
			t.Fatal("expected error for unknown STORAGE_MODE")
		}
	})

	t.Run("auto with DATABASE_URL selects postgres", func(t *testing.T) {
		cfg, err := ResolveConfig(mapGetenv(map[string]string{
			"DATABASE_URL": "postgres://app:secret@localhost:5432/comnhalacanh?sslmode=disable",
		}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Mode != StoragePostgres || cfg.Source != "DATABASE_URL" {
			t.Fatalf("got (%q, %q), want (postgres, DATABASE_URL)", cfg.Mode, cfg.Source)
		}
	})
}

func TestResolvePostgresDSN_SpecialCharactersPassword(t *testing.T) {
	specialPass := `p@ss:w/rd?123#45%6&7=8 +!$'\"\\`
	dsn, source, err := ResolvePostgresDSN(mapGetenv(map[string]string{
		"POSTGRES_HOST":     "postgres",
		"POSTGRES_PORT":     "5432",
		"POSTGRES_USER":     "comnha_user",
		"POSTGRES_PASSWORD": specialPass,
		"POSTGRES_DB":       "comnhalacanh",
		"POSTGRES_SSLMODE":  "require",
	}))
	if err != nil {
		t.Fatalf("ResolvePostgresDSN: %v", err)
	}
	if source != "POSTGRES_*" {
		t.Fatalf("got source %q, want POSTGRES_*", source)
	}

	parsed, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("pgxpool.ParseConfig: %v", err)
	}
	if parsed.ConnConfig.Password != specialPass {
		t.Fatalf("round-trip password mismatch: got %q, want %q", parsed.ConnConfig.Password, specialPass)
	}
	if parsed.ConnConfig.User != "comnha_user" || parsed.ConnConfig.Database != "comnhalacanh" {
		t.Fatalf("unexpected user/db: %s/%s", parsed.ConnConfig.User, parsed.ConnConfig.Database)
	}
}

func TestResolvePostgresDSN_IncompleteDiscreteVars(t *testing.T) {
	_, _, err := ResolvePostgresDSN(mapGetenv(map[string]string{
		"POSTGRES_HOST": "postgres",
		"POSTGRES_USER": "app",
	}))
	if err == nil {
		t.Fatal("expected error for missing POSTGRES_DB and POSTGRES_PASSWORD")
	}
	if !strings.Contains(err.Error(), "POSTGRES_DB") || !strings.Contains(err.Error(), "POSTGRES_PASSWORD") {
		t.Fatalf("error should name missing variables, got: %v", err)
	}
}

func TestSafeError_RedactsCredentials(t *testing.T) {
	err := errors.New("connect failed: postgres://myuser:SuperSecret123@db.internal:5432/prod?sslmode=require and password=AnotherSecret")
	safe := SafeError(err)
	if strings.Contains(safe, "SuperSecret123") || strings.Contains(safe, "AnotherSecret") {
		t.Fatalf("SafeError leaked credential: %s", safe)
	}
	if !strings.Contains(safe, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in output: %s", safe)
	}
}
