package migrate_test

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"comnhalacanh-backend/internal/migrate"
	"comnhalacanh-backend/internal/testdb"
	"comnhalacanh-backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

var migrationDir = filepath.Join("..", "..", "migrations")

func execSQL(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql); err != nil {
		t.Fatal(err)
	}
}
func count(t *testing.T, pool *pgxpool.Pool, sql string, want int) {
	t.Helper()
	var got int
	if err := pool.QueryRow(context.Background(), sql).Scan(&got); err != nil || got != want {
		t.Fatalf("got %d want %d: %v", got, want, err)
	}
}

func TestCLIAdapterAndEmbeddedUseSameHistory(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	list, err := migrations.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 2 {
		t.Fatalf("expected at least 2 migrations, got %d", len(list))
	}
	if list[5].Version != 6 || list[5].Name != "000006_notebook_sync.up.sql" {
		t.Fatalf("expected 000006_notebook_sync at index 5, got %+v", list[5])
	}
	if list[6].Version != 7 || list[6].Name != "000007_recipe_search_indexes.up.sql" {
		t.Fatalf("expected 000007_recipe_search_indexes at index 6, got %+v", list[6])
	}
	latest := list[len(list)-1].Version
	prev := list[len(list)-2].Version

	if err := migrations.Apply(ctx, pool, list); err != nil {
		t.Fatal(err)
	}
	r := migrate.NewRunner(pool)
	applied, version, err := r.Up(ctx, migrationDir)
	if err != nil || version != latest || len(applied) != 0 {
		t.Fatalf("reapply: %v %d (want %d) %v", applied, version, latest, err)
	}
	status, err := r.Status(ctx, migrationDir)
	if err != nil || status.Format != "checksum" || len(status.Items) != len(list) {
		t.Fatalf("status: %+v (want %d items) %v", status, len(list), err)
	}
	rolled, version, err := r.DownOne(ctx, migrationDir)
	if err != nil || rolled != latest || version != prev {
		t.Fatalf("down: %d %d (want rolled=%d version=%d) %v", rolled, version, latest, prev, err)
	}
	if err := migrations.Apply(ctx, pool, list); err != nil {
		t.Fatal("embedded retry after CLI down: ", err)
	}
	if err := r.Force(ctx, migrationDir, 1); err == nil {
		t.Fatal("force overwrote checksum history")
	}
	execSQL(t, pool, `UPDATE schema_migrations SET checksum='changed' WHERE version=2`)
	if _, err := r.Status(ctx, migrationDir); err == nil {
		t.Fatal("status ignored checksum mismatch")
	}
	if _, _, err := r.DownOne(ctx, migrationDir); err == nil {
		t.Fatal("down ignored checksum mismatch")
	}
}

func TestLegacyAdoptionPreservesData(t *testing.T) {
	for _, version := range []int{1, 2} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			ctx := context.Background()
			pool := testdb.New(t)
			list, _ := migrations.Embedded()
			for _, m := range list[:version] {
				execSQL(t, pool, m.SQL)
			}
			execSQL(t, pool, `INSERT INTO ingredients(id,name,search_name,state,state_label,category,default_unit) VALUES('preserved','Preserved','preserved','raw','Raw','test','g')`)
			if version == 2 {
				execSQL(t, pool, `INSERT INTO users(id,email,email_normalized,display_name,email_verified_at) VALUES('c6a960bd-3c6e-4a93-9001-b9c056d57829','An@example.com','an@example.com','An',NOW())`)
			}
			execSQL(t, pool, `CREATE TABLE schema_migrations(version BIGINT PRIMARY KEY,dirty BOOLEAN NOT NULL)`)
			if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations VALUES($1,false)`, version); err != nil {
				t.Fatal(err)
			}
			r := migrate.NewRunner(pool)
			s, err := r.Status(ctx, migrationDir)
			if err != nil || s.Format != "legacy" || s.Dirty {
				t.Fatalf("legacy status: %+v %v", s, err)
			}
			if _, _, err := r.Up(ctx, migrationDir); err == nil || !strings.Contains(err.Error(), "adopt-legacy") {
				t.Fatal("legacy silently adopted: ", err)
			}
			if err := r.AdoptLegacy(ctx, migrationDir); err != nil {
				t.Fatal(err)
			}
			if _, _, err := r.Up(ctx, migrationDir); err != nil {
				t.Fatal(err)
			}
			if err := migrations.Apply(ctx, pool, list); err != nil {
				t.Fatal(err)
			}
			count(t, pool, `SELECT count(*) FROM ingredients WHERE id='preserved'`, 1)
			if version == 2 {
				count(t, pool, `SELECT count(*) FROM users WHERE email='An@example.com' AND display_name='An'`, 1)
			}
			count(t, pool, `SELECT count(*) FROM schema_migrations`, len(list))
		})
	}
}

func TestLegacyDirtyRequiresExplicitRepairAndRejectsPartialSchema(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	list, _ := migrations.Embedded()
	execSQL(t, pool, list[0].SQL)
	execSQL(t, pool, `CREATE TABLE schema_migrations(version BIGINT PRIMARY KEY,dirty BOOLEAN NOT NULL); INSERT INTO schema_migrations VALUES(2,true)`)
	r := migrate.NewRunner(pool)
	if err := r.AdoptLegacy(ctx, migrationDir); err == nil {
		t.Fatal("adopted dirty database")
	}
	if err := r.Force(ctx, migrationDir, 2); err == nil {
		t.Fatal("accepted absent auth tables")
	}
	count(t, pool, `SELECT count(*) FROM schema_migrations WHERE version=2 AND dirty`, 1)
	execSQL(t, pool, `CREATE TABLE users(id INT)`)
	if err := r.Force(ctx, migrationDir, 1); err == nil {
		t.Fatal("accepted partial auth migration")
	}
	execSQL(t, pool, `DROP TABLE users`)
	if err := r.Force(ctx, migrationDir, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Up(ctx, migrationDir); err != nil {
		t.Fatal(err)
	}
}

func TestBaselineAndUnknownLegacyVersion(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	r := migrate.NewRunner(pool)
	list, _ := migrations.Embedded()
	if err := r.Baseline(ctx, migrationDir, 1); err == nil {
		t.Fatal("baseline accepted missing catalog")
	}
	execSQL(t, pool, list[0].SQL)
	if err := r.Baseline(ctx, migrationDir, 2); err == nil {
		t.Fatal("baseline accepted unverified auth version")
	}
	if err := r.Baseline(ctx, migrationDir, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Up(ctx, migrationDir); err != nil {
		t.Fatal(err)
	}
	execSQL(t, pool, `DROP TABLE schema_migrations; CREATE TABLE schema_migrations(version BIGINT PRIMARY KEY,dirty BOOLEAN NOT NULL); INSERT INTO schema_migrations VALUES(99,false)`)
	if err := r.AdoptLegacy(ctx, migrationDir); err == nil {
		t.Fatal("adopted unknown version")
	}
	count(t, pool, `SELECT count(*) FROM schema_migrations WHERE version=99`, 1)
}

func TestConcurrentCLIAndEmbeddedMigration(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	list, _ := migrations.Embedded()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() { defer wg.Done(); errs <- migrations.Apply(ctx, pool, list) }()
	go func() { defer wg.Done(); _, _, err := migrate.NewRunner(pool).Up(ctx, migrationDir); errs <- err }()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	count(t, pool, `SELECT count(*) FROM schema_migrations`, len(list))
}
