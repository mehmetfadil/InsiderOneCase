// Command composer turns a campaign brief into an approved campaign.
package main

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/config"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/health"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/metrics"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/migrate"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/outbox"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/service"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/seed"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/migrations"
)

func main() {
	service.Main("composer", service.Commands{"": run, "migrate": migrateDatabase, "seed": seedDatabase})
}

func migrateDatabase(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	return migrate.Up(ctx, cfg.DatabaseURL, migrations.FS)
}

func seedDatabase(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	return seed.Run(ctx, db)
}

func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// The pool connects on demand, so a missing database does not stop the service.
	// It is not closed at the end: that can wait 15 seconds for a database that
	// does not answer, and the connections end with the process anyway.
	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}

	broker, err := rabbitmq.Connect(cfg.RabbitMQURL)
	if err != nil {
		return err
	}
	defer broker.Close()
	broker.Go("outbox publisher", outbox.Publisher(db, events.ComposerExchange))

	mux := http.NewServeMux()
	health.RegisterLive(mux)
	health.RegisterReady(mux, map[string]health.Check{
		"postgres": db.Ping,
		"rabbitmq": broker.Ping,
	})
	metrics.Register(mux, outbox.Backlog(db))
	audience.Register(mux, db)
	return service.Serve(ctx, mux)
}
