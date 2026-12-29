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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
)

const (
	// slotInterval allows 100 messages per second and channel.
	slotInterval = 10 * time.Millisecond
	// slotTolerance is how late a slot may still be used. Together with the
	// interval it limits how many messages can bunch up.
	slotTolerance = 20 * time.Millisecond

	claimSize = 10
	// maxInFlight limits the open requests per channel and replica when the
	// provider is slow.
	maxInFlight = 100
	// claimAhead leaves time to reserve new slots before the last one is used.
	claimAhead   = 50 * time.Millisecond
	idleWait     = 100 * time.Millisecond
	settleWait   = time.Second
	errorWait    = time.Second
	beginTimeout = time.Second
	dialTimeout  = 100 * time.Millisecond

	consentChecks = 3

	statusSent   = "sent"
	statusFailed = "failed"

	reasonNoConsent = "no consent"
	reasonNoRecord  = "no consent record"
	reasonUnknown   = "outcome unknown"
	reasonAttempts  = "all attempts failed"
	reasonTime      = "time limit reached"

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
}

// New creates a sender for the provider at baseURL. A message gets one attempt
// plus one for each retry delay.
func New(db *pgxpool.Pool, baseURL string, retryDelays []time.Duration) *Sender {
	const timeout = 5 * time.Second
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 2 * maxInFlight
	// While the provider is unreachable, a long wait for the connection would let
	// the requests of many slots arrive together once it is back.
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
			if err := s.settle(ctx); err != nil && ctx.Err() == nil {
				slog.Error("settling messages failed", "error", err)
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
	wait := time.Duration(0)
	for sleep(ctx, wait) {
		wait = idleWait
		free := maxInFlight - len(busy)
		if free == 0 {
			continue
		}
		messages, err := s.claim(ctx, channel, min(claimSize, free))
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("taking messages failed", "channel", channel, "error", err)
			}
			wait = errorWait
			continue
		}
		answered := time.Now()
		for i, m := range messages {
			if untilSlot := m.Wait - claimAhead; i == 0 || untilSlot > wait {
				wait = untilSlot
			}
			busy <- struct{}{}
			requests.Go(func() {
				defer func() { <-busy }()
				if err := s.process(ctx, m, answered.Add(m.Wait)); err != nil {
					// The message becomes due again when its lease ends.
					slog.Error("processing a message failed", "id", m.ID, "error", err)
				}
			})
		}
	}
}

// process makes one attempt for a message at the time of its slot.
func (s *Sender) process(ctx context.Context, m message, slot time.Time) error {
	notSent := result{Unknown: m.OutcomeUnknown}
	if !sleep(ctx, time.Until(slot)) {
		return s.record(m, notSent, false)
	}
	// Not cancelled by a shutdown, which would leave open whether it happened.
	sendBefore, ok, err := s.begin(context.WithoutCancel(ctx), m)
	if err != nil {
		return err
	}
	if !ok || time.Now().After(sendBefore) {
		return s.record(m, notSent, ok)
	}
	return s.record(m, s.send(m), true)
}

// send makes one request and never logs or returns what the message contains.
func (s *Sender) send(m message) result {
	body, err := json.Marshal(map[string]string{
		"channel": m.Channel, "recipient": m.Recipient, "subject": m.Subject, "body": m.Body})
	if err != nil {
		return result{Status: statusFailed, Reason: "invalid message"}
	}
	req, err := http.NewRequest(http.MethodPost, s.url, bytes.NewReader(body))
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
		var network *net.OpError
		retry.Unknown = !(errors.As(err, &network) && network.Op == "dial")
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
