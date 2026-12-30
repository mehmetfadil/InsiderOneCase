package sending

import (
	"sync/atomic"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/metrics"
)

// How a request to the provider ended.
const (
	outcomeAccepted       = "accepted"
	outcomeRejected       = "rejected"
	outcomeRateLimited    = "rate_limited"
	outcomeTemporaryError = "temporary_error"
	outcomeUnknown        = "unknown"
)

// counters count what this replica has sent since it started.
type counters struct {
	requests, retries, rate *metrics.Values
	recent                  map[string]*atomic.Int64 // requests since the last rate, by channel
}

func newCounters() *counters {
	c := &counters{
		requests: metrics.NewCounter("delivery_requests_total", "Requests of this replica to the provider.", "channel", "outcome"),
		retries:  metrics.NewCounter("delivery_retries_total", "Requests of this replica that were not the first attempt for their message.", "channel"),
		rate:     metrics.NewGauge("delivery_send_rate", "Requests of this replica per second, over the last 10 seconds.", "channel"),
		recent:   map[string]*atomic.Int64{},
	}
	for _, channel := range []string{events.ChannelSMS, events.ChannelEmail} {
		for _, outcome := range []string{outcomeAccepted, outcomeRejected, outcomeRateLimited, outcomeTemporaryError, outcomeUnknown} {
			c.requests.Add(0, channel, outcome)
		}
		c.retries.Add(0, channel)
		c.rate.Set(0, channel)
		c.recent[channel] = &atomic.Int64{}
	}
	return c
}

func (c *counters) count(m message, r result) {
	if r.NotSent {
		return
	}
	outcome := outcomeTemporaryError
	switch {
	case r.Status == events.StatusSent:
		outcome = outcomeAccepted
	case r.Status == events.StatusFailed:
		outcome = outcomeRejected
	case r.Pause != nil:
		outcome = outcomeRateLimited
	case r.Unknown:
		outcome = outcomeUnknown
	}
	c.requests.Add(1, m.Channel, outcome)
	if m.Attempts > 0 {
		c.retries.Add(1, m.Channel)
	}
	c.recent[m.Channel].Add(1)
}

func (c *counters) updateRate(period time.Duration) {
	for channel, n := range c.recent {
		c.rate.Set(float64(n.Swap(0))/period.Seconds(), channel)
	}
}

// Metrics returns the metrics of this replica and the backlog of all replicas.
func (s *Sender) Metrics() []metrics.Metric {
	return []metrics.Metric{s.counters.requests, s.counters.retries, s.counters.rate,
		metrics.NewQuery(s.db, "delivery_backlog", "Messages without a final status, the same number in every replica.", `
			SELECT (SELECT count(*) FROM messages m WHERE m.channel = c.channel AND m.status = 'pending'), channel
			FROM channels c ORDER BY channel`, "channel")}
}
