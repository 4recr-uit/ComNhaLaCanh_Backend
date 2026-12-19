package migrate

import (
	"comnhalacanh-backend/migrations"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

var migrationFileRe = regexp.MustCompile(`^(\d+)_([a-zA-Z0-9_-]+)\.(up|down)\.sql$`)

// Migration represents one versioned up/down SQL pair compatible with golang-migrate naming.
type Migration struct {
	Version int64
	Name    string
	UpSQL   string
	DownSQL string
}

type MigrationItemStatus = migrations.MigrationItemStatus
type StatusReport = migrations.StatusReport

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

		if item.Name != name {
			return nil, fmt.Errorf("migration pair name mismatch at version %d", ver)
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

// Every entry point delegates execution and history handling to the same engine.
func canonical(dir string) ([]migrations.Migration, error) {
	files, err := LoadMigrations(dir)
	if err != nil {
		return nil, err
	}
	out := make([]migrations.Migration, 0, len(files))
	for _, m := range files {
		out = append(out, migrations.Migration{Version: m.Version, Name: m.Name, SQL: m.UpSQL, DownSQL: m.DownSQL})
	}
	return out, nil
}
func (r *Runner) Version(ctx context.Context) (int64, bool, bool, error) {
	return migrations.NewRunner(r.pool).Version(ctx)
}
func (r *Runner) Status(ctx context.Context, dir string) (StatusReport, error) {
	list, err := canonical(dir)
	if err != nil {
		return StatusReport{}, err
	}
	return migrations.NewRunner(r.pool).Status(ctx, list)
}
func (r *Runner) Up(ctx context.Context, dir string) ([]int64, int64, error) {
	list, err := canonical(dir)
	if err != nil {
		return nil, 0, err
	}
	return migrations.NewRunner(r.pool).Up(ctx, list)
}
func (r *Runner) Baseline(ctx context.Context, dir string, version int64) error {
	list, err := canonical(dir)
	if err != nil {
		return err
	}
	return migrations.NewRunner(r.pool).Baseline(ctx, list, version)
}
func (r *Runner) AdoptLegacy(ctx context.Context, dir string) error {
	list, err := canonical(dir)
	if err != nil {
		return err
	}
	return migrations.NewRunner(r.pool).AdoptLegacy(ctx, list, nil)
}
func (r *Runner) Force(ctx context.Context, dir string, version int64) error {
	list, err := canonical(dir)
	if err != nil {
		return err
	}
	return migrations.NewRunner(r.pool).AdoptLegacy(ctx, list, &version)
}
func (r *Runner) DownOne(ctx context.Context, dir string) (int64, int64, error) {
	list, err := canonical(dir)
	if err != nil {
		return 0, 0, err
	}
	return migrations.NewRunner(r.pool).DownOne(ctx, list)
}
