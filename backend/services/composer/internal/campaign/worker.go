package campaign

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/drafting"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/llm"
)

// Timing is configurable to keep the tests short.
type Timing struct {
	// RetryDelays are the waits after a failed attempt, one retry for each.
	RetryDelays []time.Duration
	// Poll is how often an idle worker looks for a turn.
	Poll time.Duration
	// Lease is how long a turn stays reserved after its worker stopped.
	Lease time.Duration
	// Stream is the shortest time between two updates of the streamed text.
	Stream time.Duration
}

// DefaultTiming is used by the service.
var DefaultTiming = Timing{
	RetryDelays: []time.Duration{time.Second, 10 * time.Second, time.Minute, 5 * time.Minute, 10 * time.Minute},
	Poll:        500 * time.Millisecond,
	Lease:       30 * time.Second,
	Stream:      100 * time.Millisecond,
}

// workers is how many turns one replica works on at the same time.
const workers = 4

// Worker writes the drafts. Any number of replicas can run at the same time:
// the state is in PostgreSQL, and a lease gives each turn to one of them.
type Worker struct {
	store  store
	client llm.Client
	timing Timing
}

// NewWorker returns a worker that asks the client for the drafts.
func NewWorker(db *pgxpool.Pool, client llm.Client, timing Timing) *Worker {
	return &Worker{store{db}, client, timing}
}

// Run works until ctx is done.
func (w *Worker) Run(ctx context.Context) {
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			for ctx.Err() == nil {
				if !w.next(ctx) {
					select {
					case <-ctx.Done():
					case <-time.After(w.timing.Poll):
					}
				}
			}
		})
	}
	group.Wait()
}

// next works on one turn, and returns false if there was none.
func (w *Worker) next(ctx context.Context) bool {
	c, err := w.store.claim(ctx, w.timing.Lease, len(w.timing.RetryDelays))
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("looking for a turn to work on failed", "error", safeError(err))
		}
		return false
	}
	if c == nil {
		return false
	}
	if c.last().Status == Generating {
		w.process(ctx, c)
	}
	return true
}

// process makes one attempt. If it cannot save the result, the lease runs out
// and the turn is claimed again.
func (w *Worker) process(parent context.Context, c *Campaign) {
	t := c.last()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go w.keepLease(ctx, cancel, c.ID, t)

	err := w.attempt(ctx, cancel, c)
	if err != nil && parent.Err() != nil {
		// Shutting down: another worker can start again at once.
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), 2*time.Second)
		defer cancel()
		_ = w.store.release(releaseCtx, c.ID, t)
		return
	}
	// Cancelled by the marketer or taken over by another worker.
	if err == nil || ctx.Err() != nil || errors.Is(err, errLeaseLost) {
		return
	}
	log := slog.With("campaign_id", c.ID, "turn_id", t.ID)

	var problem *drafting.Problem
	var failure *llm.Error
	switch {
	case errors.As(err, &problem):
		log.Info("the marketer has to change the text", "problem", problem.Kind)
		err = w.finish(ctx, c.ID, t, func(t *Turn, _ time.Time) { t.stop(problem) })
	case errors.As(err, &failure):
		log.Warn("an attempt of the model failed", "error", failure)
		err = w.finish(ctx, c.ID, t, func(t *Turn, now time.Time) { w.fail(t, failure, now) })
	}
	if err != nil && !errors.Is(err, errLeaseLost) {
		log.Error("an attempt could not be finished", "error", safeError(err))
	}
}

// attempt turns a panic into a failed attempt, so that one brief cannot stop the
// service.
func (w *Worker) attempt(ctx context.Context, cancel func(), c *Campaign) (err error) {
	defer func() {
		if value := recover(); value != nil {
			// The value of a panic can contain a part of a text.
			slog.Error("an attempt panicked", "campaign_id", c.ID, "turn_id", c.last().ID, "type", fmt.Sprintf("%T", value), "stack", string(debug.Stack()))
			err = llm.InvalidAnswer("An unexpected error interrupted the attempt.")
		}
	}()
	if c.last().Kind == Brief {
		return w.brief(ctx, cancel, c)
	}
	return w.followUp(ctx, cancel, c)
}

func (w *Worker) keepLease(ctx context.Context, cancel func(), campaignID int64, t *Turn) {
	ticker := time.NewTicker(w.timing.Lease / 3)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if errors.Is(w.store.extend(ctx, campaignID, t, w.timing.Lease), errLeaseLost) {
				cancel()
				return
			}
		}
	}
}

// finish saves a change by this worker, but only while it holds the lease. A
// late answer to a cancelled turn therefore changes nothing.
func (w *Worker) finish(ctx context.Context, campaignID int64, held *Turn, change func(t *Turn, now time.Time)) error {
	_, err := w.save(ctx, campaignID, held, change)
	return err
}

func (w *Worker) save(ctx context.Context, campaignID int64, held *Turn, change func(t *Turn, now time.Time)) (*Campaign, error) {
	return w.store.update(ctx, campaignID, func(c *Campaign, now time.Time) (*Turn, error) {
		t := c.last()
		if t.ID != held.ID || t.lease != held.lease || t.Status != Generating {
			return nil, errLeaseLost
		}
		change(t, now)
		return t, nil
	})
}

