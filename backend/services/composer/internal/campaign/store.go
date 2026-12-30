package campaign

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/masking"
)

var (
	errNotFound = errors.New("campaign not found")
	// errLeaseLost means that the turn was cancelled or another worker has it.
	errLeaseLost = errors.New("the turn is not this worker's any more")
)

// store reads and writes campaigns. Every change locks the row of the campaign
// first, so changes to one campaign wait for each other, across all replicas.
type store struct {
	db *pgxpool.Pool
}

const (
	campaignColumns = `id, title, status, created_at, approved_at, version`
	turnColumns     = `id, kind, message, status, segment, ignored_parts, audience_change_refused, content, checks,
		retry, problem, masked_message, tokens, failures, due_at, lease, leased`
)

func (s store) list(ctx context.Context) ([]Summary, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, title, status, created_at, recipients, next_attempt_at FROM campaigns ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Summary])
	if list == nil {
		list = []Summary{}
	}
	return list, err
}

func (s store) get(ctx context.Context, id int64) (c *Campaign, err error) {
	// One snapshot, so that the version and the turns belong together.
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		c, err = load(ctx, tx, id, "")
		return err
	})
	return c, err
}

func load(ctx context.Context, tx pgx.Tx, id int64, lock string) (*Campaign, error) {
	var c Campaign
	err := tx.QueryRow(ctx, `SELECT `+campaignColumns+` FROM campaigns WHERE id = $1 `+lock, id).
		Scan(&c.ID, &c.Title, &c.Status, &c.CreatedAt, &c.ApprovedAt, &c.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT `+turnColumns+` FROM turns WHERE campaign_id = $1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	c.Turns, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Turn, error) {
		var t Turn
		err := row.Scan(&t.ID, &t.Kind, &t.Message, &t.Status, &t.Segment, &t.IgnoredParts, &t.AudienceChangeRefused, &t.Content, &t.Checks,
			&t.Retry, &t.Problem, &t.brief.Text, &t.brief.Tokens, &t.failures, &t.dueAt, &t.lease, &t.leased)
		return &t, err
	})
	return &c, err
}

