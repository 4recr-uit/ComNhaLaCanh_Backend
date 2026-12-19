// Package migrations embeds and applies forward migrations, including upgrading
// databases initialized by the original Docker entrypoint script.
package migrations

import (
	"context"
	"crypto/sha256"
	"embed"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed *.up.sql
var scripts embed.FS

type Migration struct {
	Version int64
	Name    string
	SQL     string
}

func Embedded() ([]Migration, error) {
	entries, err := scripts.ReadDir(".")
	if err != nil {
		return nil, err
	}
	var result []Migration
	for _, entry := range entries {
		name := entry.Name()
		version, err := strconv.ParseInt(strings.SplitN(name, "_", 2)[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid migration filename %s", name)
		}
		body, err := scripts.ReadFile(name)
		if err != nil {
			return nil, err
		}
		result = append(result, Migration{Version: version, Name: name, SQL: string(body)})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Version < result[j].Version })
	return result, nil
}

// Apply runs all pending migrations atomically under a database advisory lock.
// Applied scripts are immutable: a changed checksum is an error, never a replay.
func Apply(ctx context.Context, pool *pgxpool.Pool, list []Migration) error {
	if err := validate(list); err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(761245931)`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version BIGINT PRIMARY KEY, name TEXT NOT NULL, checksum TEXT NOT NULL,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT version, checksum FROM schema_migrations ORDER BY version`)
	if err != nil {
		return err
	}
	applied := map[int64]string{}
	var latest int64
	for rows.Next() {
		var version int64
		var checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			rows.Close()
			return err
		}
		applied[version] = checksum
		latest = version
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	known := map[int64]bool{}
	for _, migration := range list {
		known[migration.Version] = true
	}
	for version := range applied {
		if !known[version] {
			return fmt.Errorf("database migration %d is newer than or missing from this binary", version)
		}
	}
	for _, migration := range list {
		// Normalize checkout line endings so Windows and Linux share checksums.
		script := strings.ReplaceAll(migration.SQL, "\r\n", "\n")
		checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(script)))
		if prior, ok := applied[migration.Version]; ok {
			if prior != checksum {
				return fmt.Errorf("migration %d checksum mismatch", migration.Version)
			}
			continue
		}
		if migration.Version < latest {
			return fmt.Errorf("out-of-order migration %d", migration.Version)
		}
		body, err := transactionBody(script)
		if err != nil {
			return fmt.Errorf("migration %s: %w", migration.Name, err)
		}
		if _, err = tx.Exec(ctx, body, pgx.QueryExecModeSimpleProtocol); err != nil {
			return fmt.Errorf("migration %s: %w", migration.Name, err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO schema_migrations(version, name, checksum) VALUES($1,$2,$3)`, migration.Version, migration.Name, checksum); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func validate(list []Migration) error {
	var previous int64
	for _, migration := range list {
		if migration.Version <= previous || migration.Name == "" {
			return fmt.Errorf("migrations must have unique positive ascending versions")
		}
		if _, err := transactionBody(migration.SQL); err != nil {
			return err
		}
		previous = migration.Version
	}
	return nil
}

// Files remain executable directly by PostgreSQL. The runner owns the outer transaction.
func transactionBody(script string) (string, error) {
	script = strings.TrimSpace(script)
	if !strings.HasPrefix(script, "BEGIN;") || !strings.HasSuffix(script, "COMMIT;") {
		return "", fmt.Errorf("expected BEGIN/COMMIT wrapper")
	}
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(script, "BEGIN;"), "COMMIT;")), nil
}
