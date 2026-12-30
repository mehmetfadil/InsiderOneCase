package sending

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
)

const (
	// maxPerSecond is how many messages of a channel may reach the provider in
	// any second, from all replicas together.
	maxPerSecond = 100
	// slotTolerance is how late a slot may still be used.
	slotTolerance = 20 * time.Millisecond
	// networkJitter is how much longer one request may travel than another.
	networkJitter = 10 * time.Millisecond
	// slotInterval is the time between two send slots of a channel: 10.3 ms, which
	// gives about 97 messages per second. With 10 ms, a message that is late by the
	// tolerance and the jitter would arrive in the same second as the 100 after it.
	slotInterval = (time.Second + slotTolerance + networkJitter) / maxPerSecond

	claimSize = 10
	// maxWaiting limits the messages per channel that wait for their slot, so a
	// slow database does not get more work than it can do in time.
	maxWaiting = 2 * claimSize
	// maxInFlight limits the open requests per channel and replica when the
	// provider is slow.
	maxInFlight = 100
	// claimAhead leaves time to reserve new slots before the last one is used.
	claimAhead  = 50 * time.Millisecond
	idleWait    = 100 * time.Millisecond
	busyWait    = 10 * time.Millisecond
	missedWait  = 10 * time.Second // between warnings about missed slots
	settleWait  = time.Second
	errorWait   = time.Second
	dialTimeout = 100 * time.Millisecond

	consentChecks = 3

	statusSent   = "sent"
	statusFailed = "failed"

	reasonNoConsent = "no consent"
	// An earlier attempt may have reached the user before the consent was withdrawn.
	reasonNoConsentUnknown = "no consent, earlier attempt outcome unknown"
	reasonNoRecord         = "no consent record"
	reasonUnknown          = "outcome unknown"
	reasonAttempts         = "all attempts failed"
	reasonTime             = "time limit reached"

	defaultRetryAfter = 5 * time.Second
	maxRetryAfter     = 24 * time.Hour
)

// Sender sends the stored messages. Any number of replicas can run one.
type Sender struct {
	db          *pgxpool.Pool
	client      *http.Client
	url         string
	retryDelays []time.Duration
	maxAge      time.Duration // from the first attempt
	lease       time.Duration // how long a replica keeps a message it has taken
	consentWait time.Duration
	timing      *timing
}

// New creates a sender for the provider at baseURL. A message gets one attempt
// plus one for each retry delay.
func New(db *pgxpool.Pool, baseURL string, retryDelays []time.Duration) *Sender {
	const timeout = 5 * time.Second
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 2 * maxInFlight
	// While the provider is unreachable, connections that are still being opened
	// must not pile up. Requests stop waiting for them even earlier, see send.
	transport.DialContext = (&net.Dialer{Timeout: dialTimeout}).DialContext
	return &Sender{
		db: db,
		client: &http.Client{
			Transport: transport,
			Timeout:   timeout,
			// A redirect would be a second request without a slot.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		url:         strings.TrimSuffix(baseURL, "/") + "/messages",
		retryDelays: retryDelays,
		maxAge:      30 * time.Minute,
		// Longer than an attempt can take, including storing its result.
		lease:       timeout + databaseTimeout + 5*time.Second,
		consentWait: 5 * time.Second,
		timing:      newTiming(),
	}
}

func (s *Sender) maxAttempts() int { return 1 + len(s.retryDelays) }

// Run sends until ctx is done and then waits for the running requests.
func (s *Sender) Run(ctx context.Context) {
	var loops sync.WaitGroup
	for _, channel := range []string{events.ChannelSMS, events.ChannelEmail} {
		loops.Go(func() { s.dispatch(ctx, channel) })
	}
	loops.Go(func() {
		for sleep(ctx, settleWait) {
			if err := errors.Join(s.settle(ctx), s.readClock(ctx)); err != nil && ctx.Err() == nil {
				slog.Error("settling messages failed", "error", err)
			}
		}
	})
	loops.Go(func() {
		for sleep(ctx, missedWait) {
			if n := s.timing.missed.Swap(0); n > 0 {
				slog.Warn("send slots missed, the database or this replica is slow",
					"slots", n, "lead", s.timing.leadTime().String())
			}
		}
	})
	loops.Wait()
}

// dispatch takes due messages of a channel shortly before their slots.
func (s *Sender) dispatch(ctx context.Context, channel string) {
	var requests sync.WaitGroup
	defer requests.Wait()
	busy := make(chan struct{}, maxInFlight)
	waiting := make(chan struct{}, maxWaiting)
	wait := time.Duration(0)
	for sleep(ctx, wait) {
		free := min(claimSize, maxInFlight-len(busy), maxWaiting-len(waiting))
		if free == 0 {
			wait = busyWait
			continue
		}
		// Enough for the answer to arrive and for the last check.
		lead := s.timing.leadTime()
		messages, err := s.claim(ctx, channel, free, 2*lead)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("taking messages failed", "channel", channel, "error", err)
			}
			wait = errorWait
			continue
		}
		wait = idleWait
		for i, m := range messages {
			slot := s.timing.local(m.Slot)
			if untilSlot := time.Until(slot) - claimAhead - 3*lead; i == 0 || untilSlot > wait {
				wait = untilSlot
			}
			busy <- struct{}{}
			waiting <- struct{}{}
			requests.Go(func() {
				defer func() { <-busy }()
				ready, err := s.prepare(ctx, m, slot)
				<-waiting
				if ready {
					err = s.record(m, s.send(m, slot))
				}
				if err != nil {
					// The message becomes due again when its lease ends.
					slog.Error("processing a message failed", "id", m.ID, "error", err)
				}
			})
		}
	}
}

