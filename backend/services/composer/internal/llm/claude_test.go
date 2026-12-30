package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const secretKey = "sk-ant-secret"

var testRequest = Request{
	System: "the system prompt",
	Input:  json.RawMessage(`{"brief":"private brief"}`),
	Schema: json.RawMessage(`{"type":"object","properties":{"zebra":{"type":"string"},"apple":{"type":"string"}},"required":["zebra","apple"],"additionalProperties":false}`),
}

// serve answers like the Claude API and returns a client for it.
func serve(t *testing.T, handler http.HandlerFunc) *Claude {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewClaude(secretKey, "claude-test", option.WithBaseURL(server.URL))
}

// answer streams the texts and ends with the stop reason, if there is one.
func answer(w http.ResponseWriter, stop string, texts ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	event := func(name, data string) { fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data) }
	event("message_start", `{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"model":"claude-test","stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}}`)
	event("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`)
	event("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"thoughts"}}`)
	event("content_block_stop", `{"type":"content_block_stop","index":0}`)
	event("ping", `{"type":"ping"}`)
	event("content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`)
	for _, text := range texts {
		quoted, _ := json.Marshal(text)
		event("content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":`+string(quoted)+`}}`)
	}
	if stop == "" {
		return
	}
	event("content_block_stop", `{"type":"content_block_stop","index":1}`)
	event("message_delta", `{"type":"message_delta","delta":{"stop_reason":"`+stop+`","stop_sequence":null},"usage":{"output_tokens":5}}`)
	event("message_stop", `{"type":"message_stop"}`)
}

func TestClaudeRequestAndAnswer(t *testing.T) {
	var body string
	var header http.Header
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body, header = string(data), r.Header
		answer(w, "end_turn", `{"zebra":`, `"ş"}`)
	})
	var received []string
	got, err := client.Complete(context.Background(), testRequest, func(soFar string) { received = append(received, soFar) })
	if err != nil || got != `{"zebra":"ş"}` {
		t.Fatalf("got %q, %v", got, err)
	}
	if strings.Join(received, "|") != `{"zebra":|{"zebra":"ş"}` {
		t.Errorf("received %q", received)
	}

	var sent struct {
		Model        string
		Stream       bool
		MaxTokens    int `json:"max_tokens"`
		System       []struct{ Text string }
		Messages     []struct{ Content []struct{ Text string } }
		OutputConfig struct{ Format struct{ Type string } } `json:"output_config"`
	}
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Model != "claude-test" || !sent.Stream || sent.MaxTokens != maxTokens || sent.OutputConfig.Format.Type != "json_schema" {
		t.Errorf("request: %+v", sent)
	}
	if sent.System[0].Text != testRequest.System || sent.Messages[0].Content[0].Text != string(testRequest.Input) {
		t.Errorf("prompt: %+v", sent)
	}
	if strings.Index(body, `"zebra":{`) > strings.Index(body, `"apple":{`) {
		t.Error("the properties of the schema lost their order")
	}
	if !strings.Contains(fmt.Sprint(header), secretKey) {
		t.Error("the API key was not sent")
	}
}

func TestClaudeFailures(t *testing.T) {
	status := func(code int, kind string, headers ...string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			for i := 0; i+1 < len(headers); i += 2 {
				w.Header().Set(headers[i], headers[i+1])
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			// The API may quote the request.
			fmt.Fprintf(w, `{"type":"error","error":{"type":%q,"message":"private brief %s"}}`, kind, secretKey)
		}
	}
	inStream := func(kind string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			answer(w, "", `{"zebra":"private answer`)
			fmt.Fprintf(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":%q,\"message\":\"private brief\"}}\n\n", kind)
		}
	}
	stopped := func(reason string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { answer(w, reason, `{"zebra":"private answer`) }
	}
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    Failure
		wait    time.Duration
	}{
		{"refusal", stopped("refusal"), Refused, 0},
		{"token limit", stopped("max_tokens"), Invalid, 0},
		{"schema failure", stopped("schema_enforcement_failed"), Invalid, 0},
		{"no end", stopped(""), Unavailable, 0},
		{"bad request", status(400, "invalid_request_error"), Rejected, 0},
		{"wrong key", status(401, "authentication_error"), Rejected, 0},
		{"unknown model", status(404, "not_found_error"), Rejected, 0},
		{"rate limit", status(429, "rate_limit_error", "Retry-After", "90"), Unavailable, 90 * time.Second},
		{"server error", status(500, "api_error"), Unavailable, 0},
		{"overloaded", status(529, "overloaded_error"), Unavailable, 0},
		{"overloaded in the stream", inStream("overloaded_error"), Unavailable, 0},
		{"rejected in the stream", inStream("invalid_request_error"), Rejected, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			client := serve(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				test.handler(w, r)
			})
			_, err := client.Complete(context.Background(), testRequest, nil)
			checkError(t, err, test.want)
			var failure *Error
			if errors.As(err, &failure) && failure.RetryAfter != test.wait {
				t.Errorf("Retry-After: got %s, want %s", failure.RetryAfter, test.wait)
			}
			if calls != 1 {
				t.Errorf("%d calls, want 1: the SDK must not retry", calls)
			}
		})
	}

	t.Run("unreachable", func(t *testing.T) {
		client := NewClaude(secretKey, "claude-test", option.WithBaseURL("http://127.0.0.1:1"))
		_, err := client.Complete(context.Background(), testRequest, nil)
		checkError(t, err, Unavailable)
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		client := serve(t, func(w http.ResponseWriter, r *http.Request) {
			// The server notices a closed connection only after it read the body.
			_, _ = io.Copy(io.Discard, r.Body)
			cancel()
			<-r.Context().Done()
		})
		if _, err := client.Complete(ctx, testRequest, nil); !errors.Is(err, context.Canceled) {
			t.Errorf("got %v", err)
		}
	})
}

func checkError(t *testing.T, err error, want Failure) {
	t.Helper()
	var failure *Error
	if !errors.As(err, &failure) || failure.Failure != want {
		t.Fatalf("got %v, want %s", err, want)
	}
	if text := fmt.Sprintf("%v %+v %#v", err, err, *failure); strings.Contains(text, "private") || strings.Contains(text, secretKey) {
		t.Errorf("the error reveals the request, the answer or the key: %s", text)
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for header, want := range map[string]time.Duration{
		"":                              0,
		"soon":                          0,
		"-5":                            0,
		"120":                           2 * time.Minute,
		"99999999999999":                maxRetryAfter,
		"Fri, 02 Jan 2026 03:05:05 GMT": time.Minute,
		"Fri, 02 Jan 2026 03:00:00 GMT": 0,
	} {
		if got := retryAfter(header, now); got != want {
			t.Errorf("retryAfter(%q) = %s, want %s", header, got, want)
		}
	}
}
