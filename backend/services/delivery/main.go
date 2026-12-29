// Command delivery sends approved campaign messages to the provider.
package main

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/config"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/health"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/migrate"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/service"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/delivery/internal/consent"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/delivery/internal/sending"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/delivery/migrations"
)

func main() {
	service.Main("delivery", service.Commands{"": run, "migrate": migrateDatabase})
}

func migrateDatabase(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	return migrate.Up(ctx, cfg.DatabaseURL, migrations.FS)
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
	broker.Go("consent consumer", consent.Consumer(db))
	broker.Go("message consumer", sending.Consumer(db))

	mux := http.NewServeMux()
	health.RegisterLive(mux)
	health.RegisterReady(mux, map[string]health.Check{
		"postgres": db.Ping,
		"rabbitmq": broker.Ping,
	})
	return service.Serve(ctx, mux)
}
