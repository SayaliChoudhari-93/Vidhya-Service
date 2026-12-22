// Package metrics exposes HTTP request metrics for observability.
package metrics

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/mux"
)

// Collector holds in-process counters for a lightweight /metrics JSON endpoint
// without requiring Prometheus in phase 1. Compatible with future Prometheus
// migration.
type Collector struct {
	requestsTotal  atomic.Int64
	requestErrors  atomic.Int64
	loginTotal     atomic.Int64
	loginLatencyNs atomic.Int64
	bulkAttendance atomic.Int64
	marksheetTotal atomic.Int64
	inFlight       atomic.Int64

	mu     sync.Mutex
	routes map[routeKey]*routeSeries
	start  time.Time
}

// routeKey labels a series by method and route template (never the raw
// path, so IDs do not explode the number of series).
type routeKey struct{ method, route string }

// Buckets are the latency histogram bounds in seconds, matching the
// latency budgets in docs/architecture/latency-budgets.md.
var Buckets = []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}

type routeSeries struct {
	byClass [6]int64 // index = status/100 (1xx..5xx)
	buckets []int64  // cumulative counts are computed on output
	sum     float64
	count   int64
}

var global = New()

// New returns an empty Collector.
func New() *Collector {
	return &Collector{routes: map[routeKey]*routeSeries{}, start: time.Now()}
}

// Global returns the process-wide metrics collector.
func Global() *Collector { return global }

// Wrap records latency and status for an HTTP handler.
func (c *Collector) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		c.requestsTotal.Add(1)
		c.inFlight.Add(1)
		defer c.inFlight.Add(-1)
		rw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rw, r)
		if rw.status >= 400 {
			c.requestErrors.Add(1)
		}
		route := "unmatched"
		if cr := mux.CurrentRoute(r); cr != nil {
			if t, err := cr.GetPathTemplate(); err == nil {
				route = t
			}
		}
		c.Observe(r.Method, route, rw.status, time.Since(start))
		if r.URL.Path != "" && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v1/auth/login") {
			c.loginTotal.Add(1)
			c.loginLatencyNs.Store(time.Since(start).Nanoseconds())
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Snapshot returns current metric values for the JSON /metrics endpoint.
func (c *Collector) Snapshot() map[string]interface{} {
	return map[string]interface{}{
		"requestsTotal":       c.requestsTotal.Load(),
		"requestErrors":       c.requestErrors.Load(),
		"loginTotal":          c.loginTotal.Load(),
		"lastLoginLatencyMs":  c.loginLatencyNs.Load() / int64(time.Millisecond),
		"bulkAttendanceTotal": c.bulkAttendance.Load(),
		"marksheetTotal":      c.marksheetTotal.Load(),
	}
}

func (c *Collector) IncBulkAttendance() { c.bulkAttendance.Add(1) }
func (c *Collector) IncMarksheet()      { c.marksheetTotal.Add(1) }

// Observe records one request in the per-route series.
func (c *Collector) Observe(method, route string, status int, d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := routeKey{method, route}
	sr := c.routes[k]
	if sr == nil {
		sr = &routeSeries{buckets: make([]int64, len(Buckets))}
		c.routes[k] = sr
	}
	if cls := status / 100; cls >= 1 && cls <= 5 {
		sr.byClass[cls]++
	}
	sec := d.Seconds()
	for i, b := range Buckets {
		if sec <= b {
			sr.buckets[i]++
			break
		}
	}
	sr.sum += sec
	sr.count++
}

// Gauge is a point-in-time value added to the Prometheus output by the
// caller (database pool, email outbox, ...).
type Gauge struct {
	Name, Help string
	Value      float64
	Counter    bool // TYPE counter instead of gauge
}

// WritePrometheus writes every metric in the Prometheus text format 0.0.4.
func (c *Collector) WritePrometheus(w io.Writer, gauges ...Gauge) {
	c.mu.Lock()
	keys := make([]routeKey, 0, len(c.routes))
	for k := range c.routes {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].route != keys[j].route {
			return keys[i].route < keys[j].route
		}
		return keys[i].method < keys[j].method
	})
	type snap struct {
		k routeKey
		s routeSeries
	}
	snaps := make([]snap, len(keys))
	for i, k := range keys {
		sr := *c.routes[k]
		sr.buckets = append([]int64(nil), sr.buckets...)
		snaps[i] = snap{k, sr}
	}
	c.mu.Unlock()

	fmt.Fprintln(w, "# HELP vidhya_http_requests_total HTTP requests by route and status class.")
	fmt.Fprintln(w, "# TYPE vidhya_http_requests_total counter")
	for _, s := range snaps {
		for cls := 1; cls <= 5; cls++ {
			if s.s.byClass[cls] > 0 {
				fmt.Fprintf(w, "vidhya_http_requests_total{method=%q,route=%q,code=\"%dxx\"} %d\n", s.k.method, s.k.route, cls, s.s.byClass[cls])
			}
		}
	}
	fmt.Fprintln(w, "# HELP vidhya_http_request_duration_seconds HTTP request latency by route.")
	fmt.Fprintln(w, "# TYPE vidhya_http_request_duration_seconds histogram")
	for _, s := range snaps {
		var cum int64
		for i, b := range Buckets {
			cum += s.s.buckets[i]
			fmt.Fprintf(w, "vidhya_http_request_duration_seconds_bucket{method=%q,route=%q,le=\"%g\"} %d\n", s.k.method, s.k.route, b, cum)
		}
		fmt.Fprintf(w, "vidhya_http_request_duration_seconds_bucket{method=%q,route=%q,le=\"+Inf\"} %d\n", s.k.method, s.k.route, s.s.count)
		fmt.Fprintf(w, "vidhya_http_request_duration_seconds_sum{method=%q,route=%q} %g\n", s.k.method, s.k.route, s.s.sum)
		fmt.Fprintf(w, "vidhya_http_request_duration_seconds_count{method=%q,route=%q} %d\n", s.k.method, s.k.route, s.s.count)
	}
	builtin := []Gauge{
		{"vidhya_http_requests_in_flight", "Requests being served now.", float64(c.inFlight.Load()), false},
		{"vidhya_uptime_seconds", "Seconds since the process started.", time.Since(c.start).Seconds(), false},
		{"vidhya_logins_total", "Sign-in attempts.", float64(c.loginTotal.Load()), true},
	}
	for _, g := range append(builtin, gauges...) {
		typ := "gauge"
		if g.Counter {
			typ = "counter"
		}
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n%s %g\n", g.Name, g.Help, g.Name, typ, g.Name, g.Value)
	}
}
