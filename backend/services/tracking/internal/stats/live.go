package stats

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const writeTimeout = 10 * time.Second

type live struct {
	db        *pgxpool.Pool
	stopping  context.Context
	interval  time.Duration // between two looks at the counts
	keepAlive time.Duration // longest silence on a stream
}

// Register adds GET /api/tracking/events, the live statistics as server-sent
// events. The streams end when stopping is done, so that they do not hold up a
// shutdown.
func Register(mux *http.ServeMux, db *pgxpool.Pool, stopping context.Context) {
	mux.Handle("GET /api/tracking/events", &live{db: db, stopping: stopping, interval: time.Second, keepAlive: 15 * time.Second})
}

// ServeHTTP sends all campaigns that have a result, and then, at most once per
// interval, those whose results changed. Every stream reads the counts from the
// database, so it does not matter which replica counted an event. After an error
// the stream ends, and the browser connects again and gets the full state.
func (l *live) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(l.stopping, cancel)()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	out := http.NewResponseController(w)
	var sent map[int64]Campaign // nil before the first event
	var lastWrite time.Time
	ticks := time.NewTicker(l.interval)
	defer ticks.Stop()
	for {
		campaigns, err := load(ctx, l.db)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("reading the statistics failed", "error", err)
			}
			if sent == nil {
				http.Error(w, "statistics unavailable", http.StatusServiceUnavailable)
			}
			return
		}

		text := ""
		if changed := changes(sent, campaigns); sent == nil || len(changed) > 0 {
			data, err := json.Marshal(map[string][]Campaign{"campaigns": changed})
			if err != nil {
				slog.Error("encoding the statistics failed", "error", err)
				return
			}
			text = fmt.Sprintf("event: stats\ndata: %s\n\n", data)
		} else if time.Since(lastWrite) >= l.keepAlive {
			text = ": keep-alive\n\n"
		}
		if text != "" {
			lastWrite = time.Now()
			// Without a deadline, a client that stops reading would hold the stream forever.
			_ = out.SetWriteDeadline(lastWrite.Add(writeTimeout))
			if _, err := w.Write([]byte(text)); err != nil || out.Flush() != nil {
				return
			}
		}
		sent = make(map[int64]Campaign, len(campaigns))
		for _, c := range campaigns {
			sent[c.ID] = c
		}

		select {
		case <-ctx.Done():
			return
		case <-ticks.C:
		}
	}
}

// changes returns the campaigns that differ from what was sent before.
func changes(sent map[int64]Campaign, campaigns []Campaign) []Campaign {
	changed := []Campaign{}
	for _, c := range campaigns {
		if before, ok := sent[c.ID]; !ok || !reflect.DeepEqual(before, c) {
			changed = append(changed, c)
		}
	}
	return changed
}
