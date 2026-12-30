package stats

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/events"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/tracking/migrations"
)

const (
	none      = `{"sent":0,"failed":0,"skipped":0,"failed_reasons":[],"skipped_reasons":[]}`
	oneSent   = `{"sent":1,"failed":0,"skipped":0,"failed_reasons":[],"skipped_reasons":[]}`
	campaign1 = `{"campaign_id":1,"channels":{"sms":` + oneSent + `,"email":` + none + `}}`
	campaign2 = `{"campaign_id":2,"channels":{"sms":` + none +
		`,"email":{"sent":0,"failed":0,"skipped":1,"failed_reasons":[],"skipped_reasons":[{"reason":"no_consent_record","count":1}]}}}`
)

func serve(t *testing.T, l *live) string {
	t.Helper()
	server := httptest.NewServer(l)
	t.Cleanup(server.Close)
	return server.URL
}

func newLive(db *pgxpool.Pool) *live {
	return &live{db: db, stopping: context.Background(), interval: 20 * time.Millisecond, keepAlive: time.Hour}
}

// open returns a function that reads the next block of the stream, or "" at its end.
func open(t *testing.T, url string) func() string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if got := resp.Header.Get("Content-Type"); resp.StatusCode != http.StatusOK || got != "text/event-stream" {
		t.Fatalf("%s with content type %q", resp.Status, got)
	}
	lines := bufio.NewScanner(resp.Body)
	return func() string {
		var block []string
		for lines.Scan() && lines.Text() != "" {
			block = append(block, lines.Text())
		}
		return strings.Join(block, "\n")
	}
}

func expectStats(t *testing.T, got string, campaigns ...string) {
	t.Helper()
	if want := "event: stats\ndata: {\"campaigns\":[" + strings.Join(campaigns, ",") + "]}"; got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestStreamSendsEverythingFirstAndThenTheChanges(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	url := serve(t, newLive(db))

	next := open(t, url)
	expectStats(t, next()) // the browser has to know that there are no results yet
	count(t, db, status(1, 1, events.StatusSent, ""))
	expectStats(t, next(), campaign1)
	skipped := status(2, 1, events.StatusSkipped, events.ReasonNoConsentRecord)
	skipped.CampaignID, skipped.Channel = 2, events.ChannelEmail
	count(t, db, skipped)
	expectStats(t, next(), campaign2)

	expectStats(t, open(t, url)(), campaign1, campaign2) // after a reconnect
}

func TestStreamIsLimitedToOneEventPerInterval(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	l := newLive(db)
	l.interval = 300 * time.Millisecond
	next := open(t, serve(t, l))
	next()
	began := time.Now()
	for id := range int64(20) {
		count(t, db, status(id+1, 1, events.StatusSent, ""))
	}
	received := 0
	for sent := false; !sent; received++ {
		sent = strings.Contains(next(), `"sent":20`)
	}
	if most := int(time.Since(began)/l.interval) + 1; received > most {
		t.Errorf("%d events in %s, want at most %d", received, time.Since(began), most)
	}
}

func TestQuietStreamStaysAlive(t *testing.T) {
	l := newLive(testenv.Database(t, migrations.FS))
	l.keepAlive = 50 * time.Millisecond
	next := open(t, serve(t, l))
	next()
	if got := next(); got != ": keep-alive" {
		t.Errorf("got %q", got)
	}
}

func TestStreamEndsWhenTheServiceStops(t *testing.T) {
	l := newLive(testenv.Database(t, migrations.FS))
	stopping, stop := context.WithCancel(context.Background())
	l.stopping = stopping
	next := open(t, serve(t, l))
	next()
	stop()
	began := time.Now()
	if got := next(); got != "" {
		t.Errorf("got %q", got)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("the stream ended after %s", took)
	}
}

func TestStreamWithoutADatabase(t *testing.T) {
	db := testenv.Database(t, migrations.FS)
	url := serve(t, newLive(db))
	next := open(t, url)
	next()
	db.Close()
	if got := next(); got != "" { // so that the browser shows that it is not live
		t.Errorf("got %q", got)
	}
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("got %s", resp.Status)
	}
}
