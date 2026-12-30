// Command delivery sends approved campaign messages to the provider.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/config"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/health"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/metrics"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/migrate"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/outbox"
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
	cfg, cfgErr := config.Load()
	providerURL, urlErr := config.Required("PROVIDER_URL")
	retryDelays, delaysErr := loadRetryDelays()
	if err := errors.Join(cfgErr, urlErr, delaysErr); err != nil {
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
	broker.Go("outbox publisher", outbox.Publisher(db, events.DeliveryExchange, events.MessageStatusKey))

	// Stops before broker is closed, also when the HTTP server fails.
	ctx, stop := context.WithCancel(ctx)
	sender := sending.New(db, providerURL, retryDelays)
	var running sync.WaitGroup
	running.Go(func() { sender.Run(ctx) })
	defer running.Wait()
	defer stop()

	mux := http.NewServeMux()
	health.RegisterLive(mux)
	health.RegisterReady(mux, map[string]health.Check{
		"postgres": db.Ping,
		"rabbitmq": broker.Ping,
	})
	metrics.Register(mux, append(sender.Metrics(), outbox.Backlog(db))...)
	return service.Serve(ctx, mux)
}

// loadRetryDelays reads the waits between the attempts for a message.
func loadRetryDelays() ([]time.Duration, error) {
	value := os.Getenv("RETRY_DELAYS")
	if value == "" {
		value = "1s,10s,1m,5m,10m"
	}
	var delays []time.Duration
	for part := range strings.SplitSeq(value, ",") {
		delay, err := time.ParseDuration(strings.TrimSpace(part))
		if err != nil || delay < 0 {
			return nil, errors.New("RETRY_DELAYS must be a list of durations such as 1s,10s,1m")
		}
		delays = append(delays, delay)
	}
	return delays, nil
}
