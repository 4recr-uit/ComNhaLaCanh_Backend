package migrate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const advisoryLockID int64 = 748291045192837461

var migrationFileRe = regexp.MustCompile(`^(\d+)_([a-zA-Z0-9_-]+)\.(up|down)\.sql$`)

var coreV1Tables = []string{
	"ingredients",
	"ingredient_unit_conversions",
	"nutrition_profiles",
	"recipes",
	"recipe_ingredients",
	"cooking_steps",
	"collections",
}

// Migration represents one versioned up/down SQL pair compatible with golang-migrate naming.
type Migration struct {
	Version int64
	Name    string
	UpSQL   string
	DownSQL string
}

// MigrationItemStatus describes the state of a single migration version.
type MigrationItemStatus struct {
	Version int64
	Name    string
	State   string // applied, pending, dirty
}

// StatusReport summarizes the database's current migration state.
type StatusReport struct {
	Initialized bool
	HasVersion  bool
	Version     int64
	Dirty       bool
	Items       []MigrationItemStatus
}

// Runner executes versioned SQL migrations against PostgreSQL using schema_migrations.
type Runner struct {
	pool *pgxpool.Pool
}

// NewRunner creates a Runner backed by pool.
func NewRunner(pool *pgxpool.Pool) *Runner {
	return &Runner{pool: pool}
}

// LoadMigrations reads and validates *.up.sql and *.down.sql files from dir.
func LoadMigrations(dir string) ([]Migration, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations dir %q: %w", dir, err)
	}

	byVersion := make(map[int64]*Migration)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		m := migrationFileRe.FindStringSubmatch(entry.Name())
		if m == nil {
			continue
		}

		ver, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || ver <= 0 {
			return nil, fmt.Errorf("invalid migration version in %q", entry.Name())
		}
		name := m[2]
		dirKind := m[3]

		content, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", entry.Name(), err)
		}

		item, exists := byVersion[ver]
		if !exists {
			item = &Migration{Version: ver, Name: name}
			byVersion[ver] = item
		}

		switch dirKind {
		case "up":
			if item.UpSQL != "" {
				return nil, fmt.Errorf("duplicate up migration for version %d", ver)
			}
			item.UpSQL = string(content)
			item.Name = name
		case "down":
			if item.DownSQL != "" {
				return nil, fmt.Errorf("duplicate down migration for version %d", ver)
			}
			item.DownSQL = string(content)
		}
	}

	if len(byVersion) == 0 {
		return nil, fmt.Errorf("no valid migration files found in %q", dir)
	}

	out := make([]Migration, 0, len(byVersion))
	for _, item := range byVersion {
		if strings.TrimSpace(item.UpSQL) == "" {
			return nil, fmt.Errorf("migration version %d (%s) is missing a non-empty .up.sql file", item.Version, item.Name)
		}
		out = append(out, *item)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Version < out[j].Version
	})
	return out, nil
}

// Version returns the current schema_migrations version without modifying the database.
func (r *Runner) Version(ctx context.Context) (version int64, dirty bool, hasVersion bool, err error) {
	if r == nil || r.pool == nil {
		return 0, false, false, errors.New("postgres pool not initialized")
	}
	return readVersionFromQueryer(ctx, r.pool)
}

// Status returns the current version and per-file migration status.
func (r *Runner) Status(ctx context.Context, dir string) (StatusReport, error) {
	migrations, err := LoadMigrations(dir)
	if err != nil {
		return StatusReport{}, err
	}

	var tableExists bool
	if err := r.pool.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&tableExists); err != nil {
		return StatusReport{}, fmt.Errorf("check schema_migrations: %w", err)
	}

	var ver int64
	var dirty, hasVersion bool
	if tableExists {
		ver, dirty, hasVersion, err = readVersionFromQueryer(ctx, r.pool)
		if err != nil {
			return StatusReport{}, err
		}
	}

	items := make([]MigrationItemStatus, 0, len(migrations))
	for _, m := range migrations {
		state := "pending"
		if hasVersion {
			if m.Version < ver {
				state = "applied"
			} else if m.Version == ver {
				if dirty {
					state = "dirty"
				} else {
					state = "applied"
				}
			}
		}
		items = append(items, MigrationItemStatus{
			Version: m.Version,
			Name:    m.Name,
			State:   state,
		})
	}

	return StatusReport{
		Initialized: tableExists,
		HasVersion:  hasVersion,
		Version:     ver,
		Dirty:       dirty,
		Items:       items,
	}, nil
}

