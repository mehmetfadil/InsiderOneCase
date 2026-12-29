// Package consent keeps delivery's local copy of the consents up to date.
package consent

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
)

const (
	// Queue holds only consent events, so they never wait behind campaign messages.
	Queue = "delivery.consents"
	// DeadQueue keeps the messages that cannot be processed, for inspection.
	DeadQueue = "delivery.consents.dead"

	prefetch     = 20
	applyTimeout = 5 * time.Second
)

// Consumer applies consent events to the local copy.
func Consumer(db *pgxpool.Pool) rabbitmq.Worker {
	return func(ctx context.Context, ch *amqp.Channel) error {
		messages, err := subscribe(ch)
		if err != nil {
			return err
		}
		for {
			select {
			case <-ctx.Done():
				return nil
			case message, ok := <-messages:
				if !ok {
					return errors.New("channel closed")
				}
				if err := handle(ctx, db, message); err != nil {
					return err
				}
			}
		}
	}
}

func subscribe(ch *amqp.Channel) (<-chan amqp.Delivery, error) {
	if err := events.DeclareComposerExchange(ch); err != nil {
		return nil, err
	}
	if _, err := ch.QueueDeclare(DeadQueue, true, false, false, false, nil); err != nil {
		return nil, err
	}
	if _, err := ch.QueueDeclare(Queue, true, false, false, false, amqp.Table{
		"x-dead-letter-exchange":    "", // the default exchange routes by queue name
		"x-dead-letter-routing-key": DeadQueue,
	}); err != nil {
		return nil, err
	}
	if err := ch.QueueBind(Queue, events.ConsentChangedKey, events.ComposerExchange, false, nil); err != nil {
		return nil, err
	}
	if err := ch.Qos(prefetch, 0, false); err != nil {
		return nil, err
	}
	return ch.Consume(Queue, "", false, false, false, false, nil)
}

// handle acknowledges a message only after its change is committed. An error
// leaves it unacknowledged, so it is delivered again.
func handle(ctx context.Context, db *pgxpool.Pool, message amqp.Delivery) error {
	event, err := events.ParseConsentChanged(message.Body)
	if err != nil {
		slog.Error("malformed consent event moved to the dead letter queue",
			"queue", DeadQueue, "message_id", message.MessageId, "error", err)
		return message.Reject(false)
	}
	if err := apply(ctx, db, event); err != nil {
		return err
	}
	return message.Ack(false)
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
