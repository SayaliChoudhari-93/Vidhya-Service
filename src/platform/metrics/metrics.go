// Package metrics exposes HTTP request metrics for observability.
package metrics

import (
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// Collector holds in-process counters for a lightweight /metrics JSON endpoint
// without requiring Prometheus in phase 1. Compatible with future Prometheus
// migration.
type Collector struct {
	requestsTotal   atomic.Int64
	requestErrors   atomic.Int64
	loginTotal      atomic.Int64
	loginLatencyNs  atomic.Int64
	bulkAttendance  atomic.Int64
	marksheetTotal  atomic.Int64
}

var global = &Collector{}

// Global returns the process-wide metrics collector.
func Global() *Collector { return global }

// Wrap records latency and status for an HTTP handler.
func (c *Collector) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		c.requestsTotal.Add(1)
		rw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rw, r)
		if rw.status >= 400 {
			c.requestErrors.Add(1)
		}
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
		"requestsTotal":      c.requestsTotal.Load(),
		"requestErrors":      c.requestErrors.Load(),
		"loginTotal":         c.loginTotal.Load(),
		"lastLoginLatencyMs": c.loginLatencyNs.Load() / int64(time.Millisecond),
		"bulkAttendanceTotal": c.bulkAttendance.Load(),
		"marksheetTotal":     c.marksheetTotal.Load(),
	}
}

func (c *Collector) IncBulkAttendance() { c.bulkAttendance.Add(1) }
func (c *Collector) IncMarksheet()      { c.marksheetTotal.Add(1) }
