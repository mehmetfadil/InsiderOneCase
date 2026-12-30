package consent

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/delivery/migrations"
)

// setUp creates the queues without a consumer, so that a test can fill them first.
func setUp(t *testing.T) (db *pgxpool.Pool, rabbitMQURL string, ch *amqp.Channel) {
	t.Helper()
	db, rabbitMQURL = testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	setup := testenv.Channel(t, rabbitMQURL)
	if err := Queue.Declare(setup); err != nil {
		t.Fatal(err)
	}
	if err := setup.Close(); err != nil {
		t.Fatal(err)
	}
	return db, rabbitMQURL, testenv.Channel(t, rabbitMQURL)
}

func startConsumer(t *testing.T, db *pgxpool.Pool, rabbitMQURL string) *rabbitmq.Connection {
	t.Helper()
	broker, err := rabbitmq.Connect(rabbitMQURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(broker.Close)
	broker.Go("consumer", Consumer(db))
	return broker
}

func publish(t *testing.T, ch *amqp.Channel, body []byte) {
	t.Helper()
	if err := ch.Publish(events.ComposerExchange, events.ConsentChangedKey, true, false, amqp.Publishing{Body: body}); err != nil {
		t.Fatal(err)
	}
}

// change builds the event for a version. Odd versions are granted.
func change(t *testing.T, userID, version int64) []byte {
	t.Helper()
	granted := version%2 == 1
	body, err := json.Marshal(events.ConsentChanged{UserID: userID, Channel: events.ChannelSMS, Granted: &granted, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func queued(t *testing.T, ch *amqp.Channel, name string) int {
	t.Helper()
	queue, err := ch.QueueDeclarePassive(name, true, false, false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	return queue.Messages
}

func TestOldAndRepeatedEventsChangeNothing(t *testing.T) {
	db, rabbitMQURL, ch := setUp(t)
	startConsumer(t, db, rabbitMQURL)
	for _, version := range []int64{1, 4, 4, 3, 2, 1} {
		publish(t, ch, change(t, 1, version))
	}
	publish(t, ch, change(t, 2, 1)) // one consumer keeps the order, so this one is last

	testenv.Eventually(t, "last event applied", func() bool {
		return testenv.Count(t, db, `SELECT count(*) FROM consents WHERE user_id = 2`) == 1
	})
	if n := testenv.Count(t, db, `SELECT count(*) FROM consents WHERE user_id = 1 AND version = 4 AND NOT granted`); n != 1 {
		t.Error("an old or repeated event changed the consent")
	}
}

func TestParallelConsumersKeepTheNewestVersion(t *testing.T) {
	const users, versions = 20, 20
	db, rabbitMQURL, ch := setUp(t)
	var bodies [][]byte
	for user := range int64(users) {
		for version := range int64(versions) {
			body := change(t, user+1, version+1)
			bodies = append(bodies, body, body)
		}
	}
	rand.Shuffle(len(bodies), func(i, j int) { bodies[i], bodies[j] = bodies[j], bodies[i] })
	for _, body := range bodies {
		publish(t, ch, body)
	}
	first, second := startConsumer(t, db, rabbitMQURL), startConsumer(t, db, rabbitMQURL)
	testenv.Eventually(t, "queue empty", func() bool { return queued(t, ch, Queue.Name) == 0 })

	// Closing gives back what is still in progress. A single consumer then keeps
	// the order, so everything is processed once the marker is applied.
	first.Close()
	second.Close()
	publish(t, ch, change(t, users+1, 1))
	startConsumer(t, db, rabbitMQURL)
	testenv.Eventually(t, "marker applied", func() bool {
		return testenv.Count(t, db, `SELECT count(*) FROM consents WHERE user_id = $1`, users+1) == 1
	})
	if n := testenv.Count(t, db, `SELECT count(*) FROM consents WHERE version = $1 AND NOT granted`, versions); n != users {
		t.Errorf("%d of %d users have the newest version", n, users)
	}
}

func TestMalformedMessageGoesToTheDeadLetterQueue(t *testing.T) {
	db, rabbitMQURL, ch := setUp(t)
	startConsumer(t, db, rabbitMQURL)
	publish(t, ch, []byte(`not json`))
	publish(t, ch, []byte(`{"user_id":1,"channel":"sms","version":9}`))
	publish(t, ch, change(t, 1, 1))

	testenv.Eventually(t, "valid event applied after the malformed ones", func() bool {
		return testenv.Count(t, db, `SELECT count(*) FROM consents WHERE version = 1`) == 1
	})
	testenv.Eventually(t, "malformed messages kept", func() bool { return queued(t, ch, Queue.Dead()) == 2 })
	if n := queued(t, ch, Queue.Name); n != 0 {
		t.Errorf("%d messages still in the queue", n)
	}
}

func TestEventIsNotLostWhenTheDatabaseFails(t *testing.T) {
	db, rabbitMQURL, ch := setUp(t)
	execute := func(sql string) {
		t.Helper()
		if _, err := db.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	// A sequence is not rolled back, so it counts the failed attempts.
	execute(`
		CREATE SEQUENCE attempts;
		CREATE FUNCTION fail() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN PERFORM nextval('attempts'); RAISE EXCEPTION 'failure'; END $$;
		CREATE TRIGGER fail BEFORE INSERT ON consents EXECUTE FUNCTION fail()`)
	startConsumer(t, db, rabbitMQURL)
	publish(t, ch, change(t, 1, 1))
	testenv.Eventually(t, "second attempt", func() bool {
		return testenv.Count(t, db, `SELECT last_value FROM attempts`) >= 2
	})

	execute(`DROP TRIGGER fail ON consents`)
	testenv.Eventually(t, "event applied", func() bool {
		return testenv.Count(t, db, `SELECT count(*) FROM consents`) == 1
	})
	if n := queued(t, ch, Queue.Dead()); n != 0 {
		t.Errorf("%d valid messages in the dead letter queue", n)
	}
}
