// Package consumer reads the events of another service from durable queues.
package consumer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
)

const (
	prefetch = 20
	// batchWait is how long a batch that is not full waits for more events.
	batchWait = 50 * time.Millisecond
)

// Queue receives the events of one routing key.
type Queue struct {
	Name     string
	Exchange string
	Key      string
}

// Dead is the queue that keeps the malformed events, for inspection.
func (q Queue) Dead() string { return q.Name + ".dead" }

// Consume passes every event to handle, one at a time. See ConsumeBatches.
func Consume[T any](q Queue, parse func([]byte) (T, error), handle func(context.Context, T) error) rabbitmq.Worker {
	return ConsumeBatches(q, 1, parse, func(ctx context.Context, batch []T) error { return handle(ctx, batch[0]) })
}

// ConsumeBatches passes up to size events at once to handle and acknowledges
// them only after handle succeeded. An event that parse rejects can never be
// processed and moves to the dead letter queue. An error of handle leaves the
// events unacknowledged, so they are delivered again.
func ConsumeBatches[T any](q Queue, size int, parse func([]byte) (T, error), handle func(context.Context, []T) error) rabbitmq.Worker {
	return func(ctx context.Context, ch *amqp.Channel) error {
		if err := q.Declare(ch); err != nil {
			return err
		}
		if err := ch.Qos(max(prefetch, size), 0, false); err != nil {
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
			case first, ok := <-messages:
				if !ok {
					return errors.New("channel closed")
				}
				if err := process(ctx, q, collect(first, messages, size), parse, handle); err != nil {
					return fmt.Errorf("queue %s: %w", q.Name, err)
				}
			}
		}
	}
}

// collect adds the messages that arrive soon after the first one.
func collect(first amqp.Delivery, messages <-chan amqp.Delivery, size int) []amqp.Delivery {
	batch := []amqp.Delivery{first}
	timeout := time.After(batchWait)
	for len(batch) < size {
		select {
		case message, ok := <-messages:
			if !ok {
				return batch
			}
			batch = append(batch, message)
		case <-timeout:
			return batch
		}
	}
	return batch
}

func process[T any](ctx context.Context, q Queue, batch []amqp.Delivery, parse func([]byte) (T, error), handle func(context.Context, []T) error) error {
	var valid []T
	var last amqp.Delivery
	for _, message := range batch {
		event, err := parse(message.Body)
		if err != nil {
			slog.Error("event moved to the dead letter queue",
				"queue", q.Dead(), "message_id", message.MessageId, "error", err)
			if err := message.Reject(false); err != nil {
				return err
			}
			continue
		}
		valid, last = append(valid, event), message
	}
	if len(valid) == 0 {
		return nil
	}
	if err := handle(ctx, valid); err != nil {
		return err
	}
	return last.Ack(true) // and all before it
}

// Declare creates the queue and its dead letter queue if they do not exist.
func (q Queue) Declare(ch *amqp.Channel) error {
	if err := events.DeclareExchange(ch, q.Exchange); err != nil {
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
	return ch.QueueBind(q.Name, q.Key, q.Exchange, false, nil)
}
