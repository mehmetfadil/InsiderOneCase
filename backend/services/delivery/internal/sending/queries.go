package sending

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
)

// message is a due message that this replica has taken, with its send slot.
type message struct {
	ID, CampaignID, UserID, Claim     int64
	Channel, Recipient, Subject, Body string
	Attempts                          int
	OutcomeUnknown                    bool
	FirstAttemptAt                    *time.Time

	Slot   time.Time // on the clock of the database, like Now
	Now    time.Time // when the database answered
	Pauses int64     // the channel's pause count when the slot was reserved
}

// claimSQL takes due messages and reserves a slot for each. Messages that were
// tried before go first, because their time is running out. The channel row stays
// locked until the commit, so replicas reserve in turn. clock_timestamp() is read
// after the wait for that lock, unlike now().
const claimSQL = `
	WITH due AS (
		SELECT m.id
		FROM messages m JOIN consents c USING (user_id, channel)
		WHERE m.channel = $1 AND m.status = 'pending' AND m.next_attempt_at <= now() AND c.granted
			AND m.attempts < $2 AND (m.first_attempt_at IS NULL OR m.first_attempt_at > now() - $3::interval)
			AND EXISTS (SELECT 1 FROM channels WHERE channel = $1 AND paused_until <= now())
		ORDER BY (m.first_attempt_at IS NULL), m.next_attempt_at, m.id
		LIMIT $4
		FOR UPDATE OF m SKIP LOCKED
	), size AS (
		SELECT count(*) * $5::interval AS slots FROM due
	), reserved AS (
		UPDATE channels
		SET next_slot = greatest(next_slot, clock_timestamp() + $7::interval) + size.slots
		FROM size
		WHERE channel = $1 AND paused_until <= clock_timestamp() AND size.slots > '0'
		RETURNING next_slot - size.slots AS first_slot, pauses
	), numbered AS (
		SELECT id, first_slot + (row_number() OVER (ORDER BY id) - 1) * $5::interval AS slot, pauses
		FROM due, reserved
	)
	UPDATE messages m
	SET claim = claim + 1, next_attempt_at = clock_timestamp() + $6::interval
	FROM numbered n
	WHERE m.id = n.id
	RETURNING m.id, campaign_id, user_id, claim, channel, recipient, subject, body, attempts, outcome_unknown, first_attempt_at,
		slot, clock_timestamp(), pauses`

// claim takes up to limit due messages that may be sent and reserves one slot
// for each, at the earliest after ahead. It returns nothing while the channel is paused.
func (s *Sender) claim(ctx context.Context, channel string, limit int, ahead time.Duration) ([]message, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	rows, _ := s.db.Query(ctx, claimSQL,
		channel, s.maxAttempts(), s.maxAge, limit, slotInterval, s.lease, ahead)
	messages, err := pgx.CollectRows(rows, pgx.RowToStructByPos[message])
	if len(messages) > 0 {
		s.timing.sawClock(messages[0].Now)
	}
	return messages, err
}

// begin records that an attempt starts, if the message may be sent now: the user
// consents, the channel was not paused after the slot was reserved, the slot is
// not over and no other replica has taken the message.
func (s *Sender) begin(ctx context.Context, m message) (ok bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	// Until the result is known, the attempt counts as one with unknown outcome.
	// That is the truth if this replica dies now.
	tag, err := s.db.Exec(ctx, `
		UPDATE messages m
		SET attempts = attempts + 1, outcome_unknown = true,
			first_attempt_at = coalesce(first_attempt_at, clock_timestamp()),
			next_attempt_at = clock_timestamp() + $5::interval
		FROM channels ch, consents c
		WHERE m.id = $1 AND m.claim = $2 AND m.status = 'pending'
			AND ch.channel = m.channel AND ch.pauses = $3
			AND c.user_id = m.user_id AND c.channel = m.channel AND c.granted
			AND clock_timestamp() < $4::timestamptz + $6::interval`,
		m.ID, m.Claim, m.Pauses, m.Slot, s.lease, slotTolerance)
	return tag.RowsAffected() == 1, err
}

// result is what happened to a message that this replica had taken.
type result struct {
	Status  string // empty while the message is still pending
	Reason  string
	NotSent bool // whether no request was made, so begin has to be undone
	Counted bool // whether this was an attempt that uses up a retry
	Unknown bool // whether the provider may have accepted this attempt
	RetryIn time.Duration
	// Pause stops the whole channel for this long, if not nil.
	Pause *time.Duration
}

