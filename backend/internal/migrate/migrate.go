// Package migrate applies a service's versioned SQL migrations.
package migrate

import (
	"context"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// Up applies the migrations that the database does not have yet.
func Up(ctx context.Context, databaseURL string, migrations fs.FS) error {
	// A pool, because only pgxpool understands pool settings in the URL.
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()

	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations)
	if err != nil {
		return err
	}
	applied, err := provider.Up(ctx)
	if err != nil {
		return err
	}
	slog.Info("database is up to date", "applied", len(applied))
	return nil
}
