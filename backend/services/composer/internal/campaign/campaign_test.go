package campaign

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/drafting"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/llm"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/migrations"
)

var ctx = context.Background()

const testBrief = "Remind people in Ankara about 20% off."

var fast = Timing{
	RetryDelays: []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond},
	Poll:        5 * time.Millisecond,
	Lease:       10 * time.Second,
}

// model answers like the mock, unless the test decides otherwise for a call.
type model struct {
	mu       sync.Mutex
	requests []llm.Request
	// instead returns an error or waits. A nil result means a normal answer.
	instead func(ctx context.Context, call int, request llm.Request) error
	// streamed can hold up an answer after each word.
	streamed func(soFar string)
}

func (m *model) Complete(ctx context.Context, request llm.Request, received func(string)) (string, error) {
	m.mu.Lock()
	m.requests = append(m.requests, request)
	call := len(m.requests)
	m.mu.Unlock()
	if m.instead != nil {
		if err := m.instead(ctx, call, request); err != nil {
			return "", err
		}
	}
	// Not with ctx, so that an answer can come after a cancellation.
	return llm.Mock{}.Complete(context.Background(), request, func(soFar string) {
		if received == nil {
			return
		}
		received(soFar)
		if m.streamed != nil {
			m.streamed(soFar)
		}
	})
}

func (m *model) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

type fixture struct {
	actions
	t     *testing.T
	model *model
}

func setup(t *testing.T, instead func(ctx context.Context, call int, request llm.Request) error) fixture {
	t.Helper()
	db := testenv.Database(t, migrations.FS)
	for i, p := range []audience.User{
		{FirstName: "Al", City: "Ankara", SMSConsent: true, EmailConsent: true},
		{FirstName: "Abdurrahmangazi", City: "Ankara", SMSConsent: true},
		{FirstName: "Muhammedabdullah", City: "Ankara"}, // no consent
		{FirstName: "Can", City: "Bursa", SMSConsent: true, EmailConsent: true},
	} {
		p.LastName, p.Email, p.Phone = "Test", fmt.Sprintf("p%d@example.com", i), fmt.Sprintf("+90000000000%d", i)
		if _, err := audience.StoreUser(ctx, db, p); err != nil {
			t.Fatal(err)
		}
	}
	return fixture{actions{store{db}}, t, &model{instead: instead}}
}

// start runs a replica until the test ends or stop is called.
func (f fixture) start(timing Timing) (stop func()) {
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		NewWorker(f.store.db, f.model, timing).Run(workerCtx)
		close(done)
	}()
	stop = func() { cancel(); <-done }
	f.t.Cleanup(stop)
	return stop
}

