package campaign

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Hub passes the changes that any replica makes on to the open event streams of
// this one. They come through PostgreSQL's LISTEN and name only the campaign.
type Hub struct {
	mu        sync.Mutex
	listening bool
	watchers  map[*watcher]struct{}
}

// watcher is one event stream. Changes that come faster than it sends are merged.
type watcher struct {
	campaignID int64 // 0 if it shows only the list
	wake       chan struct{}
	closed     chan struct{}

	mu      sync.Mutex
	changed map[int64]struct{}
}

// Run listens until ctx is done. While it cannot listen, there are no event
// streams: they are closed, and the browser connects again and gets everything.
func (h *Hub) Run(ctx context.Context, db *pgxpool.Pool) {
	for ctx.Err() == nil {
		err := h.listen(ctx, db)
		h.close()
		if ctx.Err() == nil {
			slog.Error("listening for campaign changes failed", "error", safeError(err))
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
}

func (h *Hub) listen(ctx context.Context, db *pgxpool.Pool) error {
	// Not from the pool, which is small.
	conn, err := pgx.ConnectConfig(ctx, db.Config().ConnConfig)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, `LISTEN campaigns`); err != nil {
		return err
	}
	h.mu.Lock()
	h.listening = true
	h.mu.Unlock()
	for {
		notification, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		var what string
		var id int64
		if _, err := fmt.Sscan(notification.Payload, &what, &id); err != nil {
			continue
		}
		h.publish(what, id)
	}
}

func (h *Hub) publish(what string, id int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for w := range h.watchers {
		if what == streamed && w.campaignID != id {
			continue
		}
		w.mu.Lock()
		w.changed[id] = struct{}{}
		w.mu.Unlock()
		select {
		case w.wake <- struct{}{}:
		default: // it will see this change when it wakes up
		}
	}
}

// watch returns nil if the hub is not listening.
func (h *Hub) watch(campaignID int64) *watcher {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.listening {
		return nil
	}
	w := &watcher{campaignID: campaignID, wake: make(chan struct{}, 1), closed: make(chan struct{}), changed: map[int64]struct{}{}}
	if h.watchers == nil {
		h.watchers = map[*watcher]struct{}{}
	}
	h.watchers[w] = struct{}{}
	return w
}

func (h *Hub) unwatch(w *watcher) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.watchers, w)
}

func (h *Hub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.listening = false
	for w := range h.watchers {
		close(w.closed)
	}
	h.watchers = nil
}

func (w *watcher) take() map[int64]struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	taken := w.changed
	w.changed = map[int64]struct{}{}
	return taken
}
