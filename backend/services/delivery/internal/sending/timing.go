package sending

import (
	"sync"
	"sync/atomic"
	"time"
)

const (
	minLead = 5 * time.Millisecond
	// maxLead keeps an attempt within the lease and the shutdown time. A database
	// that needs longer than this to answer stops the sending.
	maxLead = 2 * time.Second
	// clockWindow is how long the best measurement of the clock is kept at least.
	clockWindow = 10 * time.Second
)

// timing lets a replica use its slots on time although the database takes a
// while to answer.
type timing struct {
	mu      sync.Mutex
	started time.Time
	// How far the database's clock is behind the time since started. An answer
	// can only arrive late, so the smallest value is the most accurate one.
	offset, previous time.Duration
	rotated          time.Time
	lead             time.Duration

	missed atomic.Int64 // slots that were not used because it was too late
}

func newTiming() *timing {
	const unknown = time.Duration(1<<63 - 1)
	return &timing{started: time.Now(), offset: unknown, previous: unknown, lead: 4 * minLead}
}

// sawClock learns from an answer that has just arrived what the time is on the
// database's clock.
func (t *timing) sawClock(databaseTime time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if time.Since(t.rotated) > clockWindow {
		t.previous, t.offset, t.rotated = t.offset, 1<<63-1, time.Now()
	}
	t.offset = min(t.offset, time.Since(t.started)-databaseTime.Sub(t.started))
}

// local converts a time on the database's clock to the clock of this process.
func (t *timing) local(databaseTime time.Time) time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.started.Add(databaseTime.Sub(t.started) + min(t.offset, t.previous))
}

// tookToBegin learns how long the last check before a send took. A slow one
// counts at once and is forgotten slowly.
func (t *timing) tookToBegin(d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	needed := min(d+d/2+minLead, maxLead)
	t.lead = max(needed, t.lead-(t.lead-needed)/8)
}

// leadTime is how long before a slot the last check has to start.
func (t *timing) leadTime() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lead
}
