package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"comnhalacanh-backend/internal/catalog"
	"comnhalacanh-backend/internal/database"
)

func main() {
	filePath := flag.String("file", envOrDefault("SEED_FILE", "data/seed.json"), "Path to seed JSON dataset")
	dsnFlag := flag.String("dsn", "", "PostgreSQL connection string (prefer DATABASE_URL or POSTGRES_* env vars)")
	dryRun := flag.Bool("dry-run", false, "Validate dataset and verify idempotent in-memory upsert without writing to PostgreSQL")
	allowOverwrite := flag.Bool("allow-overwrite", false, "Allow upserting seed data even when IMPORT_PROTECT_EXISTING=true and catalog tables are non-empty")
	flag.Parse()

	ds, err := catalog.LoadDatasetFromFile(*filePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Dataset validation failed: %v\n", err)
		os.Exit(1)
	}

	if *dryRun {
		ctx := context.Background()
		mem, err := catalog.NewMemoryStore(ds)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Dry-run initial load failed: %v\n", err)
			os.Exit(1)
		}
		// Verify idempotency by running UpsertDataset a second time.
		if err := mem.UpsertDataset(ctx, ds); err != nil {
			fmt.Fprintf(os.Stderr, "Dry-run idempotency check failed: %v\n", err)
			os.Exit(1)
		}
		recipes, _ := mem.ListAllRecipes(ctx)
		if len(recipes) != len(ds.Recipes) {
			fmt.Fprintf(os.Stderr, "Dry-run idempotency mismatch: got %d recipes, want %d\n", len(recipes), len(ds.Recipes))
			os.Exit(1)
		}
		fmt.Printf("Dry-run OK: validated %d ingredients, %d recipes, %d collections (idempotent upsert verified).\n",
			len(ds.Ingredients), len(ds.Recipes), len(ds.Collections))
		return
	}

	dsn := strings.TrimSpace(*dsnFlag)
	if dsn == "" {
		dsn, _, err = database.ResolvePostgresDSN(os.Getenv)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Database configuration error: %s\n", database.SafeError(err))
			os.Exit(1)
		}
	}
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "Missing PostgreSQL DSN: set DATABASE_URL or POSTGRES_* env vars, pass -dsn, or use -dry-run.")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	pool, err := database.ConnectWithRetry(ctx, dsn, 5, time.Second, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Connect PostgreSQL failed: %s\n", database.SafeError(err))
		os.Exit(1)
	}
	defer pool.Close()

	store := catalog.NewPostgresStore(pool)

	if strings.EqualFold(strings.TrimSpace(os.Getenv("IMPORT_PROTECT_EXISTING")), "true") && !*allowOverwrite {
		ingCount, recCount, err := store.CountRecords(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Check existing catalog failed: %s\n", database.SafeError(err))
			os.Exit(1)
		}
		if ingCount > 0 || recCount > 0 {
			fmt.Fprintf(os.Stderr, "Refusing import: database already contains %d ingredients and %d recipes while IMPORT_PROTECT_EXISTING=true. Re-run with -allow-overwrite to update existing records.\n", ingCount, recCount)
			os.Exit(1)
		}
	}

	if err := store.UpsertDataset(ctx, ds); err != nil {
		fmt.Fprintf(os.Stderr, "Import failed: %s\n", database.SafeError(err))
		os.Exit(1)
	}

	fmt.Printf("Import OK: upserted %d ingredients, %d recipes, %d collections.\n",
		len(ds.Ingredients), len(ds.Recipes), len(ds.Collections))
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
