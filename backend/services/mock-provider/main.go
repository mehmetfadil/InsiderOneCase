// Command mock-provider imitates an external SMS and email provider.
package main

import (
	"context"
	"net/http"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/health"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/service"
)

func main() {
	service.Main("mock-provider", service.Commands{"": run})
}

func run(ctx context.Context) error {
	mux := http.NewServeMux()
	health.RegisterLive(mux)
	return service.Serve(ctx, mux)
}
