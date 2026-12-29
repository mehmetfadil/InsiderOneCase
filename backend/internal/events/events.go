// Package events defines the messages that services exchange over RabbitMQ.
package events

import (
	"encoding/json"
	"errors"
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

	ChannelSMS   = "sms"
	ChannelEmail = "email"
)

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

// ValidChannel reports whether name is a message channel.
func ValidChannel(name string) bool {
	return name == ChannelSMS || name == ChannelEmail
}

// DeclareComposerExchange creates the exchange if it does not exist. Both the
// publisher and the consumers call it, so neither has to start first.
func DeclareComposerExchange(ch *amqp.Channel) error {
	return ch.ExchangeDeclare(ComposerExchange, amqp.ExchangeDirect, true, false, false, false, nil)
}
