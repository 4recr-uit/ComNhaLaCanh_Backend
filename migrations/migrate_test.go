package migrations

import (
	"context"
	"strings"
	"testing"

	"comnhalacanh-backend/internal/testdb"
)

func TestEmbeddedMigrationValidation(t *testing.T) {
	list, err := Embedded()
	if err != nil || len(list) != 7 {
		t.Fatalf("embedded scripts: %v, count %d", err, len(list))
	}
	if list[5].Version != 6 || list[5].Name != "000006_notebook_sync.up.sql" {
		t.Fatalf("expected notebook_sync at version 6, got %+v", list[5])
	}
	if list[6].Version != 7 || list[6].Name != "000007_recipe_search_indexes.up.sql" {
		t.Fatalf("expected recipe_search_indexes at version 7, got %+v", list[6])
	}
	if err := validate(list); err != nil {
		t.Fatal(err)
	}
	if err := validate([]Migration{list[0], list[0]}); err == nil {
		t.Fatal("duplicate version accepted")
	}
	if _, err := transactionBody("CREATE TABLE broken(id INT)"); err == nil {
		t.Fatal("missing transaction wrapper accepted")
	}
}

func TestPostgresFreshExistingIdempotencyAndChecksum(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "fresh"
		if existing {
			name = "existing_docker_schema"
		}
		t.Run(name, func(t *testing.T) {
			pool := testdb.New(t)
			ctx := context.Background()
			list, _ := Embedded()
			if existing {
				if _, err := pool.Exec(ctx, list[0].SQL); err != nil {
					t.Fatal(err)
				}
				if _, err := pool.Exec(ctx, `INSERT INTO ingredients(id,name,search_name,state,state_label,category,default_unit) VALUES('preserved','Preserved','preserved','raw','Raw','test','g')`); err != nil {
					t.Fatal(err)
				}
			}
			if err := Apply(ctx, pool, list); err != nil {
				t.Fatal(err)
			}
			windows := append([]Migration(nil), list...)
			for i := range windows {
				windows[i].SQL = strings.ReplaceAll(strings.ReplaceAll(windows[i].SQL, "\r\n", "\n"), "\n", "\r\n")
			}
			if err := Apply(ctx, pool, windows); err != nil {
				t.Fatal("idempotency across line endings: ", err)
			}
			var count int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&count); err != nil || count != len(list) {
				t.Fatalf("migration history count %d: %v", count, err)
			}
			if existing {
				if err := pool.QueryRow(ctx, `SELECT count(*) FROM ingredients WHERE id='preserved'`).Scan(&count); err != nil || count != 1 {
					t.Fatal("catalog data was lost")
				}
			}
			changed := append([]Migration(nil), list...)
			changed[1].SQL = strings.Replace(changed[1].SQL, "BEGIN;", "BEGIN;\n-- changed", 1)
			if err := Apply(ctx, pool, changed); err == nil {
				t.Fatal("modified applied migration accepted")
			}
			if err := Apply(ctx, pool, list[:1]); err == nil {
				t.Fatal("older binary accepted newer database")
			}
		})
	}
}

func TestPostgresMigrationRollback(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	list, _ := Embedded()
	if err := Apply(ctx, pool, list[:1]); err != nil {
		t.Fatal(err)
	}
	bad := append([]Migration(nil), list[:1]...)
	bad = append(bad, Migration{Version: 2, Name: "broken", SQL: "BEGIN; CREATE TABLE must_rollback(id INT); SELECT missing_column; COMMIT;"})
	if err := Apply(ctx, pool, bad); err == nil {
		t.Fatal("invalid migration passed")
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('must_rollback') IS NOT NULL`).Scan(&exists); err != nil || exists {
		t.Fatal("DDL was not rolled back")
	}
	if err := Apply(ctx, pool, list); err != nil {
		t.Fatal("clean retry failed: ", err)
	}
}
