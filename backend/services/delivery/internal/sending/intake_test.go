package sending

import (
	"encoding/json"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/delivery/migrations"
)

func TestRepeatedEventsAreStoredOnce(t *testing.T) {
	db, rabbitMQURL := testenv.Database(t, migrations.FS), testenv.RabbitMQURL(t)
	ch := testenv.Channel(t, rabbitMQURL)
	if err := Queue.Declare(ch); err != nil {
		t.Fatal(err)
	}
	publish := func(body []byte) {
		t.Helper()
		if err := ch.Publish(events.ComposerExchange, events.MessageApprovedKey, true, false, amqp.Publishing{Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	const users = 20
	for _, text := range []string{"first", "repeat"} {
		for user := range int64(users) {
			body, err := json.Marshal(events.MessageApproved{
				CampaignID: 1, UserID: user + 1, Channel: events.ChannelSMS, Recipient: "+900000000001", Body: text})
			if err != nil {
				t.Fatal(err)
			}
			publish(body)
		}
	}
	publish([]byte(`{"campaign_id":1}`))

	broker, err := rabbitmq.Connect(rabbitMQURL)
	if err != nil {
		t.Fatal(err)
	}
	broker.Go("consumer", Consumer(db)) // one consumer keeps the order
	testenv.Eventually(t, "malformed event kept", func() bool {
		queue, err := ch.QueueDeclarePassive(Queue.Dead(), true, false, false, false, nil)
		return err == nil && queue.Messages == 1
	})
	broker.Close()

	if n := testenv.Count(t, db, `SELECT count(*) FROM messages WHERE body = 'first'`); n != users {
		t.Errorf("%d messages stored from the first events, want %d", n, users)
	}
	if n := testenv.Count(t, db, `SELECT count(*) FROM messages`); n != users {
		t.Errorf("%d messages, want %d", n, users)
	}
}
