// Command composer turns a campaign brief into an approved campaign.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/config"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/health"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/localonly"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/metrics"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/migrate"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/outbox"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/service"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/campaign"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/eval"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/llm"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/seed"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/migrations"
)

func main() {
	service.Main("composer", service.Commands{"": run, "migrate": migrateDatabase, "seed": seedDatabase, "eval": runEval})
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

const defaultModel = "claude-sonnet-5-6"

// claude returns a client for the Claude API, or nil if there is no key.
func claude() *llm.Claude {
	key := strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
	if key == "" {
		return nil
	}
	model := strings.TrimSpace(os.Getenv("ANTHROPIC_MODEL"))
	if model == "" {
		model = defaultModel
	}
	return llm.NewClaude(key, model)
}

// runEval tries the eval set with the real Claude API, which costs money.
func runEval(ctx context.Context) error {
	client := claude()
	if client == nil {
		return errors.New("the eval needs ANTHROPIC_API_KEY")
	}
	if failed := eval.Run(ctx, client, os.Stdout); failed > 0 {
		return fmt.Errorf("%d cases failed", failed)
	}
	return nil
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
	broker.Go("consent publisher", outbox.Publisher(db, events.ComposerExchange, events.ConsentChangedKey))
	broker.Go("message publisher", outbox.Publisher(db, events.ComposerExchange, events.MessageApprovedKey))

	// The mock is used only without a key, never when the API fails.
	var client llm.Client = llm.Mock{WordDelay: 20 * time.Millisecond}
	mockAI := true
	if real := claude(); real != nil {
		client, mockAI = real, false
	}
	slog.Info("AI client selected", "mock", mockAI)
	hub := &campaign.Hub{}
	var background sync.WaitGroup
	background.Go(func() { hub.Run(ctx, db) })
	background.Go(func() { campaign.NewWorker(db, client, campaign.DefaultTiming).Run(ctx) })

	ready := map[string]health.Check{"postgres": db.Ping, "rabbitmq": broker.Ping}
	if err := service.Serve(ctx, routes(db, ready, hub, mockAI)); err != nil {
		return err
	}
	background.Wait() // gives unfinished drafts back
	return nil
}

func routes(db *pgxpool.Pool, ready map[string]health.Check, hub *campaign.Hub, mockAI bool) http.Handler {
	mux := http.NewServeMux()
	health.RegisterLive(mux)
	health.RegisterReady(mux, ready)
	metrics.Register(mux, outbox.Backlog(db))
	// Only the API is for browsers. Containers reach the rest by service name.
	api := http.NewServeMux()
	audience.Register(api, db)
	campaign.Register(api, db, hub, mockAI)
	mux.Handle("/api/", localonly.Handler(api))
	return mux
}