// prepare makes the last check just before the slot, so that its answer is there
// in time, and then waits for the slot. If it returns false, the message must not
// be sent now and has been given back.
func (s *Sender) prepare(ctx context.Context, m message, slot time.Time) (ready bool, err error) {
	if sleep(ctx, time.Until(slot)-s.timing.leadTime()) {
		asked := time.Now()
		// Not cancelled by a shutdown, which would leave open whether it happened.
		ready, err = s.begin(context.WithoutCancel(ctx), m)
		s.timing.tookToBegin(time.Since(asked))
		if ready {
			time.Sleep(time.Until(slot))
		}
		if time.Since(slot) > slotTolerance {
			ready = false
			s.timing.missed.Add(1)
		}
	}
	if ready {
		return true, nil
	}
	return false, errors.Join(err, s.record(m, result{NotSent: true}))
}

// send makes one request, unless there is no connection before the slot is over.
// It never logs or returns what the message contains.
func (s *Sender) send(m message, slot time.Time) result {
	body, err := json.Marshal(map[string]string{
		"channel": m.Channel, "recipient": m.Recipient, "subject": m.Subject, "body": m.Body})
	if err != nil {
		return result{Status: statusFailed, Reason: "invalid message"}
	}
	// Waiting for a connection must not delay the request past its slot. A connection
	// that comes later is kept for the next message.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	slotOver := time.AfterFunc(time.Until(slot)+slotTolerance, cancel)
	defer slotOver.Stop()
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) {
		connected.Store(true)
		slotOver.Stop()
	}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return result{Status: statusFailed, Reason: "invalid message"}
	}
	// With an idempotency key, Go would repeat a failed request by itself, outside
	// of the rate limit and the consent check. Without GetBody it cannot.
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", fmt.Sprintf("%d:%s:%d", m.CampaignID, m.Channel, m.UserID))

	retry := result{Counted: true}
	if m.Attempts < len(s.retryDelays) {
		delay := s.retryDelays[m.Attempts]
		retry.RetryIn = delay + rand.N(delay/10+1)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		// Without a connection the provider cannot have accepted the message.
		retry.Unknown = connected.Load()
		return retry
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) // lets the connection be reused

	switch code := resp.StatusCode; {
	case code >= 200 && code < 300:
		return result{Status: statusSent, Counted: true}
	case code == http.StatusTooManyRequests:
		pause := retryAfter(resp.Header, time.Now())
		slog.Warn("rate limited by the provider", "channel", m.Channel, "pause", pause.String())
		return result{Pause: &pause}
	case code >= 500:
		return retry
	default:
		return result{Status: statusFailed, Counted: true, Reason: fmt.Sprintf("rejected by the provider with HTTP %d", code)}
	}
}

// retryAfter reads both formats of the header: seconds and an HTTP date. The
// date is compared with the provider's own clock if the response has it.
func retryAfter(header http.Header, now time.Time) time.Duration {
	value := strings.TrimSpace(header.Get("Retry-After"))
	pause := defaultRetryAfter
	if seconds, err := strconv.ParseUint(value, 10, 31); err == nil || errors.Is(err, strconv.ErrRange) {
		// Out of range gives the largest number.
		pause = time.Duration(seconds) * time.Second
	} else if at, err := http.ParseTime(value); err == nil {
		if sent, err := http.ParseTime(header.Get("Date")); err == nil {
			now = sent
		}
		pause = at.Sub(now)
	}
	return min(max(pause, 0), maxRetryAfter)
}

// sleep waits for d and reports whether ctx is still active.
func sleep(ctx context.Context, d time.Duration) bool {
	if d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
	}
	return ctx.Err() == nil
}
