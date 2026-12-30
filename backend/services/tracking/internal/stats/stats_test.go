package stats

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/metrics"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/outbox"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	delivery "github.com/mehmetfadil/InsiderOneCase/backend/services/delivery/migrations"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/tracking/migrations"
)

func connect(t *testing.T, rabbitMQURL string) *rabbitmq.Connection {
	t.Helper()
	broker, err := rabbitmq.Connect(rabbitMQURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(broker.Close)
	return broker
}

func status(message, version int64, status, reason string) events.MessageStatus {
	return events.MessageStatus{MessageID: message, CampaignID: 1, Channel: events.ChannelSMS,
		Status: status, Reason: reason, Version: version}
}

func count(t *testing.T, db *pgxpool.Pool, batch ...events.MessageStatus) {
	t.Helper()
	if err := apply(t.Context(), db, batch); err != nil {
		t.Fatal(err)
	}
}

// expect checks the SMS results of campaign 1, the only one.
func expect(t *testing.T, db *pgxpool.Pool, want Channel) {
	t.Helper()
	campaigns, err := load(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if len(campaigns) != 1 || campaigns[0].ID != 1 || !reflect.DeepEqual(campaigns[0].Channels.SMS, want) {
		t.Errorf("got %+v, want SMS %+v", campaigns, want)
	}
}

func TestOnlyNewerStatusesCount(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	failed := status(1, 2, events.StatusFailed, events.ReasonOutcomeUnknown)
	late := status(1, 1, events.StatusSkipped, events.ReasonNoConsentRecord)
	sent := status(2, 1, events.StatusSent, "")
	afterFailure := Channel{Sent: 1, Failed: 1,
		FailedReasons: []ReasonCount{{events.ReasonOutcomeUnknown, 1}}, SkippedReasons: []ReasonCount{}}

	count(t, db, late, failed, failed, late, sent) // in one batch
	expect(t, db, afterFailure)
	count(t, db, failed, sent) // repeated
	count(t, db, late)
	expect(t, db, afterFailure)

	count(t, db, status(1, 3, events.StatusSent, ""))
	expect(t, db, Channel{Sent: 2, FailedReasons: []ReasonCount{}, SkippedReasons: []ReasonCount{}})
}

func TestParallelReplicasCountEachMessageOnce(t *testing.T) {
	const messages = 1500
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	ch := testenv.Channel(t, rabbitMQURL)
	if err := Queue.Declare(ch); err != nil {
		t.Fatal(err)
	}
	var all []events.MessageStatus
	for id := range int64(messages) {
		first := status(id+1, 1, events.StatusFailed, events.ReasonTimeLimitReached)
		second := status(id+1, 2, events.StatusSent, "")
		if id%3 == 0 {
			second = status(id+1, 2, events.StatusSkipped, events.ReasonConsentWithdrawn)
		}
		all = append(all, first, first, second, second)
	}
	rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	for _, event := range all {
		body, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if err := ch.Publish(events.DeliveryExchange, events.MessageStatusKey, true, false, amqp.Publishing{Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		connect(t, rabbitMQURL).Go("consumer", Consumer(db))
	}

	testenv.Eventually(t, "newest status of every message", func() bool {
		return testenv.Count(t, db, `SELECT count(*) FROM messages WHERE version = 2`) == messages
	})
	expect(t, db, Channel{Sent: messages * 2 / 3, Skipped: messages / 3, FailedReasons: []ReasonCount{},
		SkippedReasons: []ReasonCount{{events.ReasonConsentWithdrawn, messages / 3}}})
}

// Delivery saves its events and publishes them while tracking was never started.
func TestStatisticsCatchUpAfterTrackingWasDown(t *testing.T) {
	const messages = 250
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	deliveryDB := testenv.Database(t, delivery.FS)
	connect(t, rabbitMQURL).Go("publisher", outbox.Publisher(deliveryDB, events.DeliveryExchange, events.MessageStatusKey))
	err := pgx.BeginFunc(context.Background(), deliveryDB, func(tx pgx.Tx) error {
		for id := range int64(messages) {
			if err := outbox.Add(context.Background(), tx, events.MessageStatusKey, status(id+1, 1, events.StatusSent, "")); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	connect(t, rabbitMQURL).Go("consumer", Consumer(db))
	testenv.Eventually(t, "every message counted", func() bool {
		return testenv.Count(t, db, `SELECT coalesce(sum(count), 0) FROM counts`) == messages
	})
}

func TestMalformedEventDoesNotStopTheBatch(t *testing.T) {
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	ch := testenv.Channel(t, rabbitMQURL)
	if err := Queue.Declare(ch); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"message_id":1,"campaign_id":1,"channel":"sms","status":"sent","version":1}`,
		`{"message_id":2}`,
		`{"message_id":3,"campaign_id":1,"channel":"sms","status":"sent","version":1}`,
		`not json`,
	} {
		if err := ch.Publish(events.DeliveryExchange, events.MessageStatusKey, true, false, amqp.Publishing{Body: []byte(body)}); err != nil {
			t.Fatal(err)
		}
	}
	broker := connect(t, rabbitMQURL)
	broker.Go("consumer", Consumer(db))
	testenv.Eventually(t, "valid events counted", func() bool {
		return testenv.Count(t, db, `SELECT coalesce(sum(count), 0) FROM counts`) == 2
	})
	queued := func(name string) int {
		queue, err := ch.QueueDeclarePassive(name, true, false, false, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		return queue.Messages
	}
	testenv.Eventually(t, "malformed events kept", func() bool { return queued(Queue.Dead()) == 2 })
	broker.Close() // gives back what was not acknowledged
	if n := queued(Queue.Name); n != 0 {
		t.Errorf("%d events were not acknowledged", n)
	}
}

func TestMetricAddsUpTheCampaigns(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	other := status(3, 1, events.StatusFailed, events.ReasonPermanentError)
	other.CampaignID = 2
	count(t, db, status(1, 1, events.StatusSent, ""), status(2, 1, events.StatusFailed, events.ReasonPermanentError), other)

	mux := http.NewServeMux()
	metrics.Register(mux, Metric(db))
	answer := httptest.NewRecorder()
	mux.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if want := `
tracking_messages{channel="sms",status="failed",reason="permanent_error"} 2
tracking_messages{channel="sms",status="sent",reason=""} 1
`; !strings.HasSuffix(answer.Body.String(), want) {
		t.Errorf("got:\n%s", answer.Body.String())
	}
}
