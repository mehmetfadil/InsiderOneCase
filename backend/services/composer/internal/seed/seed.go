// Package seed fills composer with made-up users to try the product with.
package seed

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
)

// Run adds the demo users that are missing. It never changes an existing user,
// so running it again is safe.
func Run(ctx context.Context, db *pgxpool.Pool) error {
	if _, err := db.Exec(ctx, `INSERT INTO seed_run DEFAULT VALUES ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	var startedAt time.Time
	if err := db.QueryRow(ctx, `SELECT started_at FROM seed_run`).Scan(&startedAt); err != nil {
		return err
	}

	added := 0
	for i, user := range users(startedAt) {
		created, err := audience.StoreUser(ctx, db, user)
		if err != nil {
			return fmt.Errorf("storing user %d of %d: %w", i+1, userCount, err)
		}
		if created {
			added++
		}
	}
	slog.Info("seed complete", "users", userCount, "added", added)
	return nil
}
