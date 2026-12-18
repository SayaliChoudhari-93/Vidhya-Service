package web

import (
	"context"
	"net/http"
	"runtime"
	"strings"
	"time"

	"vidhya-service/src/app"
	"vidhya-service/src/platform/metrics"
	"vidhya-service/src/util"
)

// handleMetrics serves the counters as JSON by default, or in the
// Prometheus text format for ?format=prometheus or an Accept header asking
// for text/plain (what Prometheus and the CloudWatch agent send).
func handleMetrics(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") != "prometheus" && !strings.Contains(r.Header.Get("Accept"), "text/plain") {
			util.WriteOK(w, metrics.Global().Snapshot())
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		metrics.Global().WritePrometheus(w, runtimeGauges(r.Context(), a)...)
	}
}

func runtimeGauges(ctx context.Context, a *app.App) []metrics.Gauge {
	g := []metrics.Gauge{{Name: "vidhya_goroutines", Help: "Goroutines running.", Value: float64(runtime.NumGoroutine())}}
	if a == nil {
		return g
	}
	if sqlDB, err := a.DB.DB(); err == nil {
		st := sqlDB.Stats()
		g = append(g,
			metrics.Gauge{Name: "vidhya_db_open_connections", Help: "Open database connections.", Value: float64(st.OpenConnections)},
			metrics.Gauge{Name: "vidhya_db_in_use_connections", Help: "Database connections in use.", Value: float64(st.InUse)},
			metrics.Gauge{Name: "vidhya_db_max_open_connections", Help: "Pool limit.", Value: float64(st.MaxOpenConnections)},
			metrics.Gauge{Name: "vidhya_db_wait_total", Help: "Times a request waited for a free connection.", Value: float64(st.WaitCount), Counter: true},
			metrics.Gauge{Name: "vidhya_db_wait_seconds_total", Help: "Time spent waiting for a free connection.", Value: st.WaitDuration.Seconds(), Counter: true},
		)
	}
	if a.MonitoringService != nil {
		qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if pending, age, err := a.MonitoringService.OutboxBacklog(qctx); err == nil {
			g = append(g,
				metrics.Gauge{Name: "vidhya_outbox_pending", Help: "Emails waiting to be sent.", Value: float64(pending)},
				metrics.Gauge{Name: "vidhya_outbox_oldest_pending_seconds", Help: "Age of the oldest waiting email.", Value: age.Seconds()},
			)
		}
	}
	return g
}
