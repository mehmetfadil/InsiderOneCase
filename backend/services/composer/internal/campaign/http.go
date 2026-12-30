package campaign

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/drafting"
)

const (
	requestTimeout = 5 * time.Second
	// An approval writes one row per message. Below the 15 seconds after which
	// the interface gives up, so that it gets the answer.
	approveTimeout = 12 * time.Second
	maxBodyBytes   = 512 << 10
	pingInterval   = 20 * time.Second
	// A browser that does not read for this long is disconnected.
	writeTimeout = 10 * time.Second
)

type api struct {
	actions
	hub    *Hub
	mockAI bool
}

// Register adds the endpoints under /api/campaigns.
func Register(mux *http.ServeMux, db *pgxpool.Pool, hub *Hub, mockAI bool) {
	a := api{actions{store{db}}, hub, mockAI}
	mux.HandleFunc("GET /api/campaigns/events", a.events)
	mux.HandleFunc("GET /api/campaigns/{id}", handle(func(ctx context.Context, id int64, _ struct{}) (*Campaign, error) {
		return a.store.get(ctx, id)
	}))
	mux.HandleFunc("POST /api/campaigns", handle(func(ctx context.Context, _ int64, body struct{ Brief *string }) (*Campaign, error) {
		if body.Brief == nil {
			return nil, errIncomplete
		}
		return a.create(ctx, *body.Brief)
	}))
	mux.HandleFunc("POST /api/campaigns/{id}/messages", handle(func(ctx context.Context, id int64, body struct {
		Version *int64
		Message *string
	}) (*Campaign, error) {
		if body.Version == nil || body.Message == nil {
			return nil, errIncomplete
		}
		return a.sendMessage(ctx, id, *body.Version, *body.Message)
	}))
	mux.HandleFunc("POST /api/campaigns/{id}/regenerate", handle(func(ctx context.Context, id int64, body struct {
		Version *int64
		Brief   *string
	}) (*Campaign, error) {
		if body.Version == nil || body.Brief == nil {
			return nil, errIncomplete
		}
		return a.regenerate(ctx, id, *body.Version, *body.Brief)
	}))
	mux.HandleFunc("POST /api/campaigns/{id}/retry", handle(func(ctx context.Context, id int64, _ struct{}) (*Campaign, error) {
		return a.retry(ctx, id)
	}))
	mux.HandleFunc("POST /api/campaigns/{id}/cancel", handle(func(ctx context.Context, id int64, body struct{ Version *int64 }) (*Campaign, error) {
		if body.Version == nil {
			return nil, errIncomplete
		}
		return a.cancel(ctx, id, *body.Version)
	}))
	mux.HandleFunc("POST /api/campaigns/{id}/approve", handleWithin(approveTimeout, func(ctx context.Context, id int64, body struct{ Version *int64 }) (*Campaign, error) {
		if body.Version == nil {
			return nil, errIncomplete
		}
		return a.approve(ctx, id, *body.Version)
	}))
	mux.HandleFunc("PUT /api/campaigns/{id}/content", handle(func(ctx context.Context, id int64, body struct {
		Version      *int64
		SMS          *string
		EmailSubject *string `json:"email_subject"`
		EmailBody    *string `json:"email_body"`
	}) (*Campaign, error) {
		if body.Version == nil || body.SMS == nil || body.EmailSubject == nil || body.EmailBody == nil {
			return nil, errIncomplete
		}
		return a.saveContent(ctx, id, *body.Version, drafting.Texts{SMS: *body.SMS, EmailSubject: *body.EmailSubject, EmailBody: *body.EmailBody})
	}))
}

var errIncomplete = invalidRequest("The request is not complete or not valid JSON.")

// handle runs an action and answers with the campaign or an error. Body is what
// the request has to contain; an empty struct means nothing.
func handle[Body any](action func(ctx context.Context, id int64, body Body) (*Campaign, error)) http.HandlerFunc {
	return handleWithin(requestTimeout, action)
}