// create stores a new campaign with its first brief.
func (s store) create(ctx context.Context, title, brief string) (*Campaign, error) {
	c := &Campaign{Title: title, Status: Generating}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO campaigns (title, status, version) VALUES ($1, $2, 0) RETURNING id, created_at`, title, c.Status).
			Scan(&c.ID, &c.CreatedAt); err != nil {
			return err
		}
		turn := newTurn(1, Brief, brief, c.CreatedAt)
		c.Turns = []*Turn{turn}
		c.Version = 1
		return save(ctx, tx, c, turn)
	})
	return c, err
}

// update changes one turn of a campaign. The function returns the turn it
// changed, or nil if there is nothing to do.
func (s store) update(ctx context.Context, id int64, change func(c *Campaign, now time.Time) (*Turn, error)) (c *Campaign, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if c, err = load(ctx, tx, id, "FOR UPDATE"); err != nil {
			return err
		}
		now, err := databaseTime(ctx, tx)
		if err != nil {
			return err
		}
		turn, err := change(c, now)
		if err != nil || turn == nil {
			return err
		}
		c.Version++
		return save(ctx, tx, c, turn)
	})
	return c, err
}

// databaseTime is the clock that all replicas share. It is read after waiting
// for the lock.
func databaseTime(ctx context.Context, tx pgx.Tx) (now time.Time, err error) {
	err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now)
	return now, err
}

func save(ctx context.Context, tx pgx.Tx, c *Campaign, turns ...*Turn) error {
	c.Status = c.currentStatus()
	summary := c.Summary()
	if _, err := tx.Exec(ctx, `
		UPDATE campaigns SET title = $2, status = $3, approved_at = $4, version = $5, recipients = $6, next_attempt_at = $7
		WHERE id = $1`, c.ID, c.Title, c.Status, c.ApprovedAt, c.Version, summary.Recipients, summary.NextAttemptAt); err != nil {
		return err
	}
	for _, t := range turns {
		if err := saveTurn(ctx, tx, c.ID, t); err != nil {
			return err
		}
	}
	return notify(ctx, tx, changed, c.ID)
}

func saveTurn(ctx context.Context, tx pgx.Tx, campaignID int64, t *Turn) error {
	tokens := t.brief.Tokens
	if tokens == nil {
		tokens = []masking.Token{}
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO turns (campaign_id, `+turnColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
		ON CONFLICT (campaign_id, id) DO UPDATE SET
			status = excluded.status, segment = excluded.segment, ignored_parts = excluded.ignored_parts,
			audience_change_refused = excluded.audience_change_refused, content = excluded.content, checks = excluded.checks,
			retry = excluded.retry, problem = excluded.problem, tokens = excluded.tokens, failures = excluded.failures,
			due_at = excluded.due_at, lease = excluded.lease, leased = excluded.leased`,
		campaignID, t.ID, t.Kind, t.Message, t.Status, t.Segment, t.IgnoredParts, t.AudienceChangeRefused, t.Content, t.Checks,
		t.Retry, t.Problem, t.brief.Text, tokens, t.failures, t.dueAt, t.lease, t.leased)
	return err
}

// claim gives the most overdue turn to a worker until the lease ends. It
// returns nil if nothing is due.
//
// A turn whose lease ran out was left by a worker that stopped or crashed. That
// counts as a failed attempt, so that a turn that always crashes ends as well.
func (s store) claim(ctx context.Context, lease time.Duration, maxRetries int) (c *Campaign, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `
			SELECT c.id FROM turns t JOIN campaigns c ON c.id = t.campaign_id
			WHERE t.status IN ('generating', 'retrying') AND t.due_at <= clock_timestamp()
			ORDER BY t.due_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if c, err = load(ctx, tx, id, ""); err != nil {
			return err
		}
		now, err := databaseTime(ctx, tx)
		if err != nil {
			return err
		}
		t := c.last()
		if t.leased {
			t.failures++
		}
		// A new turn looks the same to the marketer as before.
		if t.Status == Retrying || t.Content != nil || t.leased {
			c.Version++
		}
		t.Retry, t.Content = nil, nil
		if t.failures > maxRetries {
			t.stop(noValidAnswer())
			return save(ctx, tx, c, t)
		}
		until := now.Add(lease)
		t.Status, t.dueAt, t.leased = Generating, &until, true
		t.lease++
		return save(ctx, tx, c, t)
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// extend keeps a turn for longer. It fails with errLeaseLost if it is gone.
func (s store) extend(ctx context.Context, campaignID int64, t *Turn, lease time.Duration) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE turns SET due_at = clock_timestamp() + make_interval(secs => $4)
		WHERE campaign_id = $1 AND id = $2 AND lease = $3 AND status = 'generating'`,
		campaignID, t.ID, t.lease, lease.Seconds())
	if err == nil && tag.RowsAffected() == 0 {
		return errLeaseLost
	}
	return err
}

// release gives a turn back without counting a failed attempt.
func (s store) release(ctx context.Context, campaignID int64, t *Turn) error {
	_, err := s.db.Exec(ctx, `
		UPDATE turns SET due_at = clock_timestamp(), leased = false
		WHERE campaign_id = $1 AND id = $2 AND lease = $3 AND status = 'generating'`,
		campaignID, t.ID, t.lease)
	return err
}

// savePartial stores the text received so far and tells the watchers. The
// version stays the same. It fails with errLeaseLost if the turn is gone.
func (s store) savePartial(ctx context.Context, campaignID int64, t *Turn, content Content) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE turns SET content = $4
			WHERE campaign_id = $1 AND id = $2 AND lease = $3 AND status = 'generating'`,
			campaignID, t.ID, t.lease, content)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errLeaseLost
		}
		return notify(ctx, tx, streamed, campaignID)
	})
}

// What a notification is about.
const (
	changed  = "changed"  // the version, and perhaps the entry in the list
	streamed = "streamed" // only partial text
)

func notify(ctx context.Context, tx pgx.Tx, what string, campaignID int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_notify('campaigns', $1)`, fmt.Sprintf("%s %d", what, campaignID))
	return err
}