// Up applies all pending up migrations in order.
func (r *Runner) Up(ctx context.Context, dir string) (applied []int64, finalVersion int64, err error) {
	migrations, err := LoadMigrations(dir)
	if err != nil {
		return nil, 0, err
	}

	return withAdvisoryLockResult(ctx, r.pool, func(conn *pgxpool.Conn) ([]int64, int64, error) {
		if err := ensureVersionTable(ctx, conn); err != nil {
			return nil, 0, err
		}

		currentVer, dirty, hasVersion, err := readVersionFromQueryer(ctx, conn)
		if err != nil {
			return nil, 0, err
		}
		if dirty {
			return nil, currentVer, fmt.Errorf("database is in dirty state at version %d; inspect schema, repair partial changes, and run 'migrate force %d' manually", currentVer, currentVer)
		}
		if !hasVersion {
			currentVer = 0
		}

		var appliedVersions []int64
		for _, m := range migrations {
			if m.Version <= currentVer {
				continue
			}

			if err := setVersionRecord(ctx, conn, m.Version, true); err != nil {
				return appliedVersions, currentVer, fmt.Errorf("mark version %d dirty: %w", m.Version, err)
			}

			if err := execSimpleScript(ctx, conn, m.UpSQL); err != nil {
				return appliedVersions, m.Version, fmt.Errorf("apply migration %d (%s): %w (database marked dirty at version %d)", m.Version, m.Name, err, m.Version)
			}

			if err := setVersionRecord(ctx, conn, m.Version, false); err != nil {
				return appliedVersions, m.Version, fmt.Errorf("mark version %d clean: %w", m.Version, err)
			}

			currentVer = m.Version
			appliedVersions = append(appliedVersions, m.Version)
		}

		return appliedVersions, currentVer, nil
	})
}

// Baseline records targetVersion in schema_migrations for an existing database
// whose schema was previously created outside the migration runner (e.g., docker-entrypoint-initdb.d).
func (r *Runner) Baseline(ctx context.Context, dir string, targetVersion int64) error {
	if targetVersion <= 0 {
		return fmt.Errorf("baseline version must be > 0, got %d", targetVersion)
	}

	migrations, err := LoadMigrations(dir)
	if err != nil {
		return err
	}
	found := false
	for _, m := range migrations {
		if m.Version == targetVersion {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("baseline version %d does not exist in %q", targetVersion, dir)
	}

	return withAdvisoryLock(ctx, r.pool, func(conn *pgxpool.Conn) error {
		if err := ensureVersionTable(ctx, conn); err != nil {
			return err
		}

		var existingCount int
		if err := conn.QueryRow(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&existingCount); err != nil {
			return fmt.Errorf("check schema_migrations count: %w", err)
		}
		if existingCount > 0 {
			return errors.New("schema_migrations already contains a version record; refusing baseline")
		}

		missing, err := missingCoreTables(ctx, conn)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			return fmt.Errorf("cannot baseline existing database: missing core tables [%s]; run 'migrate up' on a fresh or incomplete database instead", strings.Join(missing, ", "))
		}

		if err := setVersionRecord(ctx, conn, targetVersion, false); err != nil {
			return fmt.Errorf("record baseline version %d: %w", targetVersion, err)
		}
		return nil
	})
}

// Force manually sets schema_migrations to targetVersion with dirty=false for recovery.
// Passing 0 clears schema_migrations completely.
func (r *Runner) Force(ctx context.Context, targetVersion int64) error {
	if targetVersion < 0 {
		return fmt.Errorf("force version must be >= 0, got %d", targetVersion)
	}

	return withAdvisoryLock(ctx, r.pool, func(conn *pgxpool.Conn) error {
		if err := ensureVersionTable(ctx, conn); err != nil {
			return err
		}
		if targetVersion == 0 {
			if _, err := conn.Exec(ctx, `TRUNCATE schema_migrations`); err != nil {
				return fmt.Errorf("clear schema_migrations: %w", err)
			}
			return nil
		}
		return setVersionRecord(ctx, conn, targetVersion, false)
	})
}

