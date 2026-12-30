package outbox_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/outbox"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/migrations"
)

const (
	key         = "test.event"
	unpublished = `SELECT count(*) FROM outbox WHERE published_at IS NULL`
)

func save(t *testing.T, db *pgxpool.Pool, routingKey string, n int) {
	t.Helper()
	err := pgx.BeginFunc(context.Background(), db, func(tx pgx.Tx) error {
		for i := range n {
			if err := outbox.Add(context.Background(), tx, routingKey, map[string]int{"n": i}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func startPublisher(t *testing.T, db *pgxpool.Pool, rabbitMQURL string) {
	t.Helper()
	broker, err := rabbitmq.Connect(rabbitMQURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(broker.Close)
	broker.Go("publisher", outbox.Publisher(db, events.ComposerExchange))
}

func subscribe(t *testing.T, rabbitMQURL, routingKey string) <-chan amqp.Delivery {
	t.Helper()
	ch := testenv.Channel(t, rabbitMQURL)
	if err := events.DeclareExchange(ch, events.ComposerExchange); err != nil {
		t.Fatal(err)
	}
	queue, err := ch.QueueDeclare("", false, true, true, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.QueueBind(queue.Name, routingKey, events.ComposerExchange, false, nil); err != nil {
		t.Fatal(err)
	}
	messages, err := ch.Consume(queue.Name, "", true, true, false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	return messages
}

func receive(t *testing.T, messages <-chan amqp.Delivery) amqp.Delivery {
	t.Helper()
	select {
	case message := <-messages:
		return message
	case <-time.After(15 * time.Second):
		t.Fatal("no message arrived")
		return amqp.Delivery{}
	}
}

// The state after a crash between commit and publish: the event is saved and
// no publisher has run yet.
func TestEventSavedBeforeACrashIsPublishedLater(t *testing.T) {
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	messages := subscribe(t, rabbitMQURL, key)
	save(t, db, key, 1)

	startPublisher(t, db, rabbitMQURL)
	if message := receive(t, messages); message.DeliveryMode != amqp.Persistent {
		t.Error("the message is not persistent")
	}
	testenv.Eventually(t, "event marked as published", func() bool { return testenv.Count(t, db, unpublished) == 0 })
}

// The state after a crash between publish and mark: the event reached the
// broker, but the database still says that it did not.
func TestCrashBeforeMarkingOnlyRepeatsTheEvent(t *testing.T) {
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	messages := subscribe(t, rabbitMQURL, key)
	startPublisher(t, db, rabbitMQURL)
	save(t, db, key, 1)
	first := receive(t, messages)
	testenv.Eventually(t, "event marked as published", func() bool { return testenv.Count(t, db, unpublished) == 0 })

	if _, err := db.Exec(context.Background(), `UPDATE outbox SET published_at = NULL`); err != nil {
		t.Fatal(err)
	}
	second := receive(t, messages)
	if string(first.Body) != string(second.Body) || first.MessageId != second.MessageId {
		t.Errorf("repeated event differs: %s and %s", first.Body, second.Body)
	}
}

func TestEventWaitsUntilAQueueExists(t *testing.T) {
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	messages := subscribe(t, rabbitMQURL, "with.queue")
	save(t, db, "without.queue", 1)
	save(t, db, "with.queue", 1)
	startPublisher(t, db, rabbitMQURL)

	// Both are in the same batch, so once one is marked the other was tried too.
	receive(t, messages)
	testenv.Eventually(t, "routable event marked", func() bool { return testenv.Count(t, db, unpublished) <= 1 })
	if n := testenv.Count(t, db, unpublished); n != 1 {
		t.Fatal("an event that no queue received was marked as published")
	}

	receive(t, subscribe(t, rabbitMQURL, "without.queue"))
}

func TestEventRejectedByAFullQueueIsPublishedLater(t *testing.T) {
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	ch := testenv.Channel(t, rabbitMQURL)
	if err := events.DeclareExchange(ch, events.ComposerExchange); err != nil {
		t.Fatal(err)
	}
	queue, err := ch.QueueDeclare("", false, true, true, false, amqp.Table{
		"x-max-length": 1,
		"x-overflow":   "reject-publish",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.QueueBind(queue.Name, key, events.ComposerExchange, false, nil); err != nil {
		t.Fatal(err)
	}
	save(t, db, key, 2)
	startPublisher(t, db, rabbitMQURL)

	// Both are in the same batch, so they are marked, or not, at the same time.
	testenv.Eventually(t, "first event marked", func() bool { return testenv.Count(t, db, unpublished) <= 1 })
	if n := testenv.Count(t, db, unpublished); n != 1 {
		t.Fatal("an event that the broker rejected was marked as published")
	}

	if _, err := ch.QueuePurge(queue.Name, false); err != nil {
		t.Fatal(err)
	}
	testenv.Eventually(t, "rejected event published", func() bool { return testenv.Count(t, db, unpublished) == 0 })
}

func TestTwoPublishersDoNotRepeatEvents(t *testing.T) {
	const total = 1000
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	messages := subscribe(t, rabbitMQURL, key)
	save(t, db, key, total)
	startPublisher(t, db, rabbitMQURL)
	startPublisher(t, db, rabbitMQURL)

	seen := map[string]bool{}
	for range total {
		id := receive(t, messages).MessageId
		if seen[id] {
			t.Fatalf("event %s was published twice", id)
		}
		seen[id] = true
	}
	testenv.Eventually(t, "events marked as published", func() bool { return testenv.Count(t, db, unpublished) == 0 })
	if len(messages) > 0 {
		t.Error("more messages than events")
	}
}

func TestRolledBackEventIsNotSaved(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	failure := errors.New("failure")
	err := pgx.BeginFunc(context.Background(), db, func(tx pgx.Tx) error {
		if err := outbox.Add(context.Background(), tx, key, map[string]int{"n": 1}); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if n := testenv.Count(t, db, `SELECT count(*) FROM outbox`); n != 0 {
		t.Errorf("%d events saved, want 0", n)
	}
}
