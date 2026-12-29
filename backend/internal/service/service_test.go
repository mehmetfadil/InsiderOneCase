package service

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

func TestServeFinishesRunningRequestsOnShutdown(t *testing.T) {
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "done")
	})

	served := make(chan error, 1)
	go func() { served <- serve(ctx, ln, handler) }()

	type result struct {
		body string
		err  error
	}
	response := make(chan result, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			response <- result{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		response <- result{string(body), err}
	}()

	<-started
	cancel()
	select {
	case err := <-served:
		t.Fatalf("serve returned while a request was running: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)

	if got := <-response; got.err != nil || got.body != "done" {
		t.Errorf("running request got %+v, want body done", got)
	}
	if err := <-served; err != nil {
		t.Errorf("serve = %v, want nil after a graceful shutdown", err)
	}
}

func TestServeReturnsListenerFailure(t *testing.T) {
	ln := listen(t)
	ln.Close()
	if err := serve(context.Background(), ln, http.NotFoundHandler()); err == nil {
		t.Fatal("serve = nil, want an error for a closed listener")
	}
}

func TestCommands(t *testing.T) {
	var ran string
	record := func(name string) func(context.Context) error {
		return func(context.Context) error { ran = name; return nil }
	}
	commands := Commands{"": record("serve"), "migrate": record("migrate")}

	for _, tt := range []struct {
		args []string
		want string
	}{{nil, "serve"}, {[]string{"migrate"}, "migrate"}} {
		if err := commands.run(context.Background(), tt.args); err != nil || ran != tt.want {
			t.Errorf("run(%q) ran %q with error %v, want %q", tt.args, ran, err, tt.want)
		}
	}
	if err := commands.run(context.Background(), []string{"migrat"}); err == nil {
		t.Error("an unknown command must fail instead of starting the service")
	}
}
