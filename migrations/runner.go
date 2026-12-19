package migrations

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type MigrationItemStatus struct {
	Version int64
	Name    string
	State   string
}
type StatusReport struct {
	Initialized bool
	HasVersion  bool
	Version     int64
	Dirty       bool
	Format      string
	Items       []MigrationItemStatus
}
type Runner struct{ pool *pgxpool.Pool }

func NewRunner(pool *pgxpool.Pool) *Runner { return &Runner{pool: pool} }

type history struct {
	format  string
	version int64
	dirty   bool
	applied map[int64]string
}

func (r *Runner) begin(ctx context.Context) (pgx.Tx, error) {
	if r == nil || r.pool == nil {
		return nil, errors.New("postgres pool not initialized")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	// Serialize against both historical runners during the transition.
	for _, id := range []int64{761245931, 748291045192837461} {
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", id); err != nil {
			_ = tx.Rollback(context.Background())
			return nil, err
		}
	}
	return tx, nil
}

func readHistory(ctx context.Context, tx pgx.Tx) (history, error) {
	h := history{applied: map[int64]string{}}
	var exists, checksum, dirty bool
	err := tx.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL,
 EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid=to_regclass('schema_migrations') AND attname='checksum' AND NOT attisdropped),
 EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid=to_regclass('schema_migrations') AND attname='dirty' AND NOT attisdropped)`).Scan(&exists, &checksum, &dirty)
	if err != nil || !exists {
		return h, err
	}
	switch {
	case checksum && !dirty:
		h.format = "checksum"
		rows, err := tx.Query(ctx, "SELECT version, checksum FROM schema_migrations ORDER BY version")
		if err != nil {
			return h, err
		}
		defer rows.Close()
		for rows.Next() {
			var v int64
			var sum string
			if err := rows.Scan(&v, &sum); err != nil {
				return h, err
			}
			h.applied[v] = sum
			h.version = v
		}
		return h, rows.Err()
	case dirty && !checksum:
		h.format = "legacy"
		rows, err := tx.Query(ctx, "SELECT version, dirty FROM schema_migrations")
		if err != nil {
			return h, err
		}
		defer rows.Close()
		count := 0
		for rows.Next() {
			count++
			if count > 1 {
				return h, errors.New("legacy migration history has multiple rows; inspect database")
			}
			if err := rows.Scan(&h.version, &h.dirty); err != nil {
				return h, err
			}
			if h.version <= 0 {
				return h, errors.New("invalid legacy migration version")
			}
		}
		return h, rows.Err()
	default:
		return h, errors.New("unrecognized schema_migrations layout")
	}
}

func createHistory(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
 version BIGINT PRIMARY KEY, name TEXT NOT NULL, checksum TEXT NOT NULL,
 applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`)
	return err
}
func scriptChecksum(sql string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ReplaceAll(sql, "\r\n", "\n"))))
}
func record(ctx context.Context, tx pgx.Tx, m Migration) error {
	_, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version,name,checksum) VALUES($1,$2,$3)`, m.Version, m.Name, scriptChecksum(m.SQL))
	return err
}
func checkHistory(h history, list []Migration) error {
	if h.format == "legacy" {
		return errors.New("legacy version/dirty history: inspect status and use adopt-legacy; dirty databases require manual repair first")
	}
	known := map[int64]bool{}
	for _, m := range list {
		known[m.Version] = true
		if sum, ok := h.applied[m.Version]; ok {
			if sum != scriptChecksum(m.SQL) {
				return fmt.Errorf("migration %d checksum mismatch", m.Version)
			}
		} else if m.Version < h.version {
			return fmt.Errorf("out-of-order migration %d", m.Version)
		}
	}
	for v := range h.applied {
		if !known[v] {
			return fmt.Errorf("database migration %d is newer than or missing from this binary", v)
		}
	}
	return nil
}

func (r *Runner) Version(ctx context.Context) (int64, bool, bool, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return 0, false, false, err
	}
	defer tx.Rollback(context.Background())
	h, err := readHistory(ctx, tx)
	return h.version, h.dirty, h.version > 0, err
}
func (r *Runner) Status(ctx context.Context, list []Migration) (StatusReport, error) {
	if err := validate(list); err != nil {
		return StatusReport{}, err
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return StatusReport{}, err
	}
	defer tx.Rollback(context.Background())
	h, err := readHistory(ctx, tx)
	if err != nil {
		return StatusReport{}, err
	}
	report := StatusReport{Initialized: h.format != "", HasVersion: h.version > 0, Version: h.version, Dirty: h.dirty, Format: h.format}
	if h.format != "legacy" {
		if err := checkHistory(h, list); err != nil {
			return report, err
		}
	}
	for _, m := range list {
		state := "pending"
		if m.Version <= h.version {
			state = "applied"
			if h.format == "legacy" {
				state = "legacy-unverified"
			}
		}
		if m.Version == h.version && h.dirty {
			state = "dirty"
		}
		report.Items = append(report.Items, MigrationItemStatus{m.Version, m.Name, state})
	}
	return report, nil
}

// Up applies all pending SQL and its history in one transaction. Errors roll back both.
func (r *Runner) Up(ctx context.Context, list []Migration) ([]int64, int64, error) {
	if err := validate(list); err != nil {
		return nil, 0, err
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback(context.Background())
	h, err := readHistory(ctx, tx)
	if err != nil {
		return nil, 0, err
	}
	if err := checkHistory(h, list); err != nil {
		return nil, h.version, err
	}
	if err := createHistory(ctx, tx); err != nil {
		return nil, h.version, err
	}
	applied := []int64{}
	version := h.version
	for _, m := range list {
		if _, ok := h.applied[m.Version]; ok {
			continue
		}
		body, _ := transactionBody(m.SQL)
		if _, err := tx.Exec(ctx, body, pgx.QueryExecModeSimpleProtocol); err != nil {
			return nil, h.version, fmt.Errorf("migration %s: %w", m.Name, err)
		}
		if err := record(ctx, tx, m); err != nil {
			return nil, h.version, err
		}
		applied = append(applied, m.Version)
		version = m.Version
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, h.version, err
	}
	return applied, version, nil
}

func (r *Runner) DownOne(ctx context.Context, list []Migration) (int64, int64, error) {
	if err := validate(list); err != nil {
		return 0, 0, err
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(context.Background())
	h, err := readHistory(ctx, tx)
	if err != nil {
		return 0, 0, err
	}
	if err := checkHistory(h, list); err != nil {
		return 0, 0, err
	}
	if h.version == 0 {
		return 0, 0, errors.New("no applied migrations to roll back")
	}
	var previous int64
	for _, m := range list {
		if m.Version == h.version {
			body, err := transactionBody(m.DownSQL)
			if err != nil {
				return 0, 0, err
			}
			if _, err := tx.Exec(ctx, body, pgx.QueryExecModeSimpleProtocol); err != nil {
				return 0, 0, err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM schema_migrations WHERE version=$1", m.Version); err != nil {
				return 0, 0, err
			}
			if err := tx.Commit(ctx); err != nil {
				return 0, 0, err
			}
			return h.version, previous, nil
		}
		previous = m.Version
	}
	return 0, 0, errors.New("applied migration is missing")
}

// Baseline only supports the original catalog schema initialized by Docker.
func (r *Runner) Baseline(ctx context.Context, list []Migration, version int64) error {
	if version != 1 {
		return errors.New("baseline only supports the original catalog at version 1")
	}
	if err := validate(list); err != nil {
		return err
	}
	if len(list) == 0 || list[0].Version != 1 {
		return errors.New("catalog migration 1 is missing")
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	h, err := readHistory(ctx, tx)
	if err != nil {
		return err
	}
	if h.format == "legacy" || len(h.applied) > 0 {
		return errors.New("migration history already exists; use up or adopt-legacy")
	}
	if err := verifyLegacyTables(ctx, tx, 1); err != nil {
		return err
	}
	if err := createHistory(ctx, tx); err != nil {
		return err
	}
	if err := record(ctx, tx, list[0]); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// AdoptLegacy is an explicit operator attestation: legacy history has no checksums.
// A non-nil repairedVersion is reserved for manually repaired legacy dirty databases.
// Application tables are never changed; only migration metadata is converted.
func (r *Runner) AdoptLegacy(ctx context.Context, list []Migration, repairedVersion *int64) error {
	if err := validate(list); err != nil {
		return err
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	h, err := readHistory(ctx, tx)
	if err != nil {
		return err
	}
	if h.format != "legacy" {
		return errors.New("adopt/force is only supported for legacy version/dirty history; checksum history cannot be overwritten")
	}
	version := h.version
	if repairedVersion != nil {
		if !h.dirty {
			return errors.New("force is only supported for manually repaired legacy dirty history")
		}
		version = *repairedVersion
	} else if h.dirty {
		return errors.New("legacy database is dirty; repair the schema before explicitly confirming force")
	}
	// Only versions shipped before the two runners were unified can be adopted.
	if version < 0 || version > 2 {
		return errors.New("unsupported legacy migration version")
	}
	if err := verifyLegacyTables(ctx, tx, version); err != nil {
		return err
	}
	found := version == 0
	for _, m := range list {
		if m.Version == version {
			found = true
		}
	}
	if !found {
		return errors.New("legacy version missing from migration files")
	}
	if _, err := tx.Exec(ctx, "DROP TABLE schema_migrations"); err != nil {
		return err
	}
	if err := createHistory(ctx, tx); err != nil {
		return err
	}
	for _, m := range list {
		if m.Version <= version {
			if err := record(ctx, tx, m); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

func verifyLegacyTables(ctx context.Context, tx pgx.Tx, version int64) error {
	groups := [][]string{
		{"ingredients", "ingredient_unit_conversions", "nutrition_profiles", "recipes", "recipe_ingredients", "cooking_steps", "collections"},
		{"users", "email_credentials", "registration_attempts", "auth_sessions", "auth_tokens", "auth_rate_limits"},
	}
	for i, tables := range groups {
		for _, table := range tables {
			var exists bool
			if err := tx.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
				return err
			}
			expected := int64(i+1) <= version
			if exists != expected {
				return fmt.Errorf("schema does not match legacy version %d: table %s exists=%t; inspect and repair manually", version, table, exists)
			}
		}
	}
	return nil
}
