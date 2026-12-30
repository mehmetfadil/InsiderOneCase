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

const (
	applyTimeout = 5 * time.Second
	// batchSize is large because the first start brings the consents of all
	// seeded users at once, and a commit for each of them would take long.
	batchSize = 500
)

// Consumer applies consent events to the local copy. Any number of replicas can
// run one.
func Consumer(db *pgxpool.Pool) rabbitmq.Worker {
	return consumer.ConsumeBatches(Queue, batchSize, events.ParseConsentChanged, func(ctx context.Context, batch []events.ConsentChanged) error {
		return apply(ctx, db, batch)
	})
}

// apply stores the newest version of each consent in the batch, unless the local
// copy is already as new. It is one statement, so replicas that work in parallel
// cannot overwrite a newer version. Rows are locked in a fixed order, so that
// they cannot block each other forever either.
func apply(ctx context.Context, db *pgxpool.Pool, batch []events.ConsentChanged) error {
	ctx, cancel := context.WithTimeout(ctx, applyTimeout)
	defer cancel()
	_, err := db.Exec(ctx, `
		INSERT INTO consents (user_id, channel, granted, version)
		SELECT DISTINCT ON (user_id, channel) user_id, channel, granted, version
		FROM jsonb_to_recordset($1) AS e(user_id bigint, channel text, granted boolean, version bigint)
		ORDER BY user_id, channel, version DESC
		ON CONFLICT (user_id, channel) DO UPDATE
		SET granted = excluded.granted, version = excluded.version
		WHERE consents.version < excluded.version`, batch)
	return err
}
