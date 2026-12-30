// Package stats counts the delivery results of the campaigns and shows them live.
package stats

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/consumer"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/metrics"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/rabbitmq"
)

// Queue holds the status events until they are counted.
var Queue = consumer.Queue{Name: "tracking.statuses", Exchange: events.DeliveryExchange, Key: events.MessageStatusKey}

const (
	databaseTimeout = 5 * time.Second
	// batchSize is large because every event of a campaign changes the same few
	// counts, which would otherwise allow only one event per commit.
	batchSize = 500
)

// Consumer counts the status events. Any number of replicas can run one.
func Consumer(db *pgxpool.Pool) rabbitmq.Worker {
	return consumer.ConsumeBatches(Queue, batchSize, events.ParseMessageStatus, func(ctx context.Context, batch []events.MessageStatus) error {
		return apply(ctx, db, batch)
	})
}

// apply stores the statuses that are newer than the known ones and moves their
// messages from the old count to the new one. It is one statement, so messages
// and counts always agree. Rows are locked in a fixed order, so that replicas
// that work in parallel cannot block each other forever.
func apply(ctx context.Context, db *pgxpool.Pool, batch []events.MessageStatus) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	_, err := db.Exec(ctx, `
		WITH newest AS (
			SELECT DISTINCT ON (message_id) *
			FROM jsonb_to_recordset($1) AS e(message_id bigint, campaign_id bigint, channel text, status text, reason text, version bigint)
			ORDER BY message_id, version DESC
		), changed AS (
			INSERT INTO messages AS m (message_id, campaign_id, channel, status, reason, version)
			SELECT message_id, campaign_id, channel, status, reason, version FROM newest ORDER BY message_id
			ON CONFLICT (message_id) DO UPDATE
			SET status = excluded.status, reason = excluded.reason, version = excluded.version
			WHERE m.version < excluded.version
			RETURNING new.campaign_id, new.channel, new.status, new.reason, old.status AS old_status, old.reason AS old_reason
		), moves AS (
			SELECT campaign_id, channel, status, reason, 1 AS step FROM changed
			UNION ALL
			SELECT campaign_id, channel, old_status, old_reason, -1 FROM changed WHERE old_status IS NOT NULL
		)
		INSERT INTO counts AS c (campaign_id, channel, status, reason, count)
		SELECT campaign_id, channel, status, reason, sum(step) FROM moves
		GROUP BY campaign_id, channel, status, reason
		ORDER BY campaign_id, channel, status, reason
		ON CONFLICT (campaign_id, channel, status, reason) DO UPDATE
		SET count = c.count + excluded.count`, batch)
	return err
}

// Metric has the results of all campaigns together.
func Metric(db *pgxpool.Pool) metrics.Metric {
	return metrics.NewQuery(db, "tracking_messages", "Messages with a final status, in all campaigns together.", `
		SELECT sum(count)::bigint, channel, status, reason FROM counts
		GROUP BY channel, status, reason HAVING sum(count) > 0 ORDER BY channel, status, reason`, "channel", "status", "reason")
}

// Campaign has the results of one campaign so far, in the form that the browser gets.
type Campaign struct {
	ID       int64    `json:"campaign_id"`
	Channels Channels `json:"channels"`
}

// Channels has the results of each channel.
type Channels struct {
	SMS   Channel `json:"sms"`
	Email Channel `json:"email"`
}

// Channel has the results of one channel. The reasons are never null in JSON.
type Channel struct {
	Sent           int64         `json:"sent"`
	Failed         int64         `json:"failed"`
	Skipped        int64         `json:"skipped"`
	FailedReasons  []ReasonCount `json:"failed_reasons"`
	SkippedReasons []ReasonCount `json:"skipped_reasons"`
}

// ReasonCount is how many messages have a reason code.
type ReasonCount struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

// load returns every campaign with at least one result, by ID.
func load(ctx context.Context, db *pgxpool.Pool) ([]Campaign, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	rows, _ := db.Query(ctx, `
		SELECT campaign_id, channel, status, reason, count FROM counts
		WHERE count > 0 ORDER BY campaign_id, channel, status, reason`)
	campaigns := []Campaign{}
	var id, count int64
	var channel, status, reason string
	_, err := pgx.ForEachRow(rows, []any{&id, &channel, &status, &reason, &count}, func() error {
		if n := len(campaigns); n == 0 || campaigns[n-1].ID != id {
			none := Channel{FailedReasons: []ReasonCount{}, SkippedReasons: []ReasonCount{}}
			campaigns = append(campaigns, Campaign{ID: id, Channels: Channels{SMS: none, Email: none}})
		}
		c := &campaigns[len(campaigns)-1].Channels.SMS
		if channel == events.ChannelEmail {
			c = &campaigns[len(campaigns)-1].Channels.Email
		}
		switch status {
		case events.StatusSent:
			c.Sent += count
		case events.StatusFailed:
			c.Failed += count
			c.FailedReasons = append(c.FailedReasons, ReasonCount{reason, count})
		case events.StatusSkipped:
			c.Skipped += count
			c.SkippedReasons = append(c.SkippedReasons, ReasonCount{reason, count})
		}
		return nil
	})
	return campaigns, err
}