func (w *Worker) brief(ctx context.Context, cancel func(), c *Campaign) error {
	t := c.last()
	// A retry keeps an audience that was already found.
	if t.Segment == nil {
		found, err := drafting.ReadAudience(ctx, w.client, t.brief, time.Now())
		var problem *drafting.Problem
		if errors.As(err, &problem) {
			return w.finish(ctx, c.ID, t, func(t *Turn, _ time.Time) {
				t.stop(problem)
				if found.IgnoredParts != nil {
					t.IgnoredParts = found.IgnoredParts
				}
			})
		}
		if err != nil {
			return err
		}
		segment, err := audience.Count(ctx, w.store.db, found.Rule)
		if err != nil {
			return err
		}
		c, err = w.save(ctx, c.ID, t, func(t *Turn, now time.Time) {
			until := now.Add(w.timing.Lease)
			t.Segment, t.IgnoredParts, t.brief.Tokens = &segment, found.IgnoredParts, found.Tokens
			t.failures, t.dueAt = 0, &until // the messages are a new call with its own retries
		})
		if err != nil {
			return err
		}
		t = c.last()
	}

	texts, err := drafting.Write(ctx, w.client, t.brief, w.stream(ctx, cancel, c.ID, t))
	if err != nil {
		return err
	}
	return w.ready(ctx, c, t, texts, nil)
}

func (w *Worker) followUp(ctx context.Context, cancel func(), c *Campaign) error {
	t, draft := c.last(), c.CurrentDraft()
	result, err := drafting.Rewrite(ctx, w.client, draft.Content.Texts, t.Message, w.stream(ctx, cancel, c.ID, t))
	report := func(t *Turn) {
		t.AudienceChangeRefused = result.AudienceChangeRefused
		if result.IgnoredParts != nil {
			t.IgnoredParts = result.IgnoredParts
		}
	}
	var problem *drafting.Problem
	switch {
	case errors.As(err, &problem):
		return w.finish(ctx, c.ID, t, func(t *Turn, _ time.Time) {
			t.stop(problem)
			report(t)
		})
	case err != nil:
		return err
	case !result.Changed:
		return w.finish(ctx, c.ID, t, func(t *Turn, _ time.Time) {
			t.end(Ready)
			report(t)
		})
	}
	return w.ready(ctx, c, t, result.Texts, report)
}

// ready saves a valid draft with its checks.
func (w *Worker) ready(ctx context.Context, c *Campaign, t *Turn, texts drafting.Texts, report func(*Turn)) error {
	brief := c.currentBrief()
	checks, err := check(ctx, w.store.db, brief.Segment.Rule, brief.brief.Tokens, texts)
	if err != nil {
		return err
	}
	return w.finish(ctx, c.ID, t, func(t *Turn, _ time.Time) {
		t.end(Ready)
		t.Content, t.Checks = &Content{Texts: texts}, checks
		if report != nil {
			report(t)
		}
	})
}

// stream returns a function that shows the marketer the text so far, and stops
// the call as soon as the turn is cancelled.
func (w *Worker) stream(ctx context.Context, cancel func(), campaignID int64, t *Turn) func(drafting.Texts) {
	var shown drafting.Texts
	var last time.Time
	return func(texts drafting.Texts) {
		if texts == shown || time.Since(last) < w.timing.Stream {
			return
		}
		err := w.store.savePartial(ctx, campaignID, t, Content{Texts: texts})
		if errors.Is(err, errLeaseLost) {
			cancel()
		}
		shown, last = texts, time.Now()
	}
}

// fail plans the next attempt or gives up.
func (w *Worker) fail(t *Turn, failure *llm.Error, now time.Time) {
	switch failure.Failure {
	case llm.Refused:
		t.stop(&drafting.Problem{Kind: drafting.RefusedByModel, Message: "The model declined to write this. Change the text to continue."})
		return
	case llm.Rejected:
		t.stop(&drafting.Problem{Kind: drafting.APIRejected, Message: failure.Reason, CanRetry: true})
		return
	}
	retries := len(w.timing.RetryDelays)
	t.failures++
	if t.failures > retries {
		problem := noValidAnswer()
		if failure.Failure == llm.Unavailable {
			problem = &drafting.Problem{
				Kind:     drafting.APIUnavailable,
				Message:  fmt.Sprintf("The AI service gave no answer in %d attempts.", retries+1),
				CanRetry: true,
			}
		}
		t.stop(problem)
		return
	}
	next := now.Add(max(w.timing.RetryDelays[t.failures-1], failure.RetryAfter))
	t.end(Retrying)
	t.dueAt = &next
	t.Retry = &Retry{Reason: failure.Reason, Attempt: t.failures, MaxAttempts: retries, NextAttemptAt: next}
}

func noValidAnswer() *drafting.Problem {
	return &drafting.Problem{
		Kind:     drafting.NoValidAnswer,
		Message:  "The AI service gave no usable answer after several attempts.",
		CanRetry: true,
	}
}

// end leaves the state of an attempt behind. What it streamed is removed.
func (t *Turn) end(status Status) {
	t.Status, t.Content, t.Checks, t.Retry, t.Problem = status, nil, nil, nil, nil
	t.dueAt, t.leased = nil, false
}

func (t *Turn) stop(problem *drafting.Problem) {
	t.end(Stopped)
	if problem.Conditions == nil {
		problem.Conditions = []string{}
	}
	t.Problem = problem
}

// safeError describes an error without the values of a query, which contain
// briefs and messages. pgx quotes them when it cannot encode them.
func safeError(err error) string {
	var server *pgconn.PgError
	var connect *pgconn.ConnectError
	switch {
	case errors.As(err, &server):
		return "PostgreSQL error " + server.Code
	case errors.As(err, &connect):
		return "cannot connect to PostgreSQL"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "timed out or cancelled"
	}
	return fmt.Sprintf("%T", err)
}
