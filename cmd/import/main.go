package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"comnhalacanh-backend/internal/catalog"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	filePath := flag.String("file", "data/seed.json", "Path to seed JSON dataset")
	dsn := flag.String("dsn", strings.TrimSpace(os.Getenv("DATABASE_URL")), "PostgreSQL connection string (defaults to DATABASE_URL)")
	dryRun := flag.Bool("dry-run", false, "Validate dataset and verify idempotent in-memory upsert without writing to PostgreSQL")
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

	if *dsn == "" {
		fmt.Fprintln(os.Stderr, "Missing PostgreSQL DSN: set DATABASE_URL or pass -dsn, or use -dry-run.")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, *dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Connect PostgreSQL failed: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	store := catalog.NewPostgresStore(pool)
	if err := store.UpsertDataset(ctx, ds); err != nil {
		fmt.Fprintf(os.Stderr, "Import failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Import OK: upserted %d ingredients, %d recipes, %d collections.\n",
		len(ds.Ingredients), len(ds.Recipes), len(ds.Collections))
}