func (f fixture) must(c *Campaign, err error) *Campaign {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

func (f fixture) refused(want string, err error) {
	f.t.Helper()
	var refused *actionError
	if !errors.As(err, &refused) || refused.code != want {
		f.t.Errorf("got %v, want %s", err, want)
	}
}

// settled waits until nothing is in progress any more.
func (f fixture) settled(id int64) *Campaign {
	f.t.Helper()
	var c *Campaign
	testenv.Eventually(f.t, "the attempt ends", func() bool {
		c = f.must(f.store.get(ctx, id))
		return !c.last().working()
	})
	return c
}

func (f fixture) waitFor(id int64, status Status) *Campaign {
	f.t.Helper()
	var c *Campaign
	testenv.Eventually(f.t, string(status), func() bool {
		c = f.must(f.store.get(ctx, id))
		return c.last().Status == status
	})
	return c
}

func unavailable(context.Context, int, llm.Request) error {
	return &llm.Error{Failure: llm.Unavailable, Reason: "down"}
}

func TestDraft(t *testing.T) {
	f := setup(t, nil)
	f.start(fast)
	c := f.settled(f.must(f.create(ctx, testBrief)).ID)
	turn := c.last()
	if c.Status != Draft || turn.Status != Ready || turn.Content == nil || turn.Problem != nil {
		t.Fatalf("got %+v", turn)
	}
	if turn.Segment.Matched != 3 || turn.Segment.Recipients != (audience.Recipients{SMS: 2, Email: 1}) {
		t.Errorf("segment: %+v", turn.Segment)
	}
	if !strings.Contains(turn.Content.SMS, "20% off") || len(turn.Checks.ChangedValues) != 0 {
		t.Errorf("content: %+v, checks: %+v", turn.Content, turn.Checks)
	}
	// Muhammedabdullah has a longer name, but did not agree to SMS.
	if longest := turn.Checks.SMS.Longest; longest == nil || longest.FirstName != "Abdurrahmangazi" {
		t.Errorf("longest: %+v", longest)
	}
	if list, err := f.store.list(ctx); err != nil || len(list) != 1 || list[0].Status != Draft || list[0].Recipients.SMS != 2 {
		t.Errorf("list: %+v, %v", list, err)
	}
}

func TestEveryTurnIsProcessedOnce(t *testing.T) {
	f := setup(t, nil)
	const campaigns = 30
	var ids []int64
	for range campaigns {
		ids = append(ids, f.must(f.create(ctx, testBrief)).ID)
	}
	for range 3 {
		f.start(fast)
	}
	for _, id := range ids {
		if c := f.settled(id); c.Status != Draft {
			t.Errorf("campaign %d is %s", id, c.Status)
		}
	}
	if calls := f.model.calls(); calls != 2*campaigns {
		t.Errorf("%d calls, want %d", calls, 2*campaigns)
	}
}

func TestRetries(t *testing.T) {
	// The segment fails twice and the messages five times: each has its own retries.
	f := setup(t, func(_ context.Context, call int, _ llm.Request) error {
		if call <= 2 || call >= 4 && call <= 8 {
			return llm.InvalidAnswer("wrong")
		}
		return nil
	})
	f.start(fast)
	c := f.settled(f.must(f.create(ctx, testBrief)).ID)
	if c.Status != Draft || f.model.calls() != 9 {
		t.Errorf("%s after %d calls", c.Status, f.model.calls())
	}
	segments := 0
	for _, r := range f.model.requests {
		if r.Task == llm.TaskSegment {
			segments++
		}
	}
	if segments != 3 {
		t.Errorf("the audience was asked for %d times, want 3", segments)
	}
}

func TestPanicIsAFailedAttempt(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)

	f := setup(t, func(_ context.Context, call int, _ llm.Request) error {
		if call != 2 {
			panic("secret " + testBrief)
		}
		return nil
	})
	stop := f.start(fast)
	c := f.settled(f.must(f.create(ctx, testBrief)).ID)
	stop()
	// One failed attempt for the audience, six for the messages.
	if problem := c.last().Problem; c.Status != Stopped || problem == nil || problem.Kind != drafting.NoValidAnswer || f.model.calls() != 8 {
		t.Errorf("%s, %+v after %d calls", c.Status, problem, f.model.calls())
	}
	if text := logs.String(); !strings.Contains(text, "panicked") || strings.Contains(text, "secret") || strings.Contains(text, "20% off") {
		t.Errorf("logs: %s", text)
	}
}

func TestGivingUpAndTryingAgain(t *testing.T) {
	f := setup(t, unavailable)
	f.start(fast)
	id := f.must(f.create(ctx, testBrief)).ID
	c := f.settled(id)
	if problem := c.last().Problem; c.Status != Stopped || problem == nil || problem.Kind != drafting.APIUnavailable || !problem.CanRetry {
		t.Fatalf("got %+v", c.last().Problem)
	}
	if calls := f.model.calls(); calls != 6 {
		t.Errorf("%d calls, want 1 and 5 retries", calls)
	}
	f.must(f.retry(ctx, id))
	testenv.Eventually(t, "another 6 attempts", func() bool { return f.model.calls() == 12 })
	f.settled(id)
}

func TestNoRetry(t *testing.T) {
	for want, failure := range map[string]llm.Failure{drafting.RefusedByModel: llm.Refused, drafting.APIRejected: llm.Rejected} {
		f := setup(t, func(context.Context, int, llm.Request) error { return &llm.Error{Failure: failure, Reason: "no"} })
		f.start(fast)
		c := f.settled(f.must(f.create(ctx, testBrief)).ID)
		if problem := c.last().Problem; problem == nil || problem.Kind != want || f.model.calls() != 1 {
			t.Errorf("got %+v after %d calls, want %s", problem, f.model.calls(), want)
		}
	}
}

