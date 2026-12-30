// Package consumer reads composer's events from durable queues.
package consumer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
)

const prefetch = 20

// ErrMalformed marks an event that can never be processed.
var ErrMalformed = errors.New("malformed event")

// Queue receives the events of one routing key.
type Queue struct {
	Name string
	Key  string
}

// Dead is the queue that keeps the malformed events, for inspection.
func (q Queue) Dead() string { return q.Name + ".dead" }

// Consume passes every event to handle and acknowledges it only after handle
// succeeded. ErrMalformed moves the event to the dead letter queue. Any other
// error leaves it unacknowledged, so it is delivered again.
func Consume(q Queue, handle func(ctx context.Context, body []byte) error) rabbitmq.Worker {
	return func(ctx context.Context, ch *amqp.Channel) error {
		if err := q.Declare(ch); err != nil {
			return err
		}
		if err := ch.Qos(prefetch, 0, false); err != nil {
			return err
		}
		messages, err := ch.Consume(q.Name, "", false, false, false, false, nil)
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
				err := handle(ctx, message.Body)
				switch {
				case errors.Is(err, ErrMalformed):
					slog.Error("event moved to the dead letter queue",
						"queue", q.Dead(), "message_id", message.MessageId, "error", err)
					err = message.Reject(false)
				case err == nil:
					err = message.Ack(false)
				}
				if err != nil {
					return fmt.Errorf("queue %s: %w", q.Name, err)
				}
			}
		}
	}
}

// Declare creates the queue and its dead letter queue if they do not exist.
func (q Queue) Declare(ch *amqp.Channel) error {
	if err := events.DeclareExchange(ch, events.ComposerExchange); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(q.Dead(), true, false, false, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(q.Name, true, false, false, false, amqp.Table{
		"x-dead-letter-exchange":    "", // the default exchange routes by queue name
		"x-dead-letter-routing-key": q.Dead(),
	}); err != nil {
		return err
	}
	return ch.QueueBind(q.Name, q.Key, events.ComposerExchange, false, nil)
}
