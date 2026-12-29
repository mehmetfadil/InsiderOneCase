// Package health provides the liveness and readiness endpoints and the probe
// that container health checks use to call them.
package health

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

const (
	checkTimeout = 2 * time.Second
	probeTimeout = 4 * time.Second
)

// Check reports whether a dependency is usable. It must respect ctx.
type Check func(ctx context.Context) error

// RegisterLive adds GET /health/live, which answers 200 while the process runs.
func RegisterLive(mux *http.ServeMux) {
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, http.StatusOK, map[string]string{"status": "ok"})
	})
}

// RegisterReady adds GET /health/ready, which answers 200 only when every check
// passes and 503 otherwise. Error details go to the log, not to the client.
func RegisterReady(mux *http.ServeMux, checks map[string]Check) {
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), checkTimeout)
		defer cancel()

		status := http.StatusOK
		result := make(map[string]string, len(checks))
		for name, check := range checks {
			result[name] = "ok"
			if err := check(ctx); err != nil {
				slog.Warn("readiness check failed", "dependency", name, "error", err)
				result[name] = "unavailable"
				status = http.StatusServiceUnavailable
			}
		}
		respond(w, status, result)
	})
}

func respond(w http.ResponseWriter, status int, body map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// Probe requests url, copies the response body to out and returns an error
// unless the answer is 200.
func Probe(url string, out io.Writer) error {
	client := http.Client{Timeout: probeTimeout}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if _, err := io.Copy(out, resp.Body); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: %s", resp.Status)
	}
	return nil
}
