package campaign

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/testenv"
)

// serve starts the API of one replica.
func (f fixture) serve() (url string, stopHub func()) {
	hubCtx, stop := context.WithCancel(ctx)
	hub := &Hub{}
	done := make(chan struct{})
	go func() { hub.Run(hubCtx, f.store.db); close(done) }()
	mux := http.NewServeMux()
	Register(mux, f.store.db, hub, true)
	server := httptest.NewServer(mux)
	f.t.Cleanup(func() {
		stop()
		<-done
		server.Close()
	})
	testenv.Eventually(f.t, "the hub listens", func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		return hub.listening
	})
	return server.URL, stop
}

type event struct{ name, data string }

// watch reads an event stream until it ends.
func (f fixture) watch(url string) <-chan event {
	f.t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		f.t.Fatalf("status %s", resp.Status)
	}
	events := make(chan event, 10_000)
	go func() {
		defer close(events)
		lines := bufio.NewScanner(resp.Body)
		lines.Buffer(nil, 1<<20)
		var e event
		for lines.Scan() {
			if name, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
				e.name = name
			} else if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				e.data = data
				events <- e
			}
		}
	}()
	return events
}

func call(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(data)
}

// TestEvents watches on one replica what another one writes.
func TestEvents(t *testing.T) {
	f := setup(t, nil)
	api, _ := f.serve()
	c := f.must(f.create(ctx, testBrief))
	events := f.watch(api + "/api/campaigns/events?campaign_id=1")

	if first := <-events; first.name != "campaigns" || !strings.Contains(first.data, `"mock_ai":true`) || !strings.Contains(first.data, `"id":1`) {
		t.Fatalf("first event: %+v", first)
	}
	if second := <-events; second.name != "campaign" || !strings.Contains(second.data, testBrief) {
		t.Fatalf("second event: %+v", second)
	}

	// Updates that come fast are merged. Holding the answer up makes sure that
	// some text arrives first and more of it as a delta.
	textSeen, deltaSeen := make(chan struct{}), make(chan struct{})
	var once, onceDelta sync.Once
	f.model.streamed = func(soFar string) {
		if len(soFar) > 40 {
			<-textSeen
		}
		if strings.HasSuffix(soFar, "}") && strings.Contains(soFar, "email_body") {
			<-deltaSeen
		}
	}
	f.start(fast)
	t.Cleanup(func() { // runs before the worker is stopped
		once.Do(func() { close(textSeen) })
		onceDelta.Do(func() { close(deltaSeen) })
	})
	streamed := map[string]string{}
	summary, deltas := false, 0
	timeout := time.After(15 * time.Second)
	for {
		var e event
		select {
		case e = <-events:
		case <-timeout:
			t.Fatal("no draft")
		}
		switch e.name {
		case "summary":
			summary = summary || strings.Contains(e.data, `"status":"draft"`)
		case "content_delta":
			var d delta
			if err := json.Unmarshal([]byte(e.data), &d); err != nil || d.CampaignID != c.ID || d.TurnID != 1 {
				t.Fatalf("delta %s: %v", e.data, err)
			}
			streamed[d.Field] += d.Text
			deltas++
			once.Do(func() { close(textSeen) })
			onceDelta.Do(func() { close(deltaSeen) })
		case "campaign":
			var got Campaign
			if err := json.Unmarshal([]byte(e.data), &got); err != nil {
				t.Fatal(err)
			}
			content := got.last().Content
			if got.Status != Draft {
				streamed = map[string]string{}
				if content != nil && content.SMS != "" {
					once.Do(func() { close(textSeen) })
					streamed = map[string]string{"sms": content.SMS, "email_subject": content.EmailSubject, "email_body": content.EmailBody}
				}
				continue
			}
			if !summary {
				t.Error("no summary before the draft")
			}
			if deltas == 0 || !strings.HasPrefix(content.SMS, streamed["sms"]) || !strings.HasPrefix(content.EmailBody, streamed["email_body"]) {
				t.Errorf("%d deltas: %q, want the beginning of %+v", deltas, streamed, content)
			}
			return
		}
	}
}

