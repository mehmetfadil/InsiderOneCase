package health

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func pass(context.Context) error { return nil }

func fail(context.Context) error { return errors.New("secret detail") }

func newServer(t *testing.T, checks map[string]Check) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	RegisterLive(mux)
	RegisterReady(mux, checks)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestReady(t *testing.T) {
	tests := []struct {
		name     string
		checks   map[string]Check
		wantErr  bool
		wantBody string
	}{
		{"all dependencies up", map[string]Check{"postgres": pass, "rabbitmq": pass}, false,
			`{"postgres":"ok","rabbitmq":"ok"}`},
		{"one dependency down", map[string]Check{"postgres": pass, "rabbitmq": fail}, true,
			`{"postgres":"ok","rabbitmq":"unavailable"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newServer(t, tt.checks)
			var body strings.Builder
			err := Probe(srv.URL+"/health/ready", &body)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Probe error = %v, wantErr %v", err, tt.wantErr)
			}
			if got := strings.TrimSpace(body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
		})
	}
}

func TestReadyGivesChecksADeadline(t *testing.T) {
	srv := newServer(t, map[string]Check{"slow": func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); !ok {
			return errors.New("no deadline")
		}
		return nil
	}})
	if err := Probe(srv.URL+"/health/ready", &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
}

func TestLiveIgnoresDependencies(t *testing.T) {
	srv := newServer(t, map[string]Check{"postgres": fail})
	if err := Probe(srv.URL+"/health/live", &strings.Builder{}); err != nil {
		t.Fatalf("liveness must not depend on readiness checks: %v", err)
	}
}

func TestProbeFailsWhenNothingListens(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if err := Probe(srv.URL, &strings.Builder{}); err == nil {
		t.Fatal("Probe succeeded against a closed server")
	}
}
