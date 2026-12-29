// Package events defines the messages that services exchange over RabbitMQ.
package events

import (
	"encoding/json"
	"errors"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	// ComposerExchange receives every event that composer publishes.
	ComposerExchange = "composer.events"
	// ConsentChangedKey is the routing key of ConsentChanged events.
	ConsentChangedKey = "consent.changed"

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

// ValidChannel reports whether name is a message channel.
func ValidChannel(name string) bool {
	return name == ChannelSMS || name == ChannelEmail
}

// DeclareComposerExchange creates the exchange if it does not exist. Both the
// publisher and the consumers call it, so neither has to start first.
func DeclareComposerExchange(ch *amqp.Channel) error {
	return ch.ExchangeDeclare(ComposerExchange, amqp.ExchangeDirect, true, false, false, false, nil)
}
