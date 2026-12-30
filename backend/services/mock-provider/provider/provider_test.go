package provider

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const validSMS = `{"channel":"sms","recipient":"+900000000001","body":"Hi"}`

func start(t *testing.T, path string, faults Faults) (*Store, *httptest.Server) {
	t.Helper()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(Handler(store, faults))
	t.Cleanup(func() { server.Close(); store.Close() })
	return store, server
}

func post(server *httptest.Server, key, body string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodPost, server.URL+"/messages", strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.GetBody = nil // the client must not retry on its own
	req.Header.Set("Idempotency-Key", key)
	resp, err := server.Client().Do(req)
	if err == nil {
		resp.Body.Close()
	}
	return resp, err
}

func expectStatus(t *testing.T, server *httptest.Server, key, body string, want int) *http.Response {
	t.Helper()
	resp, err := post(server, key, body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != want {
		t.Fatalf("status %d, want %d", resp.StatusCode, want)
	}
	return resp
}

func TestParallelRequestsWithOneKeyAreAcceptedOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys")
	store, _ := start(t, path, Faults{})
	// Not over HTTP, where the requests rarely overlap.
	const keys = 100
	var accepted atomic.Int32
	for i := range keys {
		begin := make(chan struct{})
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() {
				<-begin
				isNew, err := store.Accept(strconv.Itoa(i))
				if err != nil {
					t.Error(err)
				}
				if isNew {
					accepted.Add(1)
				}
			})
		}
		close(begin)
		wg.Wait()
	}
	if n := accepted.Load(); n != keys {
		t.Errorf("%d keys accepted %d times", keys, n)
	}
	if content, _ := os.ReadFile(path); strings.Count(string(content), "\n") != keys {
		t.Errorf("file holds %d lines, want %d", strings.Count(string(content), "\n"), keys)
	}
}

func TestWaitingKeysAreSavedTogether(t *testing.T) {
	const keys = 50
	path := filepath.Join(t.TempDir(), "keys")
	store, _ := start(t, path, Faults{})
	store.saving.Lock() // as if a write was running
	var accepted, answered atomic.Int32
	var wg sync.WaitGroup
	for i := range 2 * keys { // every key twice
		wg.Go(func() {
			isNew, err := store.Accept(strconv.Itoa(i % keys))
			answered.Add(1)
			if err != nil {
				t.Error(err)
			}
			if isNew {
				accepted.Add(1)
			}
		})
	}
	waiting := func() int {
		store.mu.Lock()
		defer store.mu.Unlock()
		return len(store.next.keys)
	}
	for deadline := time.Now().Add(10 * time.Second); waiting() < keys && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if n := waiting(); n != keys {
		t.Errorf("%d keys wait for the next write, want %d", n, keys)
	}
	if n := answered.Load(); n != 0 || len(store.Accepted()) != 0 {
		t.Errorf("%d answers before the keys were on disk", n)
	}
	store.saving.Unlock()
	wg.Wait()

	if n := accepted.Load(); n != keys {
		t.Errorf("%d keys accepted %d times", keys, n)
	}
	reopened, _ := start(t, path, Faults{})
	if n := len(reopened.Accepted()); n != keys {
		t.Errorf("%d keys on disk, want %d", n, keys)
	}
}

func TestFailedWriteAcceptsNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys")
	store, server := start(t, path, Faults{})
	file := store.file
	closed, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	store.file = closed
	expectStatus(t, server, "a", validSMS, http.StatusInternalServerError)
	if store.Known("a") {
		t.Error("the key was accepted although it is not on disk")
	}
	store.file = file
	expectStatus(t, server, "a", validSMS, http.StatusOK)
	if n := store.Accepted()["a"]; n != 1 {
		t.Errorf("accepted %d times after the write worked again", n)
	}
}

func TestKeysSurviveARestartAndACutOffWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys")
	if err := os.WriteFile(path, []byte("whole\ncut"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, server := start(t, path, Faults{TemporaryError: 100})
	expectStatus(t, server, "whole", validSMS, http.StatusOK) // known keys never fail
	expectStatus(t, server, "cut", validSMS, http.StatusServiceUnavailable)

	_, server = start(t, path, Faults{})
	expectStatus(t, server, "cut", validSMS, http.StatusOK)
	store, _ := start(t, path, Faults{})
	if got := store.Accepted(); len(got) != 2 || got["whole"] != 1 || got["cut"] != 1 {
		t.Errorf("accepted %v", got)
	}
}

func TestFaults(t *testing.T) {
	path := func() string { return filepath.Join(t.TempDir(), "keys") }

	store, server := start(t, path(), Faults{RateLimit: 100})
	first := expectStatus(t, server, "a", validSMS, http.StatusTooManyRequests).Header.Get("Retry-After")
	if _, err := strconv.Atoi(first); err != nil {
		t.Errorf("Retry-After %q is not in seconds", first)
	}
	second := expectStatus(t, server, "a", validSMS, http.StatusTooManyRequests).Header.Get("Retry-After")
	if at, err := http.ParseTime(second); err != nil || time.Until(at) < 900*time.Millisecond {
		t.Errorf("Retry-After %q is not a date in at least a second", second)
	}
	if len(store.Accepted()) != 0 {
		t.Error("a refused message was accepted")
	}

	store, server = start(t, path(), Faults{Drop: 100})
	if _, err := post(server, "a", validSMS); err == nil {
		t.Error("got a response, want a dropped connection")
	}
	if store.Accepted()["a"] != 1 {
		t.Error("the message was not accepted before the connection dropped")
	}

	_, server = start(t, path(), Faults{Delay: 100, MaxDelay: 100 * time.Millisecond})
	began := time.Now()
	for i := range 10 {
		expectStatus(t, server, strconv.Itoa(i), validSMS, http.StatusOK)
	}
	if time.Since(began) < 50*time.Millisecond {
		t.Error("the responses were not delayed")
	}
}

func TestInvalidRequestsArePermanentErrors(t *testing.T) {
	store, server := start(t, filepath.Join(t.TempDir(), "keys"), Faults{TemporaryError: 100})
	expectStatus(t, server, "a", `{"channel":"sms","recipient":"12","body":"Hi"}`, http.StatusUnprocessableEntity)
	expectStatus(t, server, "a", `{"channel":"email","recipient":"nobody","body":"Hi"}`, http.StatusUnprocessableEntity)
	expectStatus(t, server, "", validSMS, http.StatusBadRequest)
	expectStatus(t, server, "a", `x`, http.StatusBadRequest)
	if len(store.Accepted()) != 0 {
		t.Error("an invalid request was accepted")
	}
}
