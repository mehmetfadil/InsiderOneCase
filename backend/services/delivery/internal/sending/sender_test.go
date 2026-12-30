package sending

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/delivery/migrations"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/mock-provider/provider"
)

// fakeProvider is the mock provider with a record of its requests.
type fakeProvider struct {
	url   string
	store *provider.Store

	mu       sync.Mutex
	requests []request
}

type request struct {
	key string
	at  time.Time
}

// startProvider runs the mock provider. If before is not nil, it sees each
// request first, numbered from 1, and returns true if it has answered it.
func startProvider(t *testing.T, faults provider.Faults, before func(n int, w http.ResponseWriter) bool) *fakeProvider {
	t.Helper()
	store, err := provider.OpenStore(filepath.Join(t.TempDir(), "keys"))
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeProvider{store: store}
	handler := provider.Handler(store, faults)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.requests = append(p.requests, request{r.Header.Get("Idempotency-Key"), time.Now()})
		n := len(p.requests)
		p.mu.Unlock()
		if before == nil || !before(n, w) {
			handler.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(func() { server.Close(); store.Close() })
	p.url = server.URL
	return p
}

func (p *fakeProvider) seen() []request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]request(nil), p.requests...)
}

func answer(status int) func(int, http.ResponseWriter) bool {
	return func(_ int, w http.ResponseWriter) bool { w.WriteHeader(status); return true }
}

// newSender has the default number of attempts, with short waits.
func newSender(db *pgxpool.Pool, url string) *Sender {
	ms := time.Millisecond
	s := New(db, url, []time.Duration{20 * ms, 30 * ms, 40 * ms, 50 * ms, 60 * ms})
	s.lease = 2 * time.Second
	s.consentWait = 300 * ms
	return s
}

func run(t *testing.T, s *Sender) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	var running sync.WaitGroup
	running.Go(func() { s.Run(ctx) })
	t.Cleanup(func() { stop(); running.Wait() })
}