func TestWaitAndTryNow(t *testing.T) {
	// The API asks for a longer wait than the schedule.
	f := setup(t, func(_ context.Context, call int, _ llm.Request) error {
		if call == 1 {
			return &llm.Error{Failure: llm.Unavailable, Reason: "limited", RetryAfter: time.Hour}
		}
		return nil
	})
	stop := f.start(fast)
	id := f.must(f.create(ctx, testBrief)).ID
	c := f.waitFor(id, Retrying)
	retry := c.last().Retry
	if retry == nil || retry.Attempt != 1 || retry.MaxAttempts != 5 || time.Until(retry.NextAttemptAt) < 50*time.Minute {
		t.Errorf("retry: %+v", retry)
	}
	if summary := c.Summary(); summary.Status != Retrying || summary.NextAttemptAt == nil {
		t.Errorf("summary: %+v", summary)
	}
	// The wait survives a restart.
	stop()
	f.start(fast)
	time.Sleep(50 * time.Millisecond)
	if calls := f.model.calls(); calls != 1 {
		t.Fatalf("%d calls during the wait", calls)
	}
	f.must(f.retry(ctx, id))
	if c := f.settled(id); c.Status != Draft {
		t.Errorf("got %s", c.Status)
	}
}

func TestShutdownIsNotAFailedAttempt(t *testing.T) {
	started := make(chan struct{})
	f := setup(t, func(ctx context.Context, call int, _ llm.Request) error {
		if call == 1 {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		return llm.InvalidAnswer("wrong")
	})
	stop := f.start(fast)
	id := f.must(f.create(ctx, testBrief)).ID
	<-started
	stop()
	// Another replica takes over long before the lease of 10 seconds ends.
	f.start(fast)
	f.settled(id)
	if calls := f.model.calls(); calls != 1+6 {
		t.Errorf("%d calls, want the interrupted one and 6 attempts", calls)
	}
}

func TestLease(t *testing.T) {
	f := setup(t, nil)
	id := f.must(f.create(ctx, testBrief)).ID
	claim := func(lease time.Duration) *Campaign {
		t.Helper()
		c, err := f.store.claim(ctx, lease, 5)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	first := claim(time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	second := claim(time.Hour) // the first worker seems to have crashed
	if first == nil || second == nil || second.last().failures != 1 {
		t.Fatalf("claims: %+v, %+v", first, second)
	}
	if claim(time.Hour) != nil {
		t.Error("a third worker got the turn during the lease")
	}

	w := NewWorker(f.store.db, f.model, fast)
	if err := w.finish(ctx, id, first.last(), func(t *Turn, _ time.Time) { t.end(Ready) }); !errors.Is(err, errLeaseLost) {
		t.Errorf("the first worker saved its answer: %v", err)
	}
	if err := f.store.savePartial(ctx, id, first.last(), Content{}); !errors.Is(err, errLeaseLost) {
		t.Errorf("the first worker streamed text: %v", err)
	}
	if err := f.store.extend(ctx, id, first.last(), time.Hour); !errors.Is(err, errLeaseLost) {
		t.Errorf("the first worker kept the lease: %v", err)
	}
	if err := w.finish(ctx, id, second.last(), func(t *Turn, _ time.Time) { t.end(Ready) }); err != nil {
		t.Errorf("the second worker cannot save: %v", err)
	}
}

func TestCrashesEnd(t *testing.T) {
	f := setup(t, nil)
	id := f.must(f.create(ctx, testBrief)).ID
	for range 7 {
		if _, err := f.store.claim(ctx, 0, 5); err != nil {
			t.Fatal(err)
		}
	}
	if c := f.must(f.store.get(ctx, id)); c.Status != Stopped || c.last().Problem == nil {
		t.Errorf("still %s after 6 crashes", c.Status)
	}
}

func TestFollowUp(t *testing.T) {
	f := setup(t, nil)
	f.start(fast)
	first := f.settled(f.must(f.create(ctx, testBrief)).ID)
	c := f.settled(f.must(f.sendMessage(ctx, first.ID, first.Version, "Make it 30%")).ID)
	turn := c.last()
	if c.Status != Draft || !strings.Contains(turn.Content.SMS, "30%") || strings.Contains(turn.Content.SMS, "20%") {
		t.Errorf("content: %+v", turn.Content)
	}
	if changes := turn.Checks.ChangedValues; len(changes) != 2 || *changes[0].BriefValue != "20%" || *changes[0].TextValue != "30%" {
		t.Errorf("changed values: %+v", changes)
	}

	c = f.settled(f.must(f.sendMessage(ctx, c.ID, c.Version, "Send it to everyone")).ID)
	if turn := c.last(); !turn.AudienceChangeRefused || turn.Content != nil || turn.Segment != nil || turn.Status != Ready {
		t.Errorf("audience change: %+v", turn)
	}
	if c.CurrentDraft().ID != 2 || c.Turns[0].Segment.Matched != 3 || c.Status != Draft {
		t.Errorf("the draft or the audience changed: %+v", c.CurrentDraft())
	}

	c = f.settled(f.must(f.sendMessage(ctx, c.ID, c.Version, "Offer 50 dollars")).ID)
	if problem := c.last().Problem; problem == nil || problem.Kind != drafting.UnsupportedCurrency || c.CurrentDraft().ID != 2 {
		t.Errorf("other currency: %+v", problem)
	}
}

func TestCancelDuringTheCall(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	f := setup(t, func(_ context.Context, call int, _ llm.Request) error {
		if call == 3 {
			close(started)
			<-release // and then answers, although it was cancelled
		}
		return nil
	})
	f.start(fast)
	first := f.settled(f.must(f.create(ctx, testBrief)).ID)
	c := f.must(f.sendMessage(ctx, first.ID, first.Version, "Make it 30%"))
	<-started
	c = f.must(f.cancel(ctx, c.ID, c.Version))
	close(release)
	if c.last().Status != Cancelled || c.Status != Draft || c.CurrentDraft().ID != 1 {
		t.Fatalf("after the cancellation: %s, %+v", c.Status, c.last())
	}
	_, err := f.cancel(ctx, c.ID, c.Version)
	f.refused("invalid_request", err)

	c = f.settled(f.must(f.sendMessage(ctx, c.ID, c.Version, "Make it shorter")).ID)
	if cancelled := c.Turns[1]; cancelled.Status != Cancelled || cancelled.Content != nil {
		t.Errorf("the late answer was saved: %+v", cancelled)
	}
	if !strings.Contains(c.last().Content.SMS, "20%") {
		t.Errorf("content: %+v", c.last().Content)
	}
	if last := f.model.requests[f.model.calls()-1]; strings.Contains(string(last.Input), "Make it {{") {
		t.Errorf("the cancelled message was sent later: %s", last.Input)
	}
}

func TestCancelDuringTheWait(t *testing.T) {
	f := setup(t, func(_ context.Context, call int, _ llm.Request) error {
		if call == 3 {
			return &llm.Error{Failure: llm.Unavailable, RetryAfter: 200 * time.Millisecond}
		}
		return nil
	})
	f.start(fast)
	first := f.settled(f.must(f.create(ctx, testBrief)).ID)
	c := f.waitFor(f.must(f.sendMessage(ctx, first.ID, first.Version, "Make it 30%")).ID, Retrying)
	f.must(f.cancel(ctx, c.ID, c.Version))
	time.Sleep(300 * time.Millisecond)
	if calls := f.model.calls(); calls != 3 {
		t.Errorf("%d calls, want none after the cancellation", calls)
	}
}

func TestFailures(t *testing.T) {
	f := setup(t, func(_ context.Context, call int, r llm.Request) error {
		if call > 2 {
			return llm.InvalidAnswer("wrong")
		}
		return nil
	})
	f.start(fast)
	c := f.settled(f.must(f.create(ctx, testBrief)).ID)

	// After a failed follow-up the draft is still valid.
	c = f.settled(f.must(f.sendMessage(ctx, c.ID, c.Version, "Make it shorter")).ID)
	if c.last().Problem == nil || c.Status != Draft || c.CurrentDraft().ID != 1 {
		t.Errorf("after a follow-up: %s, %+v", c.Status, c.CurrentDraft())
	}
	// After a failed new brief it is not.
	c = f.settled(f.must(f.regenerate(ctx, c.ID, c.Version, "Remind people in Bursa.")).ID)
	if c.Status != Stopped || c.CurrentDraft() != nil || c.Title != "Remind people in Bursa." || c.Summary().Recipients != nil {
		t.Errorf("after a new brief: %+v", c)
	}
	_, err := f.saveContent(ctx, c.ID, c.Version, drafting.Texts{SMS: "a", EmailSubject: "b", EmailBody: "c"})
	f.refused("invalid_request", err)
	_, err = f.sendMessage(ctx, c.ID, c.Version, "Make it shorter")
	f.refused("invalid_request", err)
}

func TestEdit(t *testing.T) {
	f := setup(t, nil)
	f.start(fast)
	first := f.settled(f.must(f.create(ctx, testBrief)).ID)

	// 160 characters for Al, and more for Abdurrahmangazi.
	sms := "{{first_name}} 25% " + strings.Repeat("ş", 160-len("Al 25% "))
	c := f.must(f.saveContent(ctx, first.ID, first.Version, drafting.Texts{SMS: sms, EmailSubject: "Hi", EmailBody: "20% off"}))
	turn := c.last()
	if over := turn.Checks.SMS.OverLimit; len(over) != 1 || over[0].FirstName != "Abdurrahmangazi" {
		t.Errorf("over the limit: %+v", over)
	}
	if changes := turn.Checks.ChangedValues; len(changes) != 1 || changes[0].Channel != "sms" || *changes[0].BriefValue != "20%" || *changes[0].TextValue != "25%" {
		t.Errorf("changed values: %+v", changes)
	}
	if !turn.Content.Edited || c.Version != first.Version+1 {
		t.Errorf("got version %d, %+v", c.Version, turn.Content)
	}

	_, err := f.saveContent(ctx, c.ID, first.Version, drafting.Texts{SMS: "old"})
	f.refused("stale_version", err)
	_, err = f.regenerate(ctx, c.ID, first.Version, testBrief)
	f.refused("stale_version", err)
	_, err = f.saveContent(ctx, c.ID, c.Version, drafting.Texts{SMS: "a\x00b"})
	f.refused("invalid_request", err)

	if _, err := f.store.db.Exec(ctx, `UPDATE campaigns SET approved_at = now()`); err != nil {
		t.Fatal(err)
	}
	for name, action := range map[string]func() (*Campaign, error){
		"message":    func() (*Campaign, error) { return f.sendMessage(ctx, c.ID, c.Version, "Shorter") },
		"regenerate": func() (*Campaign, error) { return f.regenerate(ctx, c.ID, c.Version, testBrief) },
		"content":    func() (*Campaign, error) { return f.saveContent(ctx, c.ID, c.Version, drafting.Texts{SMS: "a"}) },
		"cancel":     func() (*Campaign, error) { return f.cancel(ctx, c.ID, c.Version) },
		"retry":      func() (*Campaign, error) { return f.retry(ctx, c.ID) },
	} {
		if _, err := action(); !errors.Is(err, errLocked) {
			t.Errorf("%s after the approval: %v", name, err)
		}
	}
}

func TestLogsContainNoTexts(t *testing.T) {
	var logs lockedBuffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)

	f := setup(t, func(_ context.Context, call int, _ llm.Request) error {
		if call == 1 {
			// What pgx says when it cannot encode a parameter.
			return errors.New(`failed to encode args[0]: "secretbrief 20%"`)
		}
		return llm.InvalidAnswer("wrong")
	})
	timing := fast
	timing.Lease = 100 * time.Millisecond // the first error leaves the lease behind
	f.start(timing)
	f.settled(f.must(f.create(ctx, "secretbrief: people in Ankara, 20% off")).ID)
	text := logs.String()
	if !strings.Contains(text, "could not be finished") || !strings.Contains(text, "an attempt of the model failed") {
		t.Errorf("the failures are not logged: %s", text)
	}
	for _, secret := range []string{"secretbrief", "Ankara", "20%"} {
		if strings.Contains(text, secret) {
			t.Errorf("%q is in the logs: %s", secret, text)
		}
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
