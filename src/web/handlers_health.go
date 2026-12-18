package web

import (
	"context"
	"net/http"
	"time"

	"vidhya-service/src/app"
	"vidhya-service/src/util"
	"vidhya-service/src/version"
)

// handleHealth handles GET /health - a liveness/readiness probe that also
// verifies the database connection, since that's the one hard dependency
// this service has today.
func handleHealth(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status := map[string]string{"status": "UP", "database": "UP"}
		httpStatus := http.StatusOK

		sqlDB, err := a.DB.DB()
		if err != nil || sqlDB.PingContext(r.Context()) != nil {
			status["status"] = "DOWN"
			status["database"] = "DOWN"
			httpStatus = http.StatusServiceUnavailable
		}

		util.WriteJSON(w, httpStatus, status)
	}
}

// handleLivez answers 200 while the process can serve HTTP. It does not
// touch the database, so a database outage does not make the orchestrator
// restart healthy tasks (which would not help and adds load).
func handleLivez(w http.ResponseWriter, r *http.Request) {
	util.WriteOK(w, map[string]string{"status": "UP"})
}

// handleReadyz answers 200 only when this instance can do useful work: the
// database answers within two seconds. The load balancer stops sending
// traffic while it returns 503.
func handleReadyz(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		status := map[string]string{"status": "UP", "database": "UP"}
		sqlDB, err := a.DB.DB()
		if err != nil || sqlDB.PingContext(ctx) != nil {
			status = map[string]string{"status": "DOWN", "database": "DOWN"}
			util.WriteJSON(w, http.StatusServiceUnavailable, status)
			return
		}
		util.WriteOK(w, status)
	}
}

// handleVersion handles GET /version.
func handleVersion(w http.ResponseWriter, r *http.Request) {
	util.WriteOK(w, map[string]string{
		"service": "vidhya-service",
		"version": version.BuildNumber,
		"commit":  version.BuildCommitSHA,
	})
}
