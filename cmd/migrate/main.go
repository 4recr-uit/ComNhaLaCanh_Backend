package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"comnhalacanh-backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		// Never print the DSN or driver errors containing connection credentials.
		fmt.Fprintln(os.Stderr, "Migration failed:", err)
		os.Exit(1)
	}
}

func run() error {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("invalid database configuration")
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("cannot connect to database")
	}
	list, err := migrations.Embedded()
	if err != nil {
		return err
	}
	if err := migrations.Apply(ctx, pool, list); err != nil {
		return err
	}
	fmt.Printf("Database is current (%d embedded migrations).\n", len(list))
	return nil
}