// DownOne rolls back the single latest applied migration using its .down.sql script.
func (r *Runner) DownOne(ctx context.Context, dir string) (rolledBack int64, newVersion int64, err error) {
	migrations, err := LoadMigrations(dir)
	if err != nil {
		return 0, 0, err
	}

	var rolled, nextVer int64
	err = withAdvisoryLock(ctx, r.pool, func(conn *pgxpool.Conn) error {
		if err := ensureVersionTable(ctx, conn); err != nil {
			return err
		}
		currentVer, dirty, hasVersion, err := readVersionFromQueryer(ctx, conn)
		if err != nil {
			return err
		}
		if !hasVersion || currentVer == 0 {
			return errors.New("no applied migrations to roll back")
		}
		if dirty {
			return fmt.Errorf("database is in dirty state at version %d; resolve manually before running down", currentVer)
		}

		var target *Migration
		var prevVersion int64
		for i := range migrations {
			if migrations[i].Version == currentVer {
				target = &migrations[i]
				if i > 0 {
					prevVersion = migrations[i-1].Version
				}
				break
			}
		}
		if target == nil {
			return fmt.Errorf("applied version %d not found in %q", currentVer, dir)
		}
		if strings.TrimSpace(target.DownSQL) == "" {
			return fmt.Errorf("migration version %d (%s) has no .down.sql script", target.Version, target.Name)
		}

		if err := setVersionRecord(ctx, conn, target.Version, true); err != nil {
			return err
		}
		if err := execSimpleScript(ctx, conn, target.DownSQL); err != nil {
			return fmt.Errorf("rollback migration %d (%s): %w (database marked dirty at version %d)", target.Version, target.Name, err, target.Version)
		}

		if prevVersion == 0 {
			if _, err := conn.Exec(ctx, `TRUNCATE schema_migrations`); err != nil {
				return err
			}
		} else {
			if err := setVersionRecord(ctx, conn, prevVersion, false); err != nil {
				return err
			}
		}

		rolled = target.Version
		nextVer = prevVersion
		return nil
	})
	return rolled, nextVer, err
}

func ensureVersionTable(ctx context.Context, conn *pgxpool.Conn) error {
	_, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version bigint NOT NULL PRIMARY KEY,
			dirty boolean NOT NULL
		)
	`)
	if err != nil {
		return fmt.Errorf("ensure schema_migrations table: %w", err)
	}
	return nil
}

type rowQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func readVersionFromQueryer(ctx context.Context, q rowQueryer) (int64, bool, bool, error) {
	var tableExists bool
	if err := q.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&tableExists); err != nil {
		return 0, false, false, fmt.Errorf("check schema_migrations: %w", err)
	}
	if !tableExists {
		return 0, false, false, nil
	}

	var version int64
	var dirty bool
	err := q.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&version, &dirty)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, false, false, nil
		}
		return 0, false, false, fmt.Errorf("query schema_migrations: %w", err)
	}
	return version, dirty, true, nil
}

func setVersionRecord(ctx context.Context, conn *pgxpool.Conn, version int64, dirty bool) error {
	if _, err := conn.Exec(ctx, `TRUNCATE schema_migrations`); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, `INSERT INTO schema_migrations (version, dirty) VALUES ($1, $2)`, version, dirty)
	return err
}

func execSimpleScript(ctx context.Context, conn *pgxpool.Conn, sqlScript string) error {
	_, err := conn.Conn().PgConn().Exec(ctx, sqlScript).ReadAll()
	if err != nil {
		// Clean up any aborted transaction left open on this connection session.
		_, _ = conn.Conn().PgConn().Exec(context.Background(), "ROLLBACK").ReadAll()
		return err
	}
	return nil
}

func missingCoreTables(ctx context.Context, conn *pgxpool.Conn) ([]string, error) {
	var missing []string
	for _, table := range coreV1Tables {
		var exists bool
		if err := conn.QueryRow(ctx, `SELECT to_regclass('public.' || $1) IS NOT NULL`, table).Scan(&exists); err != nil {
			return nil, fmt.Errorf("verify table %q: %w", table, err)
		}
		if !exists {
			missing = append(missing, table)
		}
	}
	return missing, nil
}

func withAdvisoryLock(ctx context.Context, pool *pgxpool.Pool, fn func(conn *pgxpool.Conn) error) error {
	_, _, err := withAdvisoryLockResult(ctx, pool, func(conn *pgxpool.Conn) ([]int64, int64, error) {
		return nil, 0, fn(conn)
	})
	return err
}

func withAdvisoryLockResult(ctx context.Context, pool *pgxpool.Pool, fn func(conn *pgxpool.Conn) ([]int64, int64, error)) ([]int64, int64, error) {
	if pool == nil {
		return nil, 0, errors.New("postgres pool not initialized")
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("acquire postgres connection: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, advisoryLockID); err != nil {
		return nil, 0, fmt.Errorf("acquire migration advisory lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, advisoryLockID)
	}()

	return fn(conn)
}
