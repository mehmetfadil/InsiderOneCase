// Package service runs a backend process: logging, signals, the HTTP server
// with graceful shutdown, and the container health check command.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/health"
)

const (
	port = "8080"
	// Must fit in stop_grace_period in docker-compose.yml, together with the time
	// a service needs to close its connections afterwards.
	shutdownTimeout = 8 * time.Second
)

// Commands maps the first command line argument to what it runs. The empty name
// is the service itself.
type Commands map[string]func(ctx context.Context) error

// Main runs the requested command until it returns or gets SIGINT or SIGTERM,
// and exits non-zero on failure.
//
// Called as "<binary> healthcheck <path>" it probes the already running service
// instead, because the final image has no shell or HTTP client.
func Main(name string, commands Commands) {
	if len(os.Args) == 3 && os.Args[1] == "healthcheck" {
		if err := health.Probe("http://127.0.0.1:"+port+os.Args[2], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", name))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := commands.run(ctx, os.Args[1:]); err != nil {
		slog.Error("service failed", "error", err)
		os.Exit(1)
	}
	slog.Info("service stopped")
}

func (c Commands) run(ctx context.Context, args []string) error {
	name := strings.Join(args, " ")
	command, ok := c[name]
	if !ok {
		return fmt.Errorf("unknown command %q", name)
	}
	return command(ctx)
}

// Serve serves HTTP until ctx is done, then lets running requests finish.
func Serve(ctx context.Context, handler http.Handler) error {
	ln, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return err
	}
	slog.Info("listening", "address", ln.Addr().String())
	return serve(ctx, ln, handler)
}

func serve(ctx context.Context, ln net.Listener, handler http.Handler) error {
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return errors.Join(fmt.Errorf("graceful shutdown: %w", err), srv.Close())
	}
	return nil
}
