package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"comnhalacanh-backend/internal/database"
	"comnhalacanh-backend/internal/migrate"
)

func main() {
	migrationsDir := flag.String("path", envOrDefault("MIGRATIONS_DIR", "migrations"), "Path to SQL migrations directory")
	dsnFlag := flag.String("dsn", "", "PostgreSQL connection string (prefer DATABASE_URL or POSTGRES_* env vars)")
	timeout := flag.Duration("timeout", 60*time.Second, "Operation timeout")
	confirmDestructive := flag.Bool("confirm-destructive", false, "Confirm down migration or manually repaired legacy history")
	flag.Parse()

	cmd := "up"
	args := flag.Args()
	if len(args) > 0 {
		cmd = strings.ToLower(strings.TrimSpace(args[0]))
		args = args[1:]
	}

	dsn := strings.TrimSpace(*dsnFlag)
	if dsn == "" {
		var err error
		dsn, _, err = database.ResolvePostgresDSN(os.Getenv)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Database configuration error: %s\n", database.SafeError(err))
			os.Exit(1)
		}
	}
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "Missing PostgreSQL configuration: set DATABASE_URL or POSTGRES_HOST/POSTGRES_USER/POSTGRES_PASSWORD/POSTGRES_DB.")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	pool, err := database.ConnectWithRetry(ctx, dsn, 5, time.Second, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Connect PostgreSQL failed: %s\n", database.SafeError(err))
		os.Exit(1)
	}
	defer pool.Close()

	runner := migrate.NewRunner(pool)

	switch cmd {
	case "up":
		applied, ver, err := runner.Up(ctx, *migrationsDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Migration up failed: %s\n", database.SafeError(err))
			os.Exit(1)
		}
		if len(applied) == 0 {
			fmt.Printf("Migrations up-to-date (current version: %d).\n", ver)
		} else {
			fmt.Printf("Applied migrations %v (current version: %d).\n", applied, ver)
		}

	case "version":
		ver, dirty, hasVersion, err := runner.Version(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Check migration version failed: %s\n", database.SafeError(err))
			os.Exit(1)
		}
		if !hasVersion {
			fmt.Println("No migration version recorded yet.")
			return
		}
		fmt.Printf("version=%d dirty=%t\n", ver, dirty)
		if dirty {
			os.Exit(2)
		}

	case "status":
		report, err := runner.Status(ctx, *migrationsDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Check migration status failed: %s\n", database.SafeError(err))
			os.Exit(1)
		}
		fmt.Printf("initialized=%t hasVersion=%t version=%d dirty=%t format=%s\n",
			report.Initialized, report.HasVersion, report.Version, report.Dirty, report.Format)
		for _, item := range report.Items {
			fmt.Printf("%06d_%s: %s\n", item.Version, item.Name, item.State)
		}
		if report.Dirty {
			os.Exit(2)
		}

	case "baseline":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "Usage: migrate baseline <version>")
			os.Exit(1)
		}
		ver, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || ver <= 0 {
			fmt.Fprintf(os.Stderr, "Invalid baseline version %q\n", args[0])
			os.Exit(1)
		}
		if err := runner.Baseline(ctx, *migrationsDir, ver); err != nil {
			fmt.Fprintf(os.Stderr, "Baseline failed: %s\n", database.SafeError(err))
			os.Exit(1)
		}
		fmt.Printf("Baseline OK: recorded version %d (dirty=false).\n", ver)

	case "adopt-legacy":
		if err := runner.AdoptLegacy(ctx, *migrationsDir); err != nil {
			fmt.Fprintf(os.Stderr, "Legacy adoption failed: %s\n", database.SafeError(err))
			os.Exit(1)
		}
		fmt.Println("Legacy history converted to checksum history; application data unchanged.")

	case "force":
		if !*confirmDestructive {
			fmt.Fprintln(os.Stderr, "Legacy repair requires -confirm-destructive; inspect and repair the schema first.")
			os.Exit(1)
		}
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "Usage: migrate force <version>")
			os.Exit(1)
		}
		ver, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || ver < 0 {
			fmt.Fprintf(os.Stderr, "Invalid force version %q\n", args[0])
			os.Exit(1)
		}
		if err := runner.Force(ctx, *migrationsDir, ver); err != nil {
			fmt.Fprintf(os.Stderr, "Force failed: %s\n", database.SafeError(err))
			os.Exit(1)
		}
		fmt.Printf("Legacy repair recorded at version %d; converted to checksum history.\n", ver)

	case "down":
		if !*confirmDestructive {
			fmt.Fprintln(os.Stderr, "Refusing destructive down migration without -confirm-destructive flag.")
			os.Exit(1)
		}
		if len(args) != 1 || args[0] != "1" {
			fmt.Fprintln(os.Stderr, "Usage: migrate -confirm-destructive down 1")
			os.Exit(1)
		}
		rolled, nextVer, err := runner.DownOne(ctx, *migrationsDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Migration down failed: %s\n", database.SafeError(err))
			os.Exit(1)
		}
		fmt.Printf("Rolled back version %d (current version: %d).\n", rolled, nextVer)

	default:
		fmt.Fprintf(os.Stderr, "Unknown migrate command %q. Supported: up, version, status, baseline 1, adopt-legacy, force <N>, down 1\n", cmd)
		os.Exit(1)
	}
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
