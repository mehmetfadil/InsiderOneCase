// Package consent keeps delivery's local copy of the consents up to date.
package consent

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/consumer"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
)

// Queue holds only consent events, so they never wait behind campaign messages.
var Queue = consumer.Queue{Name: "delivery.consents", Exchange: events.ComposerExchange, Key: events.ConsentChangedKey}

const applyTimeout = 5 * time.Second

// Consumer applies consent events to the local copy.
func Consumer(db *pgxpool.Pool) rabbitmq.Worker {
	return consumer.Consume(Queue, events.ParseConsentChanged, func(ctx context.Context, event events.ConsentChanged) error {
		return apply(ctx, db, event)
	})
}

// apply stores the consent unless the local copy is already as new. It is one
// statement, so replicas that work in parallel cannot overwrite a newer version.
func apply(ctx context.Context, db *pgxpool.Pool, e events.ConsentChanged) error {
	ctx, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
	_, err := db.Exec(ctx, `
		INSERT INTO consents (user_id, channel, granted, version)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, channel) DO UPDATE
		SET granted = excluded.granted, version = excluded.version
		WHERE consents.version < excluded.version`, e.UserID, e.Channel, e.Granted, e.Version)
	return err
}
