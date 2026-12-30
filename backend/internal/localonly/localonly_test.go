package localonly

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandler(t *testing.T) {
	handler := Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	origin := func(values ...string) []string { return values }
	for _, test := range []struct {
		method, host string
		origin       []string
		allowed      bool
	}{
		{"GET", "localhost:5173", nil, true},
		{"GET", "127.0.0.1:8081", nil, true},
		{"GET", "localhost", nil, true},
		{"GET", "LOCALHOST:1", nil, true},
		{"GET", "", nil, false},
		{"GET", "evil.example:8081", nil, false},
		{"GET", "composer:8080", nil, false},
		{"GET", "localhost.evil.example", nil, false},
		{"GET", "127.0.0.1.evil.example:8081", nil, false},
		{"GET", "localhost:x", nil, false},
		{"GET", "localhost:80:evil.example", nil, false},
		{"GET", "[::1]:8081", nil, false},
		{"GET", "0.0.0.0:8081", nil, false},

		// Without CORS headers, another website cannot read the answer.
		{"GET", "localhost:8081", origin("http://evil.example"), true},
		{"POST", "localhost:8081", nil, true}, // curl
		{"POST", "localhost:8081", origin("http://localhost:8081"), true},
		{"PUT", "127.0.0.1", origin("http://127.0.0.1"), true},
		{"POST", "localhost:8081", origin("http://evil.example"), false},
		{"PUT", "localhost:8081", origin("http://evil.example"), false},
		{"DELETE", "localhost:8081", origin("http://evil.example"), false},
		{"POST", "localhost:8081", origin("http://localhost:3000"), false},
		{"POST", "localhost:8081", origin("http://127.0.0.1:8081"), false},
		{"POST", "localhost:8081", origin("https://localhost:8081"), false},
		{"POST", "localhost:8081", origin("null"), false},
		{"POST", "localhost:8081", origin(""), false},
		{"POST", "localhost:8081", origin("http://localhost:8081", "http://evil.example"), false},
		{"POST", "evil.example", origin("http://evil.example"), false},
	} {
		r := httptest.NewRequest(test.method, "/api/x", nil)
		r.Host = test.host
		for _, value := range test.origin {
			r.Header.Add("Origin", value)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if allowed := w.Code == http.StatusNoContent; allowed != test.allowed {
			t.Errorf("%s with host %q and origin %q: %d", test.method, test.host, test.origin, w.Code)
		}
		if !test.allowed && (w.Code != http.StatusForbidden || !json.Valid(w.Body.Bytes())) {
			t.Errorf("refused with %d %s", w.Code, w.Body)
		}
	}
}
