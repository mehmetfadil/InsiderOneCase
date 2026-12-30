// Package metrics serves GET /metrics in the Prometheus text format.
package metrics

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const timeout = 3 * time.Second

// Metric is a metric with its current values. Labels must not contain personal data.
type Metric interface {
	write(ctx context.Context, out *strings.Builder) error
}

// Register adds GET /metrics. A metric that cannot be read, for example while the
// database is down, is left out.
func Register(mux *http.ServeMux, metrics ...Metric) {
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		var body strings.Builder
		for _, m := range metrics {
			var out strings.Builder
			if err := m.write(ctx, &out); err != nil {
				slog.Warn("reading a metric failed", "error", err)
				continue
			}
			body.WriteString(out.String())
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(body.String()))
	})
}

type description struct {
	name, kind, help string
	labels           []string
}

func (d description) writeHeader(out *strings.Builder) {
	fmt.Fprintf(out, "# HELP %s %s\n# TYPE %s %s\n", d.name, d.help, d.name, d.kind)
}

func (d description) writeValue(out *strings.Builder, value float64, labels []string) {
	pairs := make([]string, len(labels))
	for i, label := range labels {
		pairs[i] = fmt.Sprintf("%s=%q", d.labels[i], label)
	}
	name := d.name
	if len(pairs) > 0 {
		name += "{" + strings.Join(pairs, ",") + "}"
	}
	fmt.Fprintf(out, "%s %v\n", name, value)
}

// Values is a metric that this process keeps in memory.
type Values struct {
	description
	mu     sync.Mutex
	values map[string]value // by labels
}

type value struct {
	labels []string
	number float64
}

// NewCounter creates a metric that only grows until the process ends.
func NewCounter(name, help string, labels ...string) *Values {
	return &Values{description: description{name, "counter", help, labels}, values: map[string]value{}}
}

// NewGauge creates a metric that can go up and down.
func NewGauge(name, help string, labels ...string) *Values {
	return &Values{description: description{name, "gauge", help, labels}, values: map[string]value{}}
}

// Add adds n to the value with these labels. Adding 0 makes it visible.
func (v *Values) Add(n float64, labels ...string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	key := strings.Join(labels, "\x00")
	v.values[key] = value{labels, v.values[key].number + n}
}

// Set replaces the value with these labels.
func (v *Values) Set(n float64, labels ...string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.values[strings.Join(labels, "\x00")] = value{labels, n}
}

func (v *Values) write(_ context.Context, out *strings.Builder) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.writeHeader(out)
	keys := make([]string, 0, len(v.values))
	for key := range v.values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		v.writeValue(out, v.values[key].number, v.values[key].labels)
	}
	return nil
}

type query struct {
	description
	db  *pgxpool.Pool
	sql string
}

// NewQuery creates a gauge that is read from the database at every request. The
// query returns the value, followed by one text column for each label.
func NewQuery(db *pgxpool.Pool, name, help, sql string, labels ...string) Metric {
	return query{description{name, "gauge", help, labels}, db, sql}
}

func (q query) write(ctx context.Context, out *strings.Builder) error {
	var number int64
	labels := make([]string, len(q.labels))
	columns := []any{&number}
	for i := range labels {
		columns = append(columns, &labels[i])
	}
	q.writeHeader(out)
	rows, _ := q.db.Query(ctx, q.sql)
	_, err := pgx.ForEachRow(rows, columns, func() error {
		q.writeValue(out, float64(number), labels)
		return nil
	})
	if err != nil {
		return fmt.Errorf("%s: %w", q.name, err)
	}
	return nil
}
