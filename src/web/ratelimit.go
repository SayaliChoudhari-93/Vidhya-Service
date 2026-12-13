package web

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/util"
)

// RateLimiter is a fixed-window, per-key request limiter held in memory.
//
// It protects a single instance. When running more than one instance behind
// the load balancer, also enable WAF rate-based rules (or move this counter
// to Redis) - see docs/architecture/security-review.md.
type RateLimiter struct {
	mu       sync.Mutex
	limit    int
	window   time.Duration
	counters map[string]*window
	lastGC   time.Time
}

type window struct {
	start time.Time
	count int
}

// NewRateLimiter allows `limit` requests per `window` per key.
func NewRateLimiter(limit int, w time.Duration) *RateLimiter {
	return &RateLimiter{limit: limit, window: w, counters: map[string]*window{}, lastGC: time.Now()}
}

// Allow records a hit for key and reports whether it is within the limit,
// plus the seconds until the window resets.
func (l *RateLimiter) Allow(key string) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if now.Sub(l.lastGC) > l.window {
		for k, v := range l.counters {
			if now.Sub(v.start) > l.window {
				delete(l.counters, k)
			}
		}
		l.lastGC = now
	}
	w, ok := l.counters[key]
	if !ok || now.Sub(w.start) > l.window {
		w = &window{start: now}
		l.counters[key] = w
	}
	w.count++
	retry := int(l.window.Seconds() - now.Sub(w.start).Seconds())
	if retry < 1 {
		retry = 1
	}
	return w.count <= l.limit, retry
}

// Middleware rejects requests beyond the limit with 429.
func (l *RateLimiter) Middleware(trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if l == nil || l.limit <= 0 {
				next.ServeHTTP(w, r)
				return
			}
			ok, retry := l.Allow(ClientIP(r, trustProxy) + "|" + r.URL.Path)
			if !ok {
				w.Header().Set("Retry-After", strconv.Itoa(retry))
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrRateLimited, "too many attempts; try again later"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ClientIP returns the caller's IP. When trustProxy is set (service runs
// behind the AWS ALB) the right-most X-Forwarded-For entry is used - that is
// the address the load balancer itself observed and cannot be spoofed by the
// client, unlike the left-most entries.
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(ip) != nil {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
