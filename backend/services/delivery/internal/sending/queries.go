package sending

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// message is a due message that this replica has taken, with its send slot.
type message struct {
	ID, CampaignID, UserID, Claim     int64
	Channel, Recipient, Subject, Body string
	Attempts                          int
	OutcomeUnknown                    bool

	Slot   time.Time     // on the clock of the database
	Wait   time.Duration // from the database's answer until the slot
	Pauses int64         // the channel's pause count when the slot was reserved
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
		SET next_slot = greatest(next_slot, clock_timestamp()) + size.slots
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
	RETURNING m.id, campaign_id, user_id, claim, channel, recipient, subject, body, attempts, outcome_unknown,
		slot, slot - clock_timestamp() AS wait, pauses`

// claim takes up to limit due messages that may be sent and reserves one slot
// for each. It returns nothing while the channel is paused.
func (s *Sender) claim(ctx context.Context, channel string, limit int) ([]message, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	rows, _ := s.db.Query(ctx, claimSQL,
		channel, s.maxAttempts(), s.maxAge, limit, slotInterval, s.lease)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[message])
}

// begin records that an attempt starts, if the message may still be sent at this
// moment: the user consents, the channel was not paused after the slot was
// reserved, the slot is not over and no other replica has taken the message.
// The caller must send before the returned time.
func (s *Sender) begin(ctx context.Context, m message) (sendBefore time.Time, ok bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, beginTimeout)
	defer cancel()
	asked := time.Now()
	var left time.Duration
	// Until the result is known, the attempt counts as one with unknown outcome.
	// That is the truth if this replica dies now.
	err = s.db.QueryRow(ctx, `
		UPDATE messages m
		SET attempts = attempts + 1, outcome_unknown = true,
			first_attempt_at = coalesce(first_attempt_at, clock_timestamp()),
			next_attempt_at = clock_timestamp() + $5::interval
		FROM channels ch, consents c
		WHERE m.id = $1 AND m.claim = $2 AND m.status = 'pending'
			AND ch.channel = m.channel AND ch.pauses = $3
			AND c.user_id = m.user_id AND c.channel = m.channel AND c.granted
			AND clock_timestamp() < $4::timestamptz + $6::interval
		RETURNING $4::timestamptz + $6::interval - clock_timestamp()`,
		m.ID, m.Claim, m.Pauses, m.Slot, s.lease, slotTolerance).Scan(&left)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	// Counted from before the question, so it can only be too early.
	return asked.Add(left), err == nil, err
}

// result is what happened to a message that this replica had taken.
type result struct {
	Status  string // empty while the message is still pending
	Reason  string
	Counted bool // whether this was an attempt that uses up a retry
	Unknown bool // whether the provider may have accepted this attempt
	RetryIn time.Duration
	// Pause stops the whole channel for this long, if not nil.
	Pause *time.Duration
}

// record stores the result unless another replica has taken the message since.
// begun tells whether begin has counted an attempt.
func (s *Sender) record(m message, r result, begun bool) error {
	// Not the caller's context: a result must be stored during a shutdown too.
	ctx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	attempts := m.Attempts
	if begun && r.Counted {
		attempts++
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if r.Pause != nil {
			if _, err := tx.Exec(ctx, `
				UPDATE channels
				SET paused_until = greatest(paused_until, clock_timestamp() + $2::interval), pauses = pauses + 1
				WHERE channel = $1`, m.Channel, *r.Pause); err != nil {
				return err
			}
		}
		// A message never waits past the end of its allowed time.
		_, err := tx.Exec(ctx, `
			UPDATE messages
			SET status = coalesce(nullif($3, ''), status), reason = $4, attempts = $5, outcome_unknown = $6,
				next_attempt_at = least(clock_timestamp() + $7::interval, first_attempt_at + $8::interval)
			WHERE id = $1 AND claim = $2 AND status = 'pending'`,
			m.ID, m.Claim, r.Status, r.Reason, attempts, m.OutcomeUnknown || r.Unknown, r.RetryIn, s.maxAge)
		return err
	})
}

// settle finishes the due messages that must not be sent: those out of attempts
// or time, and those without consent. A missing consent record is looked up
// again later, because its event may still be on the way.
func (s *Sender) settle(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, databaseTimeout)
	defer cancel()
	if _, err := s.db.Exec(ctx, `
		UPDATE messages
		SET status = 'failed', reason = CASE
			WHEN outcome_unknown THEN $3
			WHEN attempts >= $1 THEN $4
			ELSE $5 END
		WHERE id IN (
			SELECT id FROM messages
			WHERE status = 'pending' AND next_attempt_at <= now()
				AND (attempts >= $1 OR first_attempt_at <= now() - $2::interval)
			LIMIT 1000
			FOR UPDATE SKIP LOCKED)`,
		s.maxAttempts(), s.maxAge, reasonUnknown, reasonAttempts, reasonTime); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `
		UPDATE messages m
		SET consent_checks = consent_checks + 1, next_attempt_at = now() + $2::interval,
			status = CASE WHEN due.missing AND consent_checks + 1 < $1 THEN 'pending' ELSE 'skipped' END,
			reason = CASE WHEN NOT due.missing THEN $3 WHEN consent_checks + 1 < $1 THEN '' ELSE $4 END
		FROM (
			SELECT m.id, c.granted IS NULL AS missing
			FROM messages m LEFT JOIN consents c USING (user_id, channel)
			WHERE m.status = 'pending' AND m.next_attempt_at <= now() AND c.granted IS NOT TRUE
			LIMIT 1000
			FOR UPDATE OF m SKIP LOCKED
		) due
		WHERE m.id = due.id`,
		consentChecks, s.consentWait, reasonNoConsent, reasonNoRecord)
	return err
}