func execute(t *testing.T, db *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// addMessages stores one SMS for each of the users 1 to n, who all consent.
func addMessages(t *testing.T, db *pgxpool.Pool, n int) {
	t.Helper()
	execute(t, db, `INSERT INTO consents SELECT id, 'sms', true, 1 FROM generate_series(1, $1::int) id`, n)
	execute(t, db, `
		INSERT INTO messages (campaign_id, channel, user_id, recipient, subject, body)
		SELECT 1, 'sms', id, '+900000000001', '', 'Hi' FROM generate_series(1, $1::int) id`, n)
}

func waitUntilDone(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	testenv.Eventually(t, "every message has a final status", func() bool {
		return testenv.Count(t, db, `SELECT count(*) FROM messages WHERE status = 'pending'`) == 0
	})
	expectEvents(t, db)
}

// expectEvents checks that every finished message has exactly one event, which
// says what the message says.
func expectEvents(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	const finished = `SELECT id, campaign_id, channel, status, reason, status_version FROM messages WHERE status <> 'pending' ORDER BY id`
	rows, _ := db.Query(context.Background(), finished)
	want, err := pgx.CollectRows(rows, pgx.RowToStructByPos[events.MessageStatus])
	if err != nil {
		t.Fatal(err)
	}
	rows, _ = db.Query(context.Background(),
		`SELECT payload FROM outbox WHERE routing_key = $1 ORDER BY (payload->>'message_id')::bigint`, events.MessageStatusKey)
	got, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (events.MessageStatus, error) {
		var payload []byte
		if err := row.Scan(&payload); err != nil {
			return events.MessageStatus{}, err
		}
		return events.ParseMessageStatus(payload)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("events differ from the messages:\n%+v\nwant:\n%+v", got, want)
	}
}

// expect checks the result of the only message.
func expect(t *testing.T, db *pgxpool.Pool, status, reason string, attempts int) {
	t.Helper()
	waitUntilDone(t, db)
	var gotStatus, gotReason string
	var gotAttempts int
	if err := db.QueryRow(context.Background(), `SELECT status, reason, attempts FROM messages`).
		Scan(&gotStatus, &gotReason, &gotAttempts); err != nil {
		t.Fatal(err)
	}
	if gotStatus != status || gotReason != reason || gotAttempts != attempts {
		t.Errorf("got %s (%s) after %d attempts, want %s (%s) after %d", gotStatus, gotReason, gotAttempts, status, reason, attempts)
	}
}

func expectRequests(t *testing.T, p *fakeProvider, want int) {
	t.Helper()
	requests := p.seen()
	if len(requests) != want {
		t.Errorf("%d requests, want %d", len(requests), want)
	}
	for _, r := range requests {
		if r.key != "1:sms:1" {
			t.Errorf("key %q, want the same for every attempt", r.key)
		}
	}
}

func TestReplicasSendEachMessageOnce(t *testing.T) {
	const users = 300
	db := testenv.Database(t, migrations.FS)
	p := startProvider(t, provider.Faults{TemporaryError: 10, Drop: 20, Delay: 10, MaxDelay: 600 * time.Millisecond}, nil)
	addMessages(t, db, users)
	for range 4 {
		s := newSender(db, p.url)
		s.client.Timeout = 300 * time.Millisecond
		s.retryDelays = append(s.retryDelays, s.retryDelays...) // so that none runs out of attempts
		run(t, s)
	}
	waitUntilDone(t, db)

	if n := testenv.Count(t, db, `SELECT count(*) FROM messages WHERE status = 'sent'`); n != users {
		t.Errorf("%d messages sent, want %d", n, users)
	}
	// More requests would mean that some were made without a slot and a consent check.
	if requests, attempts := len(p.seen()), testenv.Count(t, db, `SELECT sum(attempts) FROM messages`); requests > attempts {
		t.Errorf("%d requests for %d recorded attempts", requests, attempts)
	}
	accepted := p.store.Accepted()
	if len(accepted) != users {
		t.Errorf("%d keys accepted for %d messages", len(accepted), users)
	}
	for key, n := range accepted {
		if n != 1 {
			t.Errorf("key %s accepted %d times", key, n)
		}
	}
}

func TestCrashAfterAcceptanceDoesNotSendTwice(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	crashing, err := pgxpool.New(context.Background(), db.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	p := startProvider(t, provider.Faults{}, func(n int, _ http.ResponseWriter) bool {
		if n == 1 {
			crashing.Close() // the first replica cannot store the result
		}
		return false
	})
	addMessages(t, db, 1)
	run(t, newSender(crashing, p.url))
	testenv.Eventually(t, "message accepted", func() bool { return p.store.Known("1:sms:1") })
	run(t, newSender(db, p.url))

	expect(t, db, "sent", "", 2)
	expectRequests(t, p, 2)
	if n := p.store.Accepted()["1:sms:1"]; n != 1 {
		t.Errorf("accepted %d times", n)
	}
}

func TestReplicasShareTheRateLimitAndThePause(t *testing.T) {
	const users, before429 = 250, 100
	db := testenv.Database(t, migrations.FS)
	var pausedAt time.Time
	p := startProvider(t, provider.Faults{}, func(n int, w http.ResponseWriter) bool {
		if n != before429 {
			return false
		}
		pausedAt = time.Now()
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	addMessages(t, db, users)
	for range 4 {
		run(t, newSender(db, p.url))
	}
	waitUntilDone(t, db)

	requests := p.seen()
	// On a busy machine, a request can be cut off at the end of its slot and retried.
	if attempts := testenv.Count(t, db, `SELECT sum(attempts) FROM messages`); len(requests) < users+1 || len(requests) > attempts+1 {
		t.Fatalf("%d requests for %d messages, %d recorded attempts and one 429", len(requests), users, attempts)
	}
	const slots = 30
	const least = slots*slotInterval - slotTolerance - 30*time.Millisecond // for a busy machine
	for i := slots; i < len(requests); i++ {
		if took := requests[i].at.Sub(requests[i-slots].at); took < least {
			t.Fatalf("requests %d to %d took %s, want at least %s", i-slots+1, i+1, took, least)
		}
	}
	for i, r := range requests {
		// Requests that were already on their way when the 429 came are fine.
		if since := r.at.Sub(pausedAt); since > 300*time.Millisecond && since < time.Second {
			t.Errorf("request %d arrived %s after the 429", i+1, since)
		}
	}
}

func TestSlotsAreNotUsedLateOrAfterAPause(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	s := newSender(db, "http://unused")
	addMessages(t, db, 1)
	take := func() message {
		t.Helper()
		execute(t, db, `UPDATE messages SET next_attempt_at = now()`)
		messages, err := s.claim(t.Context(), events.ChannelSMS, 1, 0)
		if err != nil || len(messages) != 1 {
			t.Fatalf("took %d messages, %v", len(messages), err)
		}
		return messages[0]
	}
	begins := func(m message) bool {
		t.Helper()
		ok, err := s.begin(t.Context(), m)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if m := take(); !begins(m) {
		t.Fatal("a slot cannot be used in time")
	}
	m := take()
	time.Sleep(m.Slot.Sub(m.Now) + slotTolerance + 5*time.Millisecond)
	if begins(m) {
		t.Error("a slot was used late")
	}

	m = take()
	noPause := time.Duration(0)
	if err := s.record(message{Channel: events.ChannelSMS}, result{Pause: &noPause}); err != nil {
		t.Fatal(err)
	}
	m.Slot = time.Now().Add(time.Minute) // certainly not late
	if begins(m) {
		t.Error("a slot from before a pause was used")
	}
}

func TestShorterRetryAfterDoesNotShortenAPause(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	s := newSender(db, "http://unused")
	for _, pause := range []time.Duration{time.Minute, time.Second} {
		if err := s.record(message{Channel: events.ChannelSMS}, result{Pause: &pause}); err != nil {
			t.Fatal(err)
		}
	}
	if n := testenv.Count(t, db, `SELECT count(*) FROM channels WHERE paused_until > now() + interval '50 s'`); n != 1 {
		t.Errorf("%d channels paused for a minute, want only sms", n)
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, test := range []struct {
		value, date string
		want        time.Duration
	}{
		{"7", "", 7 * time.Second},
		{"0", "", 0},
		{"99999999999999999999", "", maxRetryAfter},
		{"Fri, 02 Jan 2026 03:04:15 GMT", "", 10 * time.Second},
		// The provider's clock is a minute ahead.
		{"Fri, 02 Jan 2026 03:05:15 GMT", "Fri, 02 Jan 2026 03:05:05 GMT", 10 * time.Second},
		{"Fri, 02 Jan 2026 03:04:00 GMT", "", 0},
		{"", "", defaultRetryAfter},
		{"-3", "", defaultRetryAfter},
		{"soon", "", defaultRetryAfter},
	} {
		header := http.Header{"Retry-After": {test.value}, "Date": {test.date}}
		if got := retryAfter(header, now); got != test.want {
			t.Errorf("Retry-After %q: %s, want %s", test.value, got, test.want)
		}
	}
}

func TestRateLimitedAttemptsDoNotUseUpRetries(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	p := startProvider(t, provider.Faults{}, func(n int, w http.ResponseWriter) bool {
		if n > 8 {
			return false
		}
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	addMessages(t, db, 1)
	run(t, newSender(db, p.url))
	expect(t, db, "sent", "", 1)
	expectRequests(t, p, 9)
}

func TestConsentIsCheckedBeforeEveryAttempt(t *testing.T) {
	for name, test := range map[string]struct {
		respond func(http.ResponseWriter)
		reason  string
	}{
		"known outcome":   {func(w http.ResponseWriter) { w.WriteHeader(http.StatusServiceUnavailable) }, events.ReasonConsentWithdrawn},
		"unknown outcome": {func(http.ResponseWriter) { panic(http.ErrAbortHandler) }, events.ReasonConsentWithdrawnOutcomeUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			db := testenv.Database(t, migrations.FS)
			p := startProvider(t, provider.Faults{}, func(_ int, w http.ResponseWriter) bool {
				if _, err := db.Exec(context.Background(), `UPDATE consents SET granted = false, version = 2`); err != nil {
					t.Error(err)
				}
				test.respond(w)
				return true
			})
			addMessages(t, db, 1)
			run(t, newSender(db, p.url))
			expect(t, db, "skipped", test.reason, 1)
			expectRequests(t, p, 1)
		})
	}
}

func TestConsentIsCheckedAgainAfterTheMessageIsTaken(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	s := newSender(db, "http://unused")
	addMessages(t, db, 1)
	messages, err := s.claim(t.Context(), events.ChannelSMS, 1, 0)
	if err != nil || len(messages) != 1 {
		t.Fatalf("took %d messages, %v", len(messages), err)
	}
	messages[0].Slot = time.Now().Add(time.Minute) // certainly not late
	execute(t, db, `UPDATE consents SET granted = false`)
	if ok, err := s.begin(t.Context(), messages[0]); ok || err != nil {
		t.Errorf("sending without consent: %v, %v", ok, err)
	}
}

func TestMissingConsentRecord(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	p := startProvider(t, provider.Faults{}, nil)
	addMessages(t, db, 2)
	execute(t, db, `DELETE FROM consents`)
	run(t, newSender(db, p.url))
	testenv.Eventually(t, "first check", func() bool {
		return testenv.Count(t, db, `SELECT min(consent_checks) FROM messages`) >= 1
	})
	execute(t, db, `INSERT INTO consents VALUES (2, 'sms', true, 1)`)
	waitUntilDone(t, db)

	if n := testenv.Count(t, db, `SELECT count(*) FROM messages
		WHERE user_id = 1 AND status = 'skipped' AND reason = $1 AND consent_checks = 3`, events.ReasonNoConsentRecord); n != 1 {
		t.Error("the message without a record was not skipped after 3 checks")
	}
	if n := testenv.Count(t, db, `SELECT count(*) FROM messages WHERE user_id = 2 AND status = 'sent'`); n != 1 {
		t.Error("the message whose record came late was not sent")
	}
	if n := len(p.seen()); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

func TestTemporaryErrorsUseUpTheRetries(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	p := startProvider(t, provider.Faults{TemporaryError: 100}, nil)
	addMessages(t, db, 1)
	s := newSender(db, p.url)
	run(t, s)
	expect(t, db, "failed", events.ReasonRetriesExhausted, 6)
	expectRequests(t, p, 6)
	requests := p.seen()
	for i, delay := range s.retryDelays {
		if waited := requests[i+1].at.Sub(requests[i].at); waited < delay {
			t.Errorf("retry %d came after %s, want at least %s", i+1, waited, delay)
		}
	}
}

func TestPermanentErrorIsNotRetried(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	p := startProvider(t, provider.Faults{}, nil)
	addMessages(t, db, 1)
	execute(t, db, `UPDATE messages SET recipient = '12'`)
	run(t, newSender(db, p.url))
	expect(t, db, "failed", events.ReasonPermanentError, 1)
	expectRequests(t, p, 1)
}

func TestTimeLimit(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	p := startProvider(t, provider.Faults{}, func(_ int, w http.ResponseWriter) bool {
		w.Header().Set("Retry-After", "3600")
		return answer(http.StatusTooManyRequests)(0, w)
	})
	addMessages(t, db, 1)
	s := newSender(db, p.url)
	s.maxAge = 500 * time.Millisecond
	run(t, s)
	expect(t, db, "failed", events.ReasonTimeLimitReached, 0) // although the channel is still paused
	expectRequests(t, p, 1)
}

func TestUnknownOutcome(t *testing.T) {
	for name, fault := range map[string]func(n int, w http.ResponseWriter) bool{
		"timeout":            func(int, http.ResponseWriter) bool { time.Sleep(200 * time.Millisecond); return true },
		"dropped connection": func(int, http.ResponseWriter) bool { panic(http.ErrAbortHandler) },
		"timeout, then errors": func(n int, w http.ResponseWriter) bool {
			if n == 1 {
				time.Sleep(200 * time.Millisecond)
			}
			return answer(http.StatusBadGateway)(n, w)
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := testenv.Database(t, migrations.FS)
			p := startProvider(t, provider.Faults{}, fault)
			addMessages(t, db, 1)
			s := newSender(db, p.url)
			s.client.Timeout = 100 * time.Millisecond
			run(t, s)
			expect(t, db, "failed", events.ReasonOutcomeUnknown, 6)
			expectRequests(t, p, 6)
		})
	}

	t.Run("no connection at all is known", func(t *testing.T) {
		db := testenv.Database(t, migrations.FS)
		addMessages(t, db, 1)
		run(t, newSender(db, "http://127.0.0.1:1"))
		expect(t, db, "failed", events.ReasonRetriesExhausted, 6)
	})
}

func TestStaleReplicaDoesNotOverwriteANewerResult(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	s := newSender(db, "http://unused")
	addMessages(t, db, 1)
	var taken [2]message
	for i := range taken {
		execute(t, db, `UPDATE messages SET next_attempt_at = now()`) // the lease is over
		messages, err := s.claim(t.Context(), events.ChannelSMS, 1, 0)
		if err != nil || len(messages) != 1 {
			t.Fatalf("took %d messages, %v", len(messages), err)
		}
		taken[i] = messages[0]
	}
	if ok, err := s.begin(t.Context(), taken[0]); ok || err != nil {
		t.Errorf("the stale replica may send: %v, %v", ok, err)
	}
	if err := s.record(taken[0], result{Status: events.StatusFailed, Reason: "stale"}); err != nil {
		t.Fatal(err)
	}
	if n := testenv.Count(t, db, `SELECT count(*) FROM messages WHERE status = 'pending'`); n != 1 {
		t.Error("the stale replica stored its result while a newer one works on the message")
	}
	if err := s.record(taken[1], result{Status: events.StatusSent, Counted: true}); err != nil {
		t.Fatal(err)
	}
	expect(t, db, "sent", "", 1)
}

func TestStatusAndEventAreSavedTogether(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	s := newSender(db, "http://unused")
	addMessages(t, db, 2)
	execute(t, db, `UPDATE messages SET attempts = 100 WHERE user_id = 2`) // for settle
	taken, err := s.claim(t.Context(), events.ChannelSMS, 1, 0)
	if err != nil || len(taken) != 1 {
		t.Fatalf("took %d messages, %v", len(taken), err)
	}
	execute(t, db, `ALTER TABLE outbox ADD CONSTRAINT broken CHECK (false)`)
	if s.record(taken[0], result{Status: events.StatusSent}) == nil || s.settle(t.Context()) == nil {
		t.Error("no error although the event was not saved")
	}
	if n := testenv.Count(t, db, `SELECT count(*) FROM messages WHERE status = 'pending'`); n != 2 {
		t.Errorf("%d messages pending, want 2: a status was saved without its event", n)
	}
}

func TestShutdownStoresTheRunningAttempt(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	arrived := make(chan struct{})
	p := startProvider(t, provider.Faults{}, func(int, http.ResponseWriter) bool {
		close(arrived)
		time.Sleep(300 * time.Millisecond)
		return false
	})
	addMessages(t, db, 1)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { newSender(db, p.url).Run(ctx); close(done) }()
	<-arrived
	stop()
	<-done
	expect(t, db, "sent", "", 1)
}

func TestUnreachableProviderDoesNotHoldRequestsBack(t *testing.T) {
	// No machine has an address of this network, so nothing answers.
	s := newSender(nil, "http://192.0.2.1:8080")
	began := time.Now()
	if r := s.send(message{}, began); r.Status != "" || r.Unknown {
		t.Errorf("got %+v, want a retry with a known outcome", r)
	}
	if took := time.Since(began); took > slotTolerance+30*time.Millisecond {
		t.Errorf("gave up after %s, long after the end of the slot", took)
	}
}

func TestRetriesDoNotWaitBehindNewMessages(t *testing.T) {
	const users = 200
	db := testenv.Database(t, migrations.FS)
	p := startProvider(t, provider.Faults{}, func(n int, w http.ResponseWriter) bool {
		return n == 1 && answer(http.StatusServiceUnavailable)(n, w)
	})
	addMessages(t, db, users)
	run(t, newSender(db, p.url))
	waitUntilDone(t, db)
	requests := p.seen()
	for i, r := range requests[1:] {
		if r.key == requests[0].key {
			if i > users/2 {
				t.Errorf("the retry was request %d of %d", i+2, len(requests))
			}
			return
		}
	}
	t.Error("no retry")
}

func TestTakingMessagesDoesNotReadTheWholeBacklog(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	s := newSender(db, "http://unused")
	addMessages(t, db, 20_000)
	execute(t, db, `UPDATE messages SET next_attempt_at = now() - interval '1 ms' * id`)
	execute(t, db, `VACUUM ANALYZE messages, consents`)
	rows, _ := db.Query(t.Context(), "EXPLAIN (ANALYZE, FORMAT JSON) "+claimSQL,
		events.ChannelSMS, s.maxAttempts(), s.maxAge, claimSize, slotInterval, s.lease, time.Duration(0))
	plan, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, match := range regexp.MustCompile(`"Actual Rows": ([0-9]+)`).FindAllStringSubmatch(plan, -1) {
		if n, _ := strconv.Atoi(match[1]); n > 1000 {
			t.Fatalf("a step read %d rows to take %d messages:\n%s", n, claimSize, plan)
		}
	}
}

// hooks runs functions around the queries of a pool.
type hooks struct{ before, after func(sql string) }

type sqlKey struct{}

func (h hooks) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if h.before != nil {
		h.before(data.SQL)
	}
	return context.WithValue(ctx, sqlKey{}, data.SQL)
}

func (h hooks) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if h.after != nil {
		h.after(ctx.Value(sqlKey{}).(string))
	}
}

// hookedPool opens a second pool for the database of db.
func hookedPool(t *testing.T, db *pgxpool.Pool, h hooks) *pgxpool.Pool {
	t.Helper()
	config := db.Config()
	config.ConnConfig.Tracer = h
	config.MaxConns = 5 // as in docker-compose.yml
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestFrozenReplicaDoesNotBlockTheChannel(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	paused := false
	frozen := newSender(hookedPool(t, db, hooks{after: func(sql string) {
		if !strings.Contains(sql, "SET paused_until") {
			return
		}
		paused = true
		// This replica now does nothing more. Another one needs the channel row.
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if _, err := db.Exec(ctx, `UPDATE channels SET next_slot = next_slot`); err != nil {
			t.Errorf("the channel is blocked: %v", err)
		}
	}}), "http://unused")
	pause := time.Second
	if err := frozen.record(message{Channel: events.ChannelSMS}, result{Pause: &pause}); err != nil {
		t.Fatal(err)
	}
	if !paused {
		t.Error("the pause was not stored")
	}
}

func TestSlowDatabaseDoesNotStopTheSending(t *testing.T) {
	const users = 40
	for _, latency := range []time.Duration{12 * time.Millisecond, 60 * time.Millisecond} {
		t.Run(latency.String(), func(t *testing.T) {
			db := testenv.Database(t, migrations.FS)
			travel := func(string) { time.Sleep(latency) }
			p := startProvider(t, provider.Faults{}, nil)
			addMessages(t, db, users)
			run(t, newSender(hookedPool(t, db, hooks{travel, travel}), p.url))
			waitUntilDone(t, db)
			if n := testenv.Count(t, db, `SELECT count(*) FROM messages WHERE status = 'sent' AND attempts = 1`); n < users*8/10 {
				// Not all of them: on a busy machine, single requests miss their slot.
				t.Errorf("%d of %d messages sent at the first attempt", n, users)
			}
		})
	}
}

func TestLateAnswerIsNotFollowedByARequest(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	addMessages(t, db, 1)
	s := newSender(hookedPool(t, db, hooks{after: func(sql string) {
		if strings.Contains(sql, "attempts = attempts + 1") {
			time.Sleep(200 * time.Millisecond) // longer than until the end of the slot
		}
	}}), "http://unused")
	messages, err := s.claim(t.Context(), events.ChannelSMS, 1, 50*time.Millisecond)
	if err != nil || len(messages) != 1 {
		t.Fatalf("took %d messages, %v", len(messages), err)
	}
	if ready, err := s.prepare(t.Context(), messages[0], s.timing.local(messages[0].Slot)); ready || err != nil {
		t.Errorf("sending too late: %v, %v", ready, err)
	}
	if n := s.timing.missed.Load(); n != 1 {
		t.Errorf("%d missed slots counted, want 1", n)
	}
	// Nothing was requested, so nothing is used up.
	if n := testenv.Count(t, db, `SELECT count(*) FROM messages WHERE status = 'pending' AND attempts = 0
		AND first_attempt_at IS NULL AND NOT outcome_unknown AND next_attempt_at <= now()`); n != 1 {
		t.Error("the message was not given back unchanged")
	}
}

func TestClockUsesTheFastestAnswer(t *testing.T) {
	timing := newTiming()
	database := func() time.Time { return time.Now().Add(time.Hour).Round(0) } // an hour ahead
	late := database()
	time.Sleep(30 * time.Millisecond)
	timing.sawClock(late)
	timing.sawClock(database())
	timing.sawClock(late)
	if off := time.Until(timing.local(database())); off.Abs() > 10*time.Millisecond {
		t.Errorf("the clock is off by %s", off)
	}
}
