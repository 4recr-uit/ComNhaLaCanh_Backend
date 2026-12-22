package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMigrations_RepoMigrations(t *testing.T) {
	migrations, err := LoadMigrations(filepath.Join("..", "..", "migrations"))
	if err != nil {
		t.Fatalf("LoadMigrations: %v", err)
	}
	if len(migrations) != 7 {
		t.Fatalf("expected catalog, auth, notebook sync, and search index migrations, got %d", len(migrations))
	}
	if migrations[5].Version != 6 || migrations[5].Name != "notebook_sync" || !strings.Contains(migrations[5].UpSQL, "CREATE TABLE notebook_operations") {
		t.Fatal("notebook sync migration missing")
	}
	if migrations[6].Version != 7 || migrations[6].Name != "recipe_search_indexes" || !strings.Contains(migrations[6].UpSQL, "idx_recipes_editorial_id") {
		t.Fatal("recipe search indexes migration missing at version 7")
	}
	if migrations[4].Version != 5 || migrations[4].Name != "password_reset" || !strings.Contains(migrations[4].UpSQL, "CREATE TABLE password_reset_tokens") {
		t.Fatal("password reset migration missing")
	}
	m := migrations[0]
	if migrations[1].Version != 2 || migrations[1].Name != "email_auth" || !strings.Contains(migrations[1].UpSQL, "CREATE TABLE users") {
		t.Fatal("email auth migration missing")
	}
	if m.Version != 1 || m.Name != "init_schema" {
		t.Fatalf("unexpected migration metadata: %+v", m)
	}
	if !strings.Contains(m.UpSQL, "CREATE TABLE IF NOT EXISTS ingredients") {
		t.Fatalf("unexpected UpSQL contents")
	}
	if !strings.Contains(m.DownSQL, "DROP TABLE IF EXISTS ingredients") {
		t.Fatalf("unexpected DownSQL contents")
	}
}

func TestLoadMigrations_ValidationErrors(t *testing.T) {
	t.Run("empty dir", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := LoadMigrations(dir); err == nil {
			t.Fatal("expected error for empty migrations dir")
		}
	})

	t.Run("missing up file", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "000001_init.down.sql"), []byte("DROP TABLE foo;"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadMigrations(dir); err == nil {
			t.Fatal("expected error when .up.sql is missing")
		}
	})

	t.Run("duplicate version up file", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "000001_a.up.sql"), []byte("SELECT 1;"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "000001_b.up.sql"), []byte("SELECT 2;"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadMigrations(dir); err == nil {
			t.Fatal("expected error for duplicate version")
		}
	})
}
