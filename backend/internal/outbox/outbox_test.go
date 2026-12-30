package outbox_test

import (
	"context"
	"errors"
	"slices"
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
	key   = "test.event"
	saved = `SELECT count(*) FROM outbox`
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
	broker.Go("publisher", outbox.Publisher(db, events.ComposerExchange, key))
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
	testenv.Eventually(t, "event deleted", func() bool { return testenv.Count(t, db, saved) == 0 })
}

// A failure between the confirmation and the end of the transaction must keep the
// event, like a crash there. It may only be published again.
func TestFailureAfterTheConfirmationOnlyRepeatsTheEvent(t *testing.T) {
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	messages := subscribe(t, rabbitMQURL, key)
	execute := func(sql string) {
		t.Helper()
		if _, err := db.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	// Runs at the commit, when the event is already published and deleted.
	execute(`CREATE FUNCTION fail() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE ''crash''; END'`)
	execute(`CREATE CONSTRAINT TRIGGER crash AFTER DELETE ON outbox DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION fail()`)
	save(t, db, key, 1)
	startPublisher(t, db, rabbitMQURL)
	first := receive(t, messages)
	second := receive(t, messages)
	if string(first.Body) != string(second.Body) || first.MessageId != second.MessageId {
		t.Errorf("repeated event differs: %s and %s", first.Body, second.Body)
	}
	if n := testenv.Count(t, db, saved); n != 1 {
		t.Fatalf("%d events saved, want 1", n)
	}

	execute(`DROP TRIGGER crash ON outbox`)
	testenv.Eventually(t, "event deleted", func() bool { return testenv.Count(t, db, saved) == 0 })
}

func TestEventWaitsUntilAQueueExists(t *testing.T) {
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	save(t, db, key, 1)
	publish := outbox.Publisher(db, events.ComposerExchange, key)
	if err := publish(context.Background(), testenv.Channel(t, rabbitMQURL)); err == nil {
		t.Fatal("the publisher did not report the event that no queue received")
	}
	if n := testenv.Count(t, db, saved); n != 1 {
		t.Fatal("an event that no queue received was deleted")
	}

	messages := subscribe(t, rabbitMQURL, key)
	startPublisher(t, db, rabbitMQURL)
	receive(t, messages)
}

// Consent changes must not wait behind the messages of a big campaign. Here the
// other events cannot be published at all.
func TestEventsOfOneKindDoNotHoldUpAnother(t *testing.T) {
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	messages := subscribe(t, rabbitMQURL, key)
	save(t, db, "without.queue", 1000)
	save(t, db, key, 1)
	startPublisher(t, db, rabbitMQURL)
	receive(t, messages)
	testenv.Eventually(t, "only the other events are left", func() bool { return testenv.Count(t, db, saved) == 1000 })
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

	// Both are in the same batch, so they are deleted, or not, at the same time.
	testenv.Eventually(t, "first event deleted", func() bool { return testenv.Count(t, db, saved) <= 1 })
	if n := testenv.Count(t, db, saved); n != 1 {
		t.Fatal("an event that the broker rejected was deleted")
	}

	if _, err := ch.QueuePurge(queue.Name, false); err != nil {
		t.Fatal(err)
	}
	testenv.Eventually(t, "rejected event published", func() bool { return testenv.Count(t, db, saved) == 0 })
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
	testenv.Eventually(t, "events deleted", func() bool { return testenv.Count(t, db, saved) == 0 })
	if len(messages) > 0 {
		t.Error("more messages than events")
	}
}

// The outbox is normally empty. A query plan that PostgreSQL made and kept then
// reads the whole table for every batch, which is slow once a campaign is in it.
func TestIdlePublisherDoesNotReadTheWholeTableForEachBatch(t *testing.T) {
	const total = 20_000
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	subscribe(t, rabbitMQURL, key)
	// Autovacuum does the same after the first events are published.
	if _, err := db.Exec(context.Background(), `VACUUM ANALYZE outbox`); err != nil {
		t.Fatal(err)
	}
	startPublisher(t, db, rabbitMQURL)
	time.Sleep(5 * time.Second) // PostgreSQL may keep a plan after five runs
	list := slices.Repeat([]int{1}, total)
	if err := pgx.BeginFunc(context.Background(), db, func(tx pgx.Tx) error {
		_, err := outbox.AddAll(context.Background(), tx, key, slices.Values(list))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	testenv.Eventually(t, "events deleted", func() bool {
		return testenv.Count(t, db, `SELECT count(*) FROM (SELECT FROM outbox LIMIT 1)`) == 0
	})
	time.Sleep(2 * time.Second) // until the publisher has reported its statistics
	// The test itself reads the table until it finds a row.
	if n := testenv.Count(t, db, `SELECT seq_tup_read FROM pg_stat_user_tables WHERE relname = 'outbox'`); n > total {
		t.Errorf("%d rows read by sequential scans for %d events", n, total)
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
	if n := testenv.Count(t, db, saved); n != 0 {
		t.Errorf("%d events saved, want 0", n)
	}
}

func TestAddAll(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	list := []events.ConsentChanged{{UserID: 1}, {UserID: 2}, {UserID: 3}}
	err := pgx.BeginFunc(context.Background(), db, func(tx pgx.Tx) error {
		n, err := outbox.AddAll(context.Background(), tx, key, slices.Values(list))
		if n != 3 {
			t.Errorf("%d events reported, want 3", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := testenv.Count(t, db, `SELECT count(*) FROM outbox WHERE routing_key = $1 AND (payload->>'user_id')::bigint = id`, key); n != 3 {
		t.Errorf("%d correct events saved, want 3", n)
	}
}
