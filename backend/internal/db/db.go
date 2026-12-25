// Package db opens the PostgreSQL pool and applies embedded SQL migrations.
package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

//go:embed seed/demo.sql
var demoSeed string

//go:embed seed/demo_inventory.sql
var demoInventorySeed string

// Connect waits for the database to become available (docker compose start order) and returns a pool.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	var lastErr error
	for attempt := 0; attempt < 30; attempt++ {
		pool, err := pgxpool.New(ctx, url)
		if err == nil {
			if err = pool.Ping(ctx); err == nil {
				return pool, nil
			}
			pool.Close()
		}
		lastErr = err
		slog.Info("waiting for database", "attempt", attempt+1, "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return nil, fmt.Errorf("database unavailable: %w", lastErr)
}

// Migrate applies migrations/*.sql in lexical order, each in its own transaction, once.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, name).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		sql, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		slog.Info("migration applied", "file", name)
	}
	return nil
}

// SeedDemo loads a demo house, premises, accounts and staff if the database has no houses yet.
func SeedDemo(ctx context.Context, pool *pgxpool.Pool) error {
	// Each part loads once, when its table is still empty (so new demo parts reach existing databases).
	parts := []struct{ name, check, sql string }{
		{"registry", `SELECT count(*) FROM houses`, demoSeed},
		{"inventory", `SELECT count(*) FROM materials`, demoInventorySeed},
	}
	for _, p := range parts {
		var n int
		if err := pool.QueryRow(ctx, p.check).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if _, err := pool.Exec(ctx, p.sql); err != nil {
			return fmt.Errorf("demo seed %s: %w", p.name, err)
		}
		slog.Info("demo data loaded", "part", p.name)
	}
	return nil
}
