// Package outbox publishes events that were saved together with the data they
// describe, so a crash between the two cannot lose an event.
package outbox

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/metrics"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
)

const (
	batchSize    = 100
	batchTimeout = 10 * time.Second
	pollInterval = 500 * time.Millisecond
)

// Add saves an event in tx. It is published after tx commits.
func Add(ctx context.Context, tx pgx.Tx, routingKey string, event any) error {
	_, err := tx.Exec(ctx, `INSERT INTO outbox (routing_key, payload) VALUES ($1, $2)`, routingKey, event)
	return err
}

// AddAll saves many events in tx. They are published after tx commits.
func AddAll[T any](ctx context.Context, tx pgx.Tx, routingKey string, all iter.Seq[T]) (int64, error) {
	next, stop := iter.Pull(all)
	defer stop()
	return tx.CopyFrom(ctx, pgx.Identifier{"outbox"}, []string{"routing_key", "payload"},
		pgx.CopyFromFunc(func() ([]any, error) {
			event, ok := next()
			if !ok {
				return nil, nil
			}
			return []any{routingKey, event}, nil
		}))
}

// Publisher publishes the saved events with routingKey to exchange at least
// once and deletes those that the broker confirmed. Several can run in parallel,
// so the order of events is not guaranteed.
// Every routing key needs its own publisher, so events of one kind never wait
// for those of another.
func Publisher(db *pgxpool.Pool, exchange, routingKey string) rabbitmq.Worker {
	return func(ctx context.Context, ch *amqp.Channel) error {
		if err := events.DeclareExchange(ch, exchange); err != nil {
			return err
		}
		if err := ch.Confirm(false); err != nil {
			return err
		}
		returned := ch.NotifyReturn(make(chan amqp.Return, batchSize))
		closed := ch.NotifyClose(make(chan *amqp.Error, 1))
		for {
			published, err := publishBatch(ctx, db, ch, exchange, routingKey, returned)
			if err != nil {
				return err
			}
			if published == batchSize {
				continue
			}
			select {
			case <-ctx.Done():
				return nil
			case <-closed:
				return errors.New("channel closed")
			case <-time.After(pollInterval):
			}
		}
	}
}

// Backlog counts the saved events that are not published yet.
func Backlog(db *pgxpool.Pool) metrics.Metric {
	return metrics.NewQuery(db, "outbox_backlog", "Saved events that are not published yet, the same number in every replica.",
		`SELECT count(*) FROM outbox`)
}

type savedEvent struct {
	ID      int64
	Payload []byte
}

// publishBatch deletes the events that the broker confirmed. The row locks stay
// until then, so another instance does not publish the same events meanwhile.
// After a crash before the commit they are still there and are published again.
func publishBatch(ctx context.Context, db *pgxpool.Pool, ch *amqp.Channel, exchange, routingKey string, returned <-chan amqp.Return) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, batchTimeout)
	defer cancel()

	var total, published int
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Planned again for every batch: a plan kept from when the table was empty
		// would read all of a big campaign each time.
		rows, _ := tx.Query(ctx, `
			SELECT id, payload FROM outbox
			WHERE routing_key = $1
			ORDER BY id LIMIT $2
			FOR UPDATE SKIP LOCKED`, pgx.QueryExecModeCacheDescribe, routingKey, batchSize)
		batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[savedEvent])
		if err != nil || len(batch) == 0 {
			return err
		}
		ids, err := publish(ctx, ch, exchange, routingKey, batch, returned)
		if err != nil {
			return err
		}
		total, published = len(batch), len(ids)
		_, err = tx.Exec(ctx, `DELETE FROM outbox WHERE id = ANY($1)`, pgx.QueryExecModeCacheDescribe, ids)
		return err
	})
	if err == nil && published < total {
		err = fmt.Errorf("%d of %d events were rejected or have no queue yet", total-published, total)
	}
	return published, err
}

// publish returns the IDs of the events that reached a queue.
func publish(ctx context.Context, ch *amqp.Channel, exchange, routingKey string, batch []savedEvent, returned <-chan amqp.Return) ([]int64, error) {
	confirmations := make([]*amqp.DeferredConfirmation, len(batch))
	for i, event := range batch {
		var err error
		// Mandatory: without it the broker confirms, and drops, an event that no
		// queue is bound for, for example before the consumer has started once.
		confirmations[i], err = ch.PublishWithDeferredConfirm(exchange, routingKey, true, false, amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			MessageId:    strconv.FormatInt(event.ID, 10),
			Body:         event.Payload,
		})
		if err != nil {
			return nil, err
		}
	}

	acked := make([]bool, len(batch))
	for i, confirmation := range confirmations {
		var err error
		if acked[i], err = confirmation.WaitContext(ctx); err != nil {
			return nil, fmt.Errorf("waiting for confirmation: %w", err)
		}
	}
	// The broker returns an event before it confirms it, so all returns are here.
	unroutable := map[string]bool{}
	for len(returned) > 0 {
		unroutable[(<-returned).MessageId] = true
	}

	var ids []int64
	for i, event := range batch {
		if acked[i] && !unroutable[strconv.FormatInt(event.ID, 10)] {
			ids = append(ids, event.ID)
		}
	}
	return ids, nil
}
