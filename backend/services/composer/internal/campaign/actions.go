package campaign

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/drafting"
)

const (
	maxTitle = 80
	// Far above the limits of the channels, so that a text that is too long can
	// be saved and corrected.
	maxText = 20_000
	// Every character that Unicode treats as the end of a line. An email subject
	// is a header and must not have one.
	lineBreaks = "\n\r\v\f\u0085\u2028\u2029"
)

// actionError is a refused action, with its answer for the interface.
type actionError struct {
	status  int
	code    string
	message string
}

func (e *actionError) Error() string { return e.message }

func invalidRequest(message string) error {
	return &actionError{http.StatusBadRequest, "invalid_request", message}
}

var (
	errLocked = &actionError{http.StatusConflict, "locked", "This campaign is approved and cannot be changed."}
	errStale  = &actionError{http.StatusConflict, "stale_version", "The campaign has changed."}
	errNoSuch = &actionError{http.StatusNotFound, "not_found", "This campaign does not exist."}
)

// actions are what the marketer can do. The worker does the rest.
type actions struct {
	store store
}

func validInput(text string) error {
	switch {
	case strings.TrimSpace(text) == "":
		return invalidRequest("The text is empty.")
	case utf8.RuneCountInString(text) > drafting.MaxInput:
		return invalidRequest("The text is longer than 4000 characters.")
	}
	return validText(text)
}

// validText refuses the one character that PostgreSQL cannot store.
func validText(text string) error {
	if strings.ContainsRune(text, 0) {
		return invalidRequest("The text contains a character that is not allowed.")
	}
	return nil
}

func title(brief string) string {
	runes := []rune(strings.Join(strings.Fields(brief), " "))
	return string(runes[:min(len(runes), maxTitle)])
}

func (a actions) create(ctx context.Context, brief string) (*Campaign, error) {
	if err := validInput(brief); err != nil {
		return nil, err
	}
	return a.store.create(ctx, title(brief), brief)
}

// editable checks that nothing changed since the marketer's version and that no
// draft is being written.
func (c *Campaign) editable(version int64) error {
	switch {
	case c.ApprovedAt != nil:
		return errLocked
	case c.Version != version || c.last().working():
		return errStale
	}
	return nil
}

func (a actions) sendMessage(ctx context.Context, id, version int64, message string) (*Campaign, error) {
	if err := validInput(message); err != nil {
		return nil, err
	}
	return a.store.update(ctx, id, func(c *Campaign, now time.Time) (*Turn, error) {
		if err := c.editable(version); err != nil {
			return nil, err
		}
		if c.CurrentDraft() == nil {
			return nil, invalidRequest("There is no draft to change yet.")
		}
		return c.add(FollowUp, message, now), nil
	})
}

func (a actions) regenerate(ctx context.Context, id, version int64, brief string) (*Campaign, error) {
	if err := validInput(brief); err != nil {
		return nil, err
	}
	return a.store.update(ctx, id, func(c *Campaign, now time.Time) (*Turn, error) {
		if err := c.editable(version); err != nil {
			return nil, err
		}
		c.Title = title(brief)
		return c.add(Brief, brief, now), nil
	})
}

func (c *Campaign) add(kind, message string, now time.Time) *Turn {
	turn := newTurn(len(c.Turns)+1, kind, message, now)
	c.Turns = append(c.Turns, turn)
	return turn
}

// retry skips a wait or starts again after an error. It does nothing if an
// attempt is running already, for example after a double click.
func (a actions) retry(ctx context.Context, id int64) (*Campaign, error) {
	return a.store.update(ctx, id, func(c *Campaign, now time.Time) (*Turn, error) {
		if c.ApprovedAt != nil {
			return nil, errLocked
		}
		t := c.last()
		switch {
		case t.Status == Retrying: // the schedule goes on after this attempt
		case t.Problem != nil && t.Problem.CanRetry:
			t.failures = 0
		default:
			return nil, nil
		}
		t.Status, t.Retry, t.Problem, t.dueAt = Generating, nil, nil, &now
		return t, nil
	})
}

// cancel ends a follow-up. The worker cannot save anything for it afterwards.
func (a actions) cancel(ctx context.Context, id, version int64) (*Campaign, error) {
	return a.store.update(ctx, id, func(c *Campaign, _ time.Time) (*Turn, error) {
		t := c.last()
		switch {
		case c.ApprovedAt != nil:
			return nil, errLocked
		case c.Version != version:
			return nil, errStale
		case t.Kind != FollowUp || !t.working():
			return nil, invalidRequest("There is no change to cancel.")
		}
		t.end(Cancelled)
		return t, nil
	})
}

func (a actions) saveContent(ctx context.Context, id, version int64, texts drafting.Texts) (*Campaign, error) {
	for _, text := range []string{texts.SMS, texts.EmailSubject, texts.EmailBody} {
		if utf8.RuneCountInString(text) > maxText {
			return nil, invalidRequest("A text is too long to be saved.")
		}
		if err := validText(text); err != nil {
			return nil, err
		}
	}
	if strings.ContainsAny(texts.EmailSubject, lineBreaks) {
		return nil, invalidRequest("The email subject must be a single line.")
	}
	// Checked before the lock is taken. The version guarantees that the draft
	// and its audience are still the same when it is saved.
	c, err := a.store.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := c.editable(version); err != nil {
		return nil, err
	}
	if c.CurrentDraft() == nil {
		return nil, invalidRequest("There is no draft to change yet.")
	}
	brief := c.currentBrief()
	checks, err := check(ctx, a.store.db, brief.Segment.Rule, brief.brief.Tokens, texts)
	if err != nil {
		return nil, err
	}
	return a.store.update(ctx, id, func(c *Campaign, _ time.Time) (*Turn, error) {
		if err := c.editable(version); err != nil {
			return nil, err
		}
		draft := c.CurrentDraft()
		draft.Content, draft.Checks = &Content{Texts: texts, Edited: true}, checks
		return draft, nil
	})
}