func TestStreamsEndWithTheHub(t *testing.T) {
	f := setup(t, nil)
	api, stop := f.serve()
	events := f.watch(api + "/api/campaigns/events")
	stop()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case _, open := <-events:
			if !open {
				if status, _ := call(t, "GET", api+"/api/campaigns/events", ""); status != http.StatusServiceUnavailable {
					t.Errorf("a new stream got %d", status)
				}
				return
			}
		case <-timeout:
			t.Fatal("the stream is still open")
		}
	}
}

func TestAPI(t *testing.T) {
	f := setup(t, nil)
	api, _ := f.serve()
	api += "/api/campaigns"

	status, body := call(t, "POST", api, `{"brief":"`+testBrief+`"}`)
	// Everything the interface expects, also when it is empty.
	want := `"approved_at":null,"version":1,"turns":[{"id":1,"kind":"brief","message":"` + testBrief + `","status":"generating","segment":null,` +
		`"ignored_parts":[],"audience_change_refused":false,"content":null,"checks":null,"retry":null,"problem":null}]}`
	if status != http.StatusOK || !strings.Contains(body, want) {
		t.Errorf("create: %d %s", status, body)
	}
	f.start(fast)
	c := f.settled(1)
	status, body = call(t, "GET", api+"/1", "")
	for _, part := range []string{`"everyone":false,"conditions":[{"type":"city","cities":["Ankara"]}],"matched":3,"recipients":{"sms":2,"email":1}`,
		`"edited":false`, `"over_limit":[]`, `"changed_values":[]`} {
		if status != http.StatusOK || !strings.Contains(body, part) {
			t.Errorf("get: %d %s, want %s", status, body, part)
		}
	}
	next := func(changes int64) string { return strconv.FormatInt(c.Version+changes, 10) }

	for _, test := range []struct {
		method, path, body string
		status             int
		code               string
	}{
		{"GET", "/99", "", 404, "not_found"},
		{"GET", "/abc", "", 404, "not_found"},
		{"POST", "", `{"brief":"  "}`, 400, "invalid_request"},
		{"POST", "", `{}`, 400, "invalid_request"},
		{"POST", "", `{"brief":`, 400, "invalid_request"},
		{"POST", "", `{"brief":"a\u0000b"}`, 400, "invalid_request"},
		{"POST", "", `{"brief":"` + strings.Repeat("a", 4001) + `"}`, 400, "invalid_request"},
		{"POST", "/1/messages", `{"message":"Shorter"}`, 400, "invalid_request"},
		{"POST", "/1/messages", `{"version":1,"message":"Shorter"}`, 409, "stale_version"},
		{"POST", "/1/regenerate", `{"version":1,"brief":"x"}`, 409, "stale_version"},
		{"POST", "/1/cancel", `{"version":` + next(0) + `}`, 400, "invalid_request"},
		{"PUT", "/1/content", `{"version":1,"sms":"a","email_subject":"b","email_body":"c"}`, 409, "stale_version"},
		{"PUT", "/1/content", `{"version":` + next(0) + `,"sms":"a"}`, 400, "invalid_request"},
		{"PUT", "/1/content", `{"version":` + next(0) + `,"sms":"a","email_subject":"b","email_body":"c"}`, 200, ""},
		{"POST", "/1/retry", "", 200, ""},
		{"POST", "/1/approve", `{}`, 400, "invalid_request"},
		{"POST", "/99/approve", `{"version":1}`, 404, "not_found"},
		{"POST", "/1/approve", `{"version":1}`, 409, "stale_version"},
		{"PUT", "/1/content", `{"version":` + next(1) + `,"sms":"a","email_subject":"{{x}}","email_body":"c"}`, 200, ""},
		{"POST", "/1/approve", `{"version":` + next(2) + `}`, 409, "approval_blocked"},
		{"PUT", "/1/content", `{"version":` + next(2) + `,"sms":"a","email_subject":"b","email_body":"c"}`, 200, ""},
		{"POST", "/1/approve", `{"version":` + next(3) + `}`, 200, ""},
		{"POST", "/1/approve", `{"version":` + next(3) + `}`, 200, ""},
		{"POST", "/1/messages", `{"version":` + next(4) + `,"message":"Shorter"}`, 409, "locked"},
	} {
		status, body := call(t, test.method, api+test.path, test.body)
		var answer struct{ Error, Code string }
		if err := json.Unmarshal([]byte(body), &answer); err != nil || status != test.status || answer.Code != test.code {
			t.Errorf("%s %s %.60s: %d %s", test.method, test.path, test.body, status, body)
		}
	}
}
