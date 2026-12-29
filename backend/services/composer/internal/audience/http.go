package audience

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
)

const (
	requestTimeout = 5 * time.Second
	maxBodyBytes   = 1 << 10
)

// Register adds PUT /api/users/{id}/consents/{channel}.
func Register(mux *http.ServeMux, db *pgxpool.Pool) {
	mux.HandleFunc("PUT /api/users/{id}/consents/{channel}", func(w http.ResponseWriter, r *http.Request) {
		userID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || userID < 1 {
			respondError(w, http.StatusBadRequest, "the user ID must be a positive number")
			return
		}
		channel := r.PathValue("channel")
		if !events.ValidChannel(channel) {
			respondError(w, http.StatusBadRequest, "the channel must be sms or email")
			return
		}
		granted, err := parseGranted(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err != nil {
			respondError(w, http.StatusBadRequest, `the body must be {"granted": true} or {"granted": false}`)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		consent, err := SetConsent(ctx, db, userID, channel, granted)
		switch {
		case errors.Is(err, ErrNotFound):
			respondError(w, http.StatusNotFound, "user not found")
		case err != nil:
			slog.Error("changing a consent failed", "user_id", userID, "channel", channel, "error", err)
			respondError(w, http.StatusInternalServerError, "internal error")
		default:
			respond(w, http.StatusOK, consent)
		}
	})
}

func parseGranted(body io.Reader) (bool, error) {
	var request struct {
		Granted *bool `json:"granted"`
	}
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return false, err
	}
	if request.Granted == nil {
		return false, errors.New("granted is missing")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return false, errors.New("unexpected data after the object")
	}
	return *request.Granted, nil
}

func respondError(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