func handleWithin[Body any](timeout time.Duration, action func(ctx context.Context, id int64, body Body) (*Campaign, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var id int64
		if value := r.PathValue("id"); value != "" {
			var err error
			if id, err = strconv.ParseInt(value, 10, 64); err != nil || id < 1 {
				respondError(w, 0, errNoSuch)
				return
			}
		}
		var body Body
		if _, empty := any(body).(struct{}); !empty && !decodeBody(http.MaxBytesReader(w, r.Body, maxBodyBytes), &body) {
			respondError(w, id, errIncomplete)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		campaign, err := action(ctx, id, body)
		if err != nil {
			respondError(w, id, err)
			return
		}
		respond(w, http.StatusOK, campaign)
	}
}

func decodeBody(body io.Reader, into any) bool {
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(into) != nil {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF
}

func respondError(w http.ResponseWriter, campaignID int64, err error) {
	var refused *actionError
	switch {
	case errors.As(err, &refused):
	case errors.Is(err, errNotFound):
		refused = errNoSuch
	default:
		slog.Error("a campaign request failed", "campaign_id", campaignID, "error", safeError(err))
		refused = &actionError{http.StatusInternalServerError, "internal", "The campaign service had a problem. Try again."}
	}
	respond(w, refused.status, map[string]string{"error": refused.message, "code": refused.code})
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// delta is a piece of streamed text.
type delta struct {
	CampaignID int64  `json:"campaign_id"`
	Version    int64  `json:"version"`
	TurnID     int    `json:"turn_id"`
	Field      string `json:"field"`
	Text       string `json:"text"`
}

// events streams the list and, with campaign_id, one campaign. Every connection
// starts with the full state.
func (a api) events(w http.ResponseWriter, r *http.Request) {
	var watched int64
	if value := r.URL.Query().Get("campaign_id"); value != "" {
		var err error
		if watched, err = strconv.ParseInt(value, 10, 64); err != nil || watched < 1 {
			respondError(w, 0, invalidRequest("The campaign ID is not valid."))
			return
		}
	}
	// Before the state is read, so that no change falls in between.
	watcher := a.hub.watch(watched)
	if watcher == nil {
		respond(w, http.StatusServiceUnavailable, map[string]string{"error": "Live updates are not available right now.", "code": "internal"})
		return
	}
	defer a.hub.unwatch(watcher)

	s := eventStream{api: a, ctx: r.Context(), w: w, control: http.NewResponseController(w)}
	list, err := s.list()
	if err != nil {
		respondError(w, watched, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	s.send("campaigns", map[string]any{"campaigns": list, "mock_ai": a.mockAI})
	if watched != 0 {
		s.update(watched, watched)
	}

	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	for s.err == nil {
		select {
		case <-r.Context().Done():
			return
		case <-watcher.closed:
			return
		case <-ping.C:
			s.write(": ping\n\n")
		case <-watcher.wake:
			for id := range watcher.take() {
				s.update(id, watched)
			}
		}
	}
}

// eventStream writes events until the first error.
type eventStream struct {
	api
	ctx     context.Context
	w       http.ResponseWriter
	control *http.ResponseController
	err     error
	shown   *Campaign // the watched campaign as the browser has it
}

func (s *eventStream) list() ([]Summary, error) {
	ctx, cancel := context.WithTimeout(s.ctx, requestTimeout)
	defer cancel()
	return s.store.list(ctx)
}

// update sends what is new about a campaign.
func (s *eventStream) update(id, watched int64) {
	if s.err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, requestTimeout)
	defer cancel()
	c, err := s.store.get(ctx, id)
	if errors.Is(err, errNotFound) {
		return
	}
	if err != nil {
		s.err = err // the browser connects again
		return
	}
	if id == watched && s.shown != nil && s.shown.Version == c.Version {
		s.sendStreamed(c)
		return
	}
	if id != watched || s.shown != nil {
		s.send("summary", c.Summary())
	}
	if id == watched {
		s.send("campaign", c)
		s.shown = c
	}
}

// sendStreamed sends the text that was added since the last event.
func (s *eventStream) sendStreamed(c *Campaign) {
	var before, after Content
	if content := s.shown.last().Content; content != nil {
		before = *content
	}
	if content := c.last().Content; content != nil {
		after = *content
	}
	if before == after {
		return
	}
	for _, field := range []struct{ name, before, after string }{
		{"sms", before.SMS, after.SMS},
		{"email_subject", before.EmailSubject, after.EmailSubject},
		{"email_body", before.EmailBody, after.EmailBody},
	} {
		added, longer := strings.CutPrefix(field.after, field.before)
		if !longer {
			s.send("campaign", c)
			break
		}
		if added != "" {
			s.send("content_delta", delta{c.ID, c.Version, c.last().ID, field.name, added})
		}
	}
	s.shown = c
}

func (s *eventStream) send(event string, data any) {
	encoded, err := json.Marshal(data)
	if err != nil {
		s.err = err
		return
	}
	s.write(fmt.Sprintf("event: %s\ndata: %s\n\n", event, encoded))
}

func (s *eventStream) write(text string) {
	if s.err != nil {
		return
	}
	if s.err = s.control.SetWriteDeadline(time.Now().Add(writeTimeout)); s.err != nil {
		return
	}
	if _, s.err = io.WriteString(s.w, text); s.err == nil {
		s.err = s.control.Flush()
	}
}
