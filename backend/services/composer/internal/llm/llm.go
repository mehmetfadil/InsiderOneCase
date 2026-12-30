// Package llm sends a prompt to Claude, or to a mock when there is no API key.
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Request asks for one JSON answer.
type Request struct {
	// Task names the kind of answer. The mock uses it to pick what to write.
	Task   Task
	System string
	// Input is sent as the user message. Text written by the marketer is only
	// ever a string value in this JSON, so it cannot pose as anything else.
	Input  json.RawMessage
	Schema json.RawMessage
}

// Task is a kind of answer.
type Task string

const (
	TaskSegment Task = "segment" // an audience rule for a brief
	TaskWrite   Task = "write"   // messages for a brief
	TaskRewrite Task = "rewrite" // changed messages for a follow-up
)

// Client is Claude or the mock.
type Client interface {
	// Complete returns the whole answer. Until then it calls received, if set,
	// with everything received so far. Every failure is an *Error, except when
	// ctx was cancelled.
	Complete(ctx context.Context, request Request, received func(soFar string)) (string, error)
}

// Failure says what to do about an error.
type Failure string

const (
	Invalid     Failure = "invalid"     // the answer cannot be used: retry
	Unavailable Failure = "unavailable" // no answer, or not now: retry
	Rejected    Failure = "rejected"    // the API does not accept the request
	Refused     Failure = "refused"     // Claude declined to answer
)

// Error never contains any text of the request or the answer, so it can be
// logged and shown.
type Error struct {
	Failure Failure
	Reason  string // a sentence for the marketer
	// Set for errors of the API.
	Status    int
	Type      string
	RequestID string
	// RetryAfter is how long the API asks to wait, or 0.
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	text := string(e.Failure) + ": " + e.Reason
	if e.Status != 0 || e.Type != "" {
		text += fmt.Sprintf(" (status %d, type %q, request %q)", e.Status, e.Type, e.RequestID)
	}
	return text
}

// InvalidAnswer is the error for an answer that breaks a rule. The reason must
// not repeat any text of the answer.
func InvalidAnswer(reason string) *Error { return &Error{Failure: Invalid, Reason: reason} }