// saveEventsSQL ends a statement whose CTE "changed" updated messages. It saves an
// event for each message that is finished, so that status and event cannot differ
// and the event costs no additional round trip.
const saveEventsSQL = `
		INSERT INTO outbox (routing_key, payload)
		SELECT '` + events.MessageStatusKey + `', jsonb_build_object('message_id', id, 'campaign_id', campaign_id,
			'channel', channel, 'status', status, 'reason', reason, 'version', status_version)
		FROM changed WHERE status <> 'pending'`

// record stores the result unless another replica has taken the message since.
func (s *Sender) record(m message, r result) error {
	// Not the caller's context: a result must be stored during a shutdown too.
	ctx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	attempts := m.Attempts
	if r.Counted {
		attempts++
	}
	// One statement, so a replica that freezes never keeps the channel row locked.
	// A message never waits past the end of its allowed time.
	_, err := s.db.Exec(ctx, `
		WITH pause AS (
			UPDATE channels
			SET paused_until = greatest(paused_until, clock_timestamp() + $9::interval), pauses = pauses + 1
			WHERE channel = $10 AND $9::interval IS NOT NULL
		), changed AS (
			UPDATE messages
			SET status = coalesce(nullif($3, ''), status), status_version = status_version + ($3 <> '')::int, reason = $4, attempts = $5, outcome_unknown = $6,
				first_attempt_at = CASE WHEN $11 THEN $12 ELSE first_attempt_at END,
				next_attempt_at = least(clock_timestamp() + $7::interval, first_attempt_at + $8::interval)
			WHERE id = $1 AND claim = $2 AND status = 'pending'
			RETURNING id, campaign_id, channel, status, reason, status_version
		)`+saveEventsSQL,
		m.ID, m.Claim, r.Status, r.Reason, attempts, m.OutcomeUnknown || r.Unknown, r.RetryIn, s.maxAge,
		r.Pause, m.Channel, r.NotSent, m.FirstAttemptAt)
	return err
}

// settle finishes the due messages that must not be sent: those out of attempts
// or time, and those without consent. A missing consent record is looked up
// again later, because its event may still be on the way.
func (s *Sender) settle(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	if _, err := s.db.Exec(ctx, `
		WITH changed AS (
			UPDATE messages
			SET status = 'failed', status_version = status_version + 1, reason = CASE
				WHEN outcome_unknown THEN $3
				WHEN attempts >= $1 THEN $4
				ELSE $5 END
			WHERE id IN (
				SELECT id FROM messages
				WHERE status = 'pending' AND next_attempt_at <= now()
					AND (attempts >= $1 OR first_attempt_at <= now() - $2::interval)
				LIMIT 1000
				FOR UPDATE SKIP LOCKED)
			RETURNING id, campaign_id, channel, status, reason, status_version
		)`+saveEventsSQL,
		s.maxAttempts(), s.maxAge, events.ReasonOutcomeUnknown, events.ReasonRetriesExhausted, events.ReasonTimeLimitReached); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `
		WITH due AS (
			SELECT m.id, c.granted IS NULL AND consent_checks + 1 < $1 AS check_again, c.granted IS NULL AS missing
			FROM messages m LEFT JOIN consents c USING (user_id, channel)
			WHERE m.status = 'pending' AND m.next_attempt_at <= now() AND c.granted IS NOT TRUE
			LIMIT 1000
			FOR UPDATE OF m SKIP LOCKED
		), changed AS (
			UPDATE messages m
			SET consent_checks = consent_checks + 1, next_attempt_at = now() + $2::interval,
				status = CASE WHEN check_again THEN 'pending' ELSE 'skipped' END,
				status_version = status_version + (NOT check_again)::int,
				reason = CASE
					WHEN check_again THEN ''
					WHEN missing THEN $4
					WHEN outcome_unknown THEN $5
					ELSE $3 END
			FROM due
			WHERE m.id = due.id
			RETURNING m.id, campaign_id, channel, status, reason, status_version
		)`+saveEventsSQL,
		consentChecks, s.consentWait, events.ReasonConsentWithdrawn, events.ReasonNoConsentRecord, events.ReasonConsentWithdrawnOutcomeUnknown)
	return err
}

// readClock compares the clocks without waiting for a commit, which makes it the
// most accurate measurement.
func (s *Sender) readClock(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	var now time.Time
	if err := s.db.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return err
	}
	s.timing.sawClock(now)
	return nil
}
