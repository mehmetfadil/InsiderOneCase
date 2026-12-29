// Package provider imitates an external SMS and email provider that sometimes
// fails. It is not internal, so that delivery's tests can send to it.
package provider

import (
	"encoding/json"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"sync/atomic"
	"time"
)

const (
	maxBody      = 1 << 20
	maxKeyLength = 200
	retryAfter   = time.Second
)

var phoneNumber = regexp.MustCompile(`^\+[0-9]{8,15}$`)

// Faults are the shares of the requests that go wrong, in percent.
type Faults struct {
	TemporaryError float64
	RateLimit      float64
	Delay          float64
	// Drop accepts the message and closes the connection without a response.
	Drop float64
	// MaxDelay is the longest delay. The delays are spread evenly up to it.
	MaxDelay time.Duration
}

type message struct {
	Channel   string `json:"channel"`
	Recipient string `json:"recipient"`
	Subject   string `json:"subject"`
	Body      string `json:"body"`
}

// Handler serves POST /messages, and GET /accepted for tests and checks.
func Handler(store *Store, faults Faults) http.Handler {
	h := &handler{store: store, faults: faults}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /messages", h.send)
	mux.HandleFunc("GET /accepted", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(store.Accepted())
	})
	return mux
}

type handler struct {
	store       *Store
	faults      Faults
	rateLimited atomic.Int64
}

func (h *handler) send(w http.ResponseWriter, r *http.Request) {
	received := time.Now()
	key := r.Header.Get("Idempotency-Key")
	var m message
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&m); err != nil || !validKey(key) {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	// One line per request, to check the rate that the provider sees.
	log := func(result string) {
		slog.Info("request", "channel", m.Channel, "key", key, "result", result, "received_us", received.UnixMicro())
	}

	if !validRecipient(m) {
		log("invalid")
		http.Error(w, "invalid recipient", http.StatusUnprocessableEntity)
		return
	}
	if h.store.Known(key) {
		log("known")
		w.WriteHeader(http.StatusOK)
		return
	}

	// One roll per request, so the shares do not influence each other.
	roll := rand.Float64() * 100
	hit := func(percent float64) bool {
		roll -= percent
		return roll < 0
	}
	if hit(h.faults.TemporaryError) {
		log("temporary error")
		http.Error(w, "temporary error", http.StatusServiceUnavailable)
		return
	}
	if hit(h.faults.RateLimit) {
		log("rate limited")
		w.Header().Set("Retry-After", h.retryAfter())
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}

	isNew, err := h.store.Accept(key)
	if err != nil {
		slog.Error("saving a key failed", "error", err)
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}
	if !isNew { // a request with the same key was faster
		log("known")
		w.WriteHeader(http.StatusOK)
		return
	}
	log("accepted")
	if hit(h.faults.Delay) {
		select {
		case <-time.After(time.Duration(rand.Float64() * float64(h.faults.MaxDelay))):
		case <-r.Context().Done():
			return
		}
	} else if hit(h.faults.Drop) {
		panic(http.ErrAbortHandler) // closes the connection without a response
	}
	w.WriteHeader(http.StatusOK)
}

// retryAfter alternates between the two formats that HTTP allows.
func (h *handler) retryAfter() string {
	if h.rateLimited.Add(1)%2 == 1 {
		return strconv.Itoa(int(retryAfter.Seconds()))
	}
	// A date has whole seconds. Rounding up keeps the wait from being too short.
	return time.Now().Add(retryAfter + time.Second).UTC().Format(http.TimeFormat)
}

func validKey(key string) bool {
	return key != "" && len(key) <= maxKeyLength
}

func validRecipient(m message) bool {
	switch m.Channel {
	case "sms":
		return phoneNumber.MatchString(m.Recipient)
	case "email":
		address, err := mail.ParseAddress(m.Recipient)
		return err == nil && address.Address == m.Recipient
	}
	return false
}
