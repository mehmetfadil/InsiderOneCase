// Package localonly keeps other websites away from an app without a login.
package localonly

import (
	"net"
	"net/http"
	"strconv"
	"strings"
)

// Handler passes on only requests for localhost or 127.0.0.1, on any port. This
// stops DNS rebinding, where a website points its own name at this machine. A
// request that can change something must also come from the same origin, if it
// names one: browsers always do when another website sends it.
func Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !localHost(r.Host):
			refuse(w, "The app can only be opened as localhost or 127.0.0.1.")
		case !readOnly(r.Method) && !sameOrigin(r):
			refuse(w, "Requests from another website are not allowed.")
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func localHost(host string) bool {
	if strings.Contains(host, ":") {
		name, port, err := net.SplitHostPort(host)
		if err != nil {
			return false
		}
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return false
		}
		host = name
	}
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1"
}

func readOnly(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

// sameOrigin compares with http only, because nothing here serves https.
func sameOrigin(r *http.Request) bool {
	for _, origin := range r.Header.Values("Origin") {
		if !strings.EqualFold(origin, "http://"+r.Host) {
			return false
		}
	}
	return true
}

func refuse(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`{"error":"` + message + `","code":"invalid_request"}` + "\n"))
}
