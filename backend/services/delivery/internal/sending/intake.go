// Package sending stores approved messages and sends them to the provider.
package sending

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/consumer"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
)

// Queue holds the approved messages until they are stored in the database.
var Queue = consumer.Queue{Name: "delivery.messages", Exchange: events.ComposerExchange, Key: events.MessageApprovedKey}

const databaseTimeout = 5 * time.Second

// Consumer stores every approved message once.
func Consumer(db *pgxpool.Pool) rabbitmq.Worker {
	return consumer.Consume(Queue, events.ParseMessageApproved, func(ctx context.Context, event events.MessageApproved) error {
		return store(ctx, db, event)
	})
}

func store(ctx context.Context, db *pgxpool.Pool, e events.MessageApproved) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	_, err := db.Exec(ctx, `
		INSERT INTO messages (campaign_id, channel, user_id, recipient, subject, body)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (campaign_id, channel, user_id) DO NOTHING`,
		e.CampaignID, e.Channel, e.UserID, e.Recipient, e.Subject, e.Body)
	return err
}
