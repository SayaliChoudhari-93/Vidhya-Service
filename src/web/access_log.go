package web

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"vidhya-service/src/logger"
	"vidhya-service/src/requestid"
)

// AccessLog writes exactly one line per HTTP request, after it finishes.
//
// Why: before this, a request that succeeded or was refused left no trace,
// so in production nobody could answer "what did this user do?" or "why
// did this parent get an error?". Every line carries:
//
//   - requestId, which is also in the X-Request-Id header, in the error
//     body, on the request's audit rows and on the emails it queued;
//   - who called (userId, role, schoolId), filled in by AuthMiddleware once
//     the token is verified;
//   - what was called: the method and the route TEMPLATE
//     (/v1/schools/{school_id}/students/{student_id}), not the raw URL.
//     Lines group by endpoint, and nothing a caller typed (search terms,
//     query strings) reaches the logs;
//   - the outcome: status, durationMs and bytes.
//
// Kept within limits:
//
//   - one line per request;
//   - no bodies, no query strings, no headers;
//   - IDs only, never names, emails or phone numbers;
//   - /health and /metrics are not logged, since load balancers call them
//     every few seconds.
//
// Level: ERROR for 5xx, so alarms fire; WARN for 401, 403 and 429 (worth
// watching: a spike can mean an attack) and for requests slower than
// slowRequest; INFO otherwise.
func AccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if skipAccessLog(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &accessRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		d := time.Since(start)

		f := logger.Fields{
			RequestID: requestid.FromContext(r.Context()), Method: r.Method, Route: routeTemplate(r),
			Status: rec.status, DurationMs: d.Milliseconds(), Bytes: rec.bytes,
		}
		f.UserID, f.Role, f.SchoolID = requestid.InfoFrom(r.Context()).Get()
		level := logger.LevelInfo
		switch {
		case rec.status >= 500:
			level, f.Code = logger.LevelError, "HTTP_5XX"
		case rec.status == http.StatusUnauthorized || rec.status == http.StatusForbidden || rec.status == http.StatusTooManyRequests:
			level, f.Code = logger.LevelWarn, "HTTP_REFUSED"
		case d > slowRequest:
			level, f.Code = logger.LevelWarn, "SLOW_REQUEST"
		}
		logger.Log.Access(level, f, accessMessage(f))
	})
}

// slowRequest is the duration above which a request is logged at WARN
// (twice the p95 budget in docs/architecture/latency-budgets.md).
const slowRequest = time.Second

func skipAccessLog(path string) bool {
	return strings.HasSuffix(path, "/health") || strings.HasSuffix(path, "/metrics") || strings.HasSuffix(path, "/metrics/prometheus")
}

// routeTemplate is the matched route's template, or "unmatched" for a 404
// or 405 (a scanner's random paths must not flood the logs with its text).
func routeTemplate(r *http.Request) string {
	if cr := mux.CurrentRoute(r); cr != nil {
		if t, err := cr.GetPathTemplate(); err == nil {
			return t
		}
	}
	return "unmatched"
}

func accessMessage(f logger.Fields) string {
	return f.Method + " " + f.Route + " " + strconv.Itoa(f.Status) + " " + strconv.FormatInt(f.DurationMs, 10) + "ms"
}

// accessRecorder captures the status and size of a response.
type accessRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int64
	wroteHeader bool
}

func (a *accessRecorder) WriteHeader(code int) {
	if !a.wroteHeader {
		a.status, a.wroteHeader = code, true
	}
	a.ResponseWriter.WriteHeader(code)
}

func (a *accessRecorder) Write(b []byte) (int, error) {
	a.wroteHeader = true
	n, err := a.ResponseWriter.Write(b)
	a.bytes += int64(n)
	return n, err
}

// Flush keeps streaming responses (CSV exports) working through the recorder.
func (a *accessRecorder) Flush() {
	if f, ok := a.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
