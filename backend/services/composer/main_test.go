package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/campaign"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/migrations"
)

// The API answers only as localhost. Containers still reach the health check
// and the metrics by service name.
func TestHostCheck(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	handler := routes(db, nil, &campaign.Hub{}, true)
	get := func(request string) int {
		method, path, _ := strings.Cut(request, " ")
		r := httptest.NewRequest(method, path, nil)
		r.Host = "composer:8080"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	for _, request := range []string{"GET /api/campaigns/events", "GET /api/campaigns/1", "POST /api/campaigns", "POST /api/campaigns/1/approve", "PUT /api/users/1/consents/sms"} {
		if status := get(request); status != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", request, status)
		}
	}
	for _, request := range []string{"GET /health/live", "GET /health/ready", "GET /metrics"} {
		if status := get(request); status != http.StatusOK {
			t.Errorf("%s: %d, want 200", request, status)
		}
	}
}
