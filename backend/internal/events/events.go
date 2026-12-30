// Package events defines the messages that services exchange over RabbitMQ.
package events

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	// ComposerExchange receives every event that composer publishes.
	ComposerExchange = "composer.events"
	// ConsentChangedKey is the routing key of ConsentChanged events.
	ConsentChangedKey = "consent.changed"
	// MessageApprovedKey is the routing key of MessageApproved events.
	MessageApprovedKey = "message.approved"

	// DeliveryExchange receives every event that delivery publishes.
	DeliveryExchange = "delivery.events"
	// MessageStatusKey is the routing key of MessageStatus events.
	MessageStatusKey = "message.status"

	ChannelSMS   = "sms"
	ChannelEmail = "email"
)

// The final statuses of a message.
const (
	StatusSent    = "sent"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

// Why a message was not sent. The browser gets these codes as they are.
const (
	// For StatusFailed.
	ReasonRetriesExhausted = "retries_exhausted"
	ReasonPermanentError   = "permanent_error"
	ReasonOutcomeUnknown   = "outcome_unknown"
	ReasonTimeLimitReached = "time_limit_reached"
	ReasonInvalidMessage   = "invalid_message"

	// For StatusSkipped.
	ReasonConsentWithdrawn = "consent_withdrawn"
	// An earlier attempt may have reached the user before the consent was withdrawn.
	ReasonConsentWithdrawnOutcomeUnknown = "consent_withdrawn_outcome_unknown"
	ReasonNoConsentRecord                = "no_consent_record"
)

var reasonCode = regexp.MustCompile(`^[a-z_]+$`)

// ConsentChanged carries the full state of one user's consent for one channel.
// Version grows by 1 with every change, so only a greater one is newer.
type ConsentChanged struct {
	UserID  int64  `json:"user_id"`
	Channel string `json:"channel"`
	// Granted is a pointer so that a missing value is not read as false.
	Granted *bool `json:"granted"`
	Version int64 `json:"version"`
}

// ParseConsentChanged decodes and validates a ConsentChanged event.
func ParseConsentChanged(body []byte) (ConsentChanged, error) {
	var e ConsentChanged
	if err := json.Unmarshal(body, &e); err != nil {
		return ConsentChanged{}, err
	}
	if e.UserID < 1 || !ValidChannel(e.Channel) || e.Granted == nil || e.Version < 1 {
		return ConsentChanged{}, errors.New("missing or invalid field")
	}
	return e, nil
}

// MessageApproved asks for one message to be sent to one user. The campaign,
// channel and user identify it: a second event with the same three is a repeat.
type MessageApproved struct {
	CampaignID int64  `json:"campaign_id"`
	UserID     int64  `json:"user_id"`
	Channel    string `json:"channel"`
	// Recipient is the phone number or email address of the user.
	Recipient string `json:"recipient"`
	// Subject is only for emails.
	Subject string `json:"subject,omitempty"`
	// Body is the final text, already personalized.
	Body string `json:"body"`
}

// ParseMessageApproved decodes and validates a MessageApproved event. Its errors
// never contain a part of the event, because that is personal data.
func ParseMessageApproved(body []byte) (MessageApproved, error) {
	var e MessageApproved
	if json.Unmarshal(body, &e) != nil {
		return MessageApproved{}, errors.New("invalid JSON or wrong type")
	}
	if e.CampaignID < 1 || e.UserID < 1 || !ValidChannel(e.Channel) || e.Recipient == "" || e.Body == "" ||
		(e.Channel == ChannelEmail) != (e.Subject != "") {
		return MessageApproved{}, errors.New("missing or invalid field")
	}
	// PostgreSQL cannot store this character, so retrying would never succeed.
	if strings.ContainsRune(e.Recipient+e.Subject+e.Body, 0) {
		return MessageApproved{}, errors.New("text contains a null character")
	}
	return e, nil
}

// MessageStatus says that a message has reached a final status. It carries no
// personal data. Version grows by 1 with every status change of the message, so
// only a greater one is newer.
type MessageStatus struct {
	MessageID  int64  `json:"message_id"`
	CampaignID int64  `json:"campaign_id"`
	Channel    string `json:"channel"`
	Status     string `json:"status"`
	// Reason is a code, and empty for a sent message.
	Reason  string `json:"reason"`
	Version int64  `json:"version"`
}

// ParseMessageStatus decodes and validates a MessageStatus event. It accepts
// unknown reason codes, so that delivery can add one without breaking tracking.
func ParseMessageStatus(body []byte) (MessageStatus, error) {
	var e MessageStatus
	if err := json.Unmarshal(body, &e); err != nil {
		return MessageStatus{}, err
	}
	validReason := reasonCode.MatchString(e.Reason)
	switch e.Status {
	case StatusSent:
		validReason = e.Reason == ""
	case StatusFailed, StatusSkipped:
	default:
		return MessageStatus{}, errors.New("unknown status")
	}
	if e.MessageID < 1 || e.CampaignID < 1 || !ValidChannel(e.Channel) || !validReason || e.Version < 1 {
		return MessageStatus{}, errors.New("missing or invalid field")
	}
	return e, nil
}

// ValidChannel reports whether name is a message channel.
func ValidChannel(name string) bool {
	return name == ChannelSMS || name == ChannelEmail
}

// DeclareExchange creates an exchange if it does not exist. Both the publisher
// and the consumers call it, so neither has to start first.
func DeclareExchange(ch *amqp.Channel, name string) error {
	return ch.ExchangeDeclare(name, amqp.ExchangeDirect, true, false, false, false, nil)
}
