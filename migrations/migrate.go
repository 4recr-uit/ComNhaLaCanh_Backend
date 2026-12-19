// Package migrations embeds and applies forward migrations, including upgrading
// databases initialized by the original Docker entrypoint script.
package migrations

import (
	"context"
	"embed"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed *.up.sql *.down.sql
var scripts embed.FS

type Migration struct {
	Version int64
	Name    string
	SQL     string
	DownSQL string
}

func Embedded() ([]Migration, error) {
	entries, err := scripts.ReadDir(".")
	if err != nil {
		return nil, err
	}
	var result []Migration
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		version, err := strconv.ParseInt(strings.SplitN(name, "_", 2)[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid migration filename %s", name)
		}
		body, err := scripts.ReadFile(name)
		if err != nil {
			return nil, err
		}
		down, err := scripts.ReadFile(strings.TrimSuffix(name, ".up.sql") + ".down.sql")
		if err != nil {
			return nil, err
		}
		result = append(result, Migration{Version: version, Name: name, SQL: string(body), DownSQL: string(down)})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Version < result[j].Version })
	return result, nil
}

// Apply runs all pending migrations atomically under a database advisory lock.
// Applied scripts are immutable: a changed checksum is an error, never a replay.
func Apply(ctx context.Context, pool *pgxpool.Pool, list []Migration) error {
	_, _, err := NewRunner(pool).Up(ctx, list)
	return err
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
