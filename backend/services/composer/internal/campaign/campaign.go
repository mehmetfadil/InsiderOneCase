// Package campaign keeps campaigns and their drafts, has them written in the
// background and serves them to the interface.
package campaign

import (
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/audience"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/drafting"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/masking"
)

// The JSON of these types is the contract with the interface, in
// frontend/src/api/types.ts.

// Status of a campaign.
type Status string

const (
	Generating Status = "generating"
	Retrying   Status = "retrying"
	Stopped    Status = "stopped"
	Draft      Status = "draft"
	Approved   Status = "approved"
	// Only for a turn.
	Ready     Status = "ready"
	Cancelled Status = "cancelled"
)

// Kinds of turns.
const (
	Brief    = "brief"     // an audience and messages
	FollowUp = "follow_up" // only messages
)

// Summary is a campaign in the list.
type Summary struct {
	ID            int64                `json:"id"`
	Title         string               `json:"title"`
	Status        Status               `json:"status"`
	CreatedAt     time.Time            `json:"created_at"`
	Recipients    *audience.Recipients `json:"recipients"`
	NextAttemptAt *time.Time           `json:"next_attempt_at"`
}

// Campaign is a campaign with everything that was asked and answered.
type Campaign struct {
	ID         int64      `json:"id"`
	Title      string     `json:"title"`
	Status     Status     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	ApprovedAt *time.Time `json:"approved_at"`
	Version    int64      `json:"version"`
	Turns      []*Turn    `json:"turns"`
}

// Turn is one message of the marketer and its result.
type Turn struct {
	ID                    int               `json:"id"`
	Kind                  string            `json:"kind"`
	Message               string            `json:"message"`
	Status                Status            `json:"status"`
	Segment               *audience.Segment `json:"segment"`
	IgnoredParts          []string          `json:"ignored_parts"`
	AudienceChangeRefused bool              `json:"audience_change_refused"`
	Content               *Content          `json:"content"`
	Checks                *Checks           `json:"checks"`
	Retry                 *Retry            `json:"retry"`
	Problem               *drafting.Problem `json:"problem"`

	brief    masking.Masked // only for a brief
	failures int
	dueAt    *time.Time
	lease    int64
	leased   bool
}

// Content is the texts of a draft.
type Content struct {
	drafting.Texts
	Edited bool `json:"edited"`
}

// Retry describes the coming attempt.
type Retry struct {
	Reason        string    `json:"reason"`
	Attempt       int       `json:"attempt"`
	MaxAttempts   int       `json:"max_attempts"`
	NextAttemptAt time.Time `json:"next_attempt_at"`
}

func newTurn(id int, kind, message string, now time.Time) *Turn {
	t := &Turn{ID: id, Kind: kind, Message: message, Status: Generating, IgnoredParts: []string{}, dueAt: &now}
	if kind == Brief {
		t.brief = masking.Mask(message)
	}
	return t
}

func (t *Turn) working() bool { return t.Status == Generating || t.Status == Retrying }

func (c *Campaign) last() *Turn { return c.Turns[len(c.Turns)-1] }

func (c *Campaign) currentBrief() *Turn {
	for i := len(c.Turns) - 1; ; i-- {
		if c.Turns[i].Kind == Brief { // the first turn always is one
			return c.Turns[i]
		}
	}
}

// CurrentDraft is the newest complete draft, the only one that can be edited
// and approved. A new brief replaces every draft before it, even if it failed.
func (c *Campaign) CurrentDraft() *Turn {
	for i := len(c.Turns) - 1; i >= 0; i-- {
		t := c.Turns[i]
		if t.Status == Ready && t.Content != nil && t.Checks != nil {
			return t
		}
		if t.Kind == Brief {
			return nil
		}
	}
	return nil
}

func (c *Campaign) currentStatus() Status {
	switch {
	case c.ApprovedAt != nil:
		return Approved
	case c.last().working():
		return c.last().Status
	case c.CurrentDraft() != nil:
		return Draft
	}
	return Stopped
}

// Summary returns the entry for the list.
func (c *Campaign) Summary() Summary {
	s := Summary{ID: c.ID, Title: c.Title, Status: c.Status, CreatedAt: c.CreatedAt}
	if segment := c.currentBrief().Segment; segment != nil {
		s.Recipients = &segment.Recipients
	}
	if retry := c.last().Retry; retry != nil {
		s.NextAttemptAt = &retry.NextAttemptAt
	}
	return s
}
