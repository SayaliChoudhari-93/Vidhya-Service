// Package requestid gives every HTTP request one correlation ID and carries
// it, with who is calling, through the request's context.
//
// Why per request and not per session:
//
//   - A session lasts hours and spans hundreds of requests. A session ID in
//     the logs would make one search return all of them, and the failing
//     call would still have to be found by hand.
//   - One ID per request names exactly one call. Everything that call
//     causes shares that ID: its access-log line, its error lines, its
//     slow SQL, its audit rows, and the emails it queued, even when they
//     are sent minutes later by the dispatcher.
//   - The session is still traceable: each line also carries the user ID,
//     so "everything this user did today" is a search on userId.
//
// The ID is returned in the X-Request-Id response header and in every error
// body ("requestId"). A parent who sees an error can quote it, and support
// finds the exact lines.
//
// An upstream ID (load balancer, API gateway, the web app) is reused when
// it is short and plain. Anything else is replaced, so a caller cannot
// inject text into the logs.
package requestid

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"github.com/google/uuid"
)

type contextKey string

const (
	key     contextKey = "requestID"
	infoKey contextKey = "requestInfo"
)

// Header is the HTTP header used to propagate/return the request ID.
const Header = "X-Request-Id"

// Info is who is behind a request. AuthMiddleware fills it once the token
// is verified, so the access log, written after the handler, can say who
// made the call. It holds IDs only: never names, emails or phone numbers.
type Info struct {
	mu       sync.Mutex
	userID   string
	role     string
	schoolID string
}

// Set records the verified caller.
func (i *Info) Set(userID, role, schoolID string) {
	if i == nil {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.userID, i.role, i.schoolID = userID, role, schoolID
}

// Get returns the verified caller (empty for anonymous requests).
func (i *Info) Get() (userID, role, schoolID string) {
	if i == nil {
		return "", "", ""
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.userID, i.role, i.schoolID
}

// NewContext returns a context carrying the given request ID.
func NewContext(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, key, id)
}

// FromContext extracts the request ID from context, if any.
func FromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(key).(string)
	return v
}

// InfoFrom returns the request's caller holder, or nil outside a request.
func InfoFrom(ctx context.Context) *Info {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(infoKey).(*Info)
	return v
}

// ForJob returns a context with a fresh correlation ID for one run of a
// background job (e.g. "job-retention-1f2e3d4c"). Every line the run logs
// shares it, so one run can be followed from start to end.
func ForJob(ctx context.Context, job string) context.Context {
	return NewContext(ctx, "job-"+job+"-"+strings.SplitN(uuid.NewString(), "-", 2)[0])
}

// Middleware assigns a request ID (reusing an inbound X-Request-Id header if
// present) to every request, exposes it via the response header, and stores
// it in the request context for handlers/logging to use.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if FromContext(r.Context()) != "" {
			next.ServeHTTP(w, r) // already assigned further out
			return
		}
		id := r.Header.Get(Header)
		if !IsSafe(id) {
			// Untrusted input ends up in logs: accept only short, plain IDs
			// (prevents log injection / forging).
			id = uuid.NewString()
		}
		w.Header().Set(Header, id)
		ctx := NewContext(r.Context(), id)
		ctx = context.WithValue(ctx, infoKey, &Info{})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// IsSafe reports whether an ID may be written to the logs as it is.
func IsSafe(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		ok := c == '-' || c == '_' || c == '.' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !ok {
			return false
		}
	}
	return true
}
