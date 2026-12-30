package sending

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/metrics"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/delivery/migrations"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/mock-provider/provider"
)

func TestMetricsCountTheRequests(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	p := startProvider(t, provider.Faults{}, func(n int, w http.ResponseWriter) bool {
		switch n {
		case 1:
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 3:
			panic(http.ErrAbortHandler)
		default:
			return false
		}
		return true
	})
	addMessages(t, db, 1)
	execute(t, db, `INSERT INTO messages (campaign_id, channel, user_id, recipient, subject, body, next_attempt_at)
		VALUES (1, 'email', 1, 'a@example.com', 'S', 'Hi', now() + interval '1 hour')`)
	s := newSender(db, p.url)
	run(t, s)
	testenv.Eventually(t, "message sent", func() bool {
		return testenv.Count(t, db, `SELECT count(*) FROM messages WHERE status = 'sent'`) == 1
	})
	s.counters.updateRate(2 * time.Second)

	checkMetrics(t, s,
		`delivery_requests_total{channel="sms",outcome="accepted"} 1`,
		`delivery_requests_total{channel="sms",outcome="rate_limited"} 1`,
		`delivery_requests_total{channel="sms",outcome="temporary_error"} 1`,
		`delivery_requests_total{channel="sms",outcome="unknown"} 1`,
		`delivery_requests_total{channel="email",outcome="accepted"} 0`,
		`delivery_retries_total{channel="sms"} 2`, // a 429 does not use up a retry
		`delivery_send_rate{channel="sms"} 2`,
		`delivery_backlog{channel="email"} 1`,
		`delivery_backlog{channel="sms"} 0`,
	)
}

// A message that cannot even be made into a request fails without one.
func TestMetricsDoNotCountAMessageThatWasNotRequested(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	addMessages(t, db, 1)
	s := newSender(db, "http://not a host")
	run(t, s)
	testenv.Eventually(t, "message failed", func() bool {
		return testenv.Count(t, db, `SELECT count(*) FROM messages
			WHERE status = 'failed' AND reason = 'invalid_message' AND attempts = 0 AND first_attempt_at IS NULL`) == 1
	})
	s.counters.updateRate(time.Second)
	checkMetrics(t, s,
		`delivery_requests_total{channel="sms",outcome="rejected"} 0`,
		`delivery_send_rate{channel="sms"} 0`,
	)
}

func checkMetrics(t *testing.T, s *Sender, lines ...string) {
	t.Helper()
	mux := http.NewServeMux()
	metrics.Register(mux, s.Metrics()...)
	answer := httptest.NewRecorder()
	mux.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for _, want := range lines {
		if !strings.Contains(answer.Body.String(), want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if t.Failed() {
		t.Log(answer.Body.String())
	}
}
