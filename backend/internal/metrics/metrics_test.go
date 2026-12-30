package metrics_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/metrics"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/delivery/migrations"
)

func TestMetrics(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	requests := metrics.NewCounter("requests_total", "Requests.", "channel", "outcome")
	requests.Add(0, "sms", "accepted")
	requests.Add(1, "email", "accepted")
	requests.Add(1, "email", "accepted")
	rate := metrics.NewGauge("rate", "Rate.")
	rate.Set(3)
	rate.Set(1.5)
	mux := http.NewServeMux()
	metrics.Register(mux, requests,
		metrics.NewQuery(db, "rows", "Rows.", `SELECT 7, 'a', 'say "b"'`, "first", "second"), rate)
	get := func() string {
		answer := httptest.NewRecorder()
		mux.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if answer.Code != http.StatusOK {
			t.Fatalf("status %d", answer.Code)
		}
		return answer.Body.String()
	}

	const before = `# HELP requests_total Requests.
# TYPE requests_total counter
requests_total{channel="email",outcome="accepted"} 2
requests_total{channel="sms",outcome="accepted"} 0
`
	const query = `# HELP rows Rows.
# TYPE rows gauge
rows{first="a",second="say \"b\""} 7
`
	const after = `# HELP rate Rate.
# TYPE rate gauge
rate 1.5
`
	if got := get(); got != before+query+after {
		t.Errorf("got:\n%s", got)
	}
	db.Close()
	if got := get(); got != before+after {
		t.Errorf("without a database, got:\n%s", got)
	}
}
