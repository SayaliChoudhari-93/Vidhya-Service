// Package web contains the HTTP router, middleware, and handlers for every
// Vidhya Service API.
package web

import (
	"context"
	"crypto/subtle"
	"github.com/gorilla/mux"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/requestid"
	"vidhya-service/src/util"
)

type contextKey string

const claimsKey contextKey = "claims"

// ClaimsFromContext extracts the authenticated caller's claims, if any.
func ClaimsFromContext(ctx context.Context) *util.Claims {
	claims, _ := ctx.Value(claimsKey).(*util.Claims)
	return claims
}

// withClaims stores claims in a context (used by AuthMiddleware and tests).
func withClaims(ctx context.Context, c *util.Claims) context.Context {
	return context.WithValue(ctx, claimsKey, c)
}

// UserLookup loads the live user row for a token.
type UserLookup interface {
	GetByID(ctx context.Context, id string) (*model.User, error)
}

// AuthMiddleware validates the Authorization: Bearer <token> header and
// then re-checks the token against the live user row, so that deactivating
// a user, changing their role/school, changing their password or resetting
// MFA takes effect immediately rather than when the JWT expires.
func AuthMiddleware(issuer *util.JWTIssuer, users UserLookup) func(http.Handler) http.Handler {
	schools := &schoolStatusCache{ttl: 15 * time.Second, seen: map[string]time.Time{}}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := r.Header.Get("Authorization")
			if header == "" || !strings.HasPrefix(header, "Bearer ") {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrUnauthorized, "missing or malformed Authorization header"))
				return
			}
			tokenStr := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))

			claims, err := issuer.ParseAccessToken(tokenStr)
			if err != nil {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid or expired token"))
				return
			}

			if users != nil {
				u, err := users.GetByID(r.Context(), claims.UserID)
				if err != nil || !u.IsActive || u.TokenVersion != claims.Version || u.Role != claims.Role ||
					derefOr(u.SchoolID, "") != claims.SchoolID {
					util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrUnauthorized, "session is no longer valid; sign in again"))
					return
				}
				// Deactivating a school already ends its sessions; this is the
				// second guard, for a school switched off directly in the DB.
				if sl, ok := users.(SchoolLookup); ok && claims.SchoolID != "" {
					active, err := schools.active(r.Context(), sl, claims.SchoolID)
					if err != nil {
						util.WriteError(w, r, err)
						return
					}
					if !active {
						util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden,
							"this school's account is not active; contact the Vidhya team"))
						return
					}
				}
			}

			// A user whose role mandates MFA but who has not enrolled may only
			// reach the self-service auth endpoints.
			if claims.MFASetupRequired && !strings.Contains(r.URL.Path, "/v1/auth/") {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden,
					"two-factor sign-in must be set up before using this API (see /v1/auth/mfa/setup)"))
				return
			}

			// Record the verified caller for the access log and every *Ctx
			// log line of this request (IDs only).
			requestid.InfoFrom(r.Context()).Set(claims.UserID, string(claims.Role), claims.SchoolID)
			next.ServeHTTP(w, r.WithContext(withClaims(r.Context(), claims)))
		})
	}
}

// SchoolLookup reports whether a school is active.
type SchoolLookup interface {
	SchoolActive(ctx context.Context, schoolID string) (bool, error)
}

// schoolStatusCache remembers only that a school was active, for a short
// time. An inactive school is looked up on every request, so reactivation
// takes effect at once and deactivation within the TTL (sessions are
// revoked at deactivation anyway).
type schoolStatusCache struct {
	ttl  time.Duration
	mu   sync.Mutex
	seen map[string]time.Time
}

func (c *schoolStatusCache) active(ctx context.Context, sl SchoolLookup, schoolID string) (bool, error) {
	c.mu.Lock()
	at, ok := c.seen[schoolID]
	c.mu.Unlock()
	if ok && time.Since(at) < c.ttl {
		return true, nil
	}
	active, err := sl.SchoolActive(ctx, schoolID)
	if err != nil {
		return false, err
	}
	c.mu.Lock()
	if active {
		c.seen[schoolID] = time.Now()
	} else {
		delete(c.seen, schoolID)
	}
	c.mu.Unlock()
	return active, nil
}

func derefOr(p *string, def string) string {
	if p == nil {
		return def
	}
	return *p
}

// RequireRoles returns a middleware that only allows requests whose JWT role
// is one of the given roles. Every authenticated route declares exactly
// which roles may call it (see router.go).
func RequireRoles(roles ...model.Role) func(http.Handler) http.Handler {
	if len(roles) == 0 {
		panic("RequireRoles: at least one role is required (deny-by-default)")
	}
	allowed := make(map[model.Role]bool, len(roles))
	for _, r := range roles {
		allowed[r] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := ClaimsFromContext(r.Context())
			if claims == nil {
				util.WriteError(w, r, apperrors.ErrUnauthorized)
				return
			}
			if !allowed[claims.Role] {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden,
					"role "+string(claims.Role)+" is not permitted to perform this action"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CORSMiddleware only reflects an Origin that is on the configured allow-list
// (never "*" together with credentials).
func CORSMiddleware(allowedOrigins []string) func(http.Handler) http.Handler {
	allowAll := false
	allowed := map[string]bool{}
	for _, o := range allowedOrigins {
		if o == "*" {
			allowAll = true
		}
		allowed[strings.TrimRight(o, "/")] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" {
				w.Header().Add("Vary", "Origin")
				if allowed[origin] || allowAll {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", allowedCORSHeaders)
					w.Header().Set("Access-Control-Expose-Headers", "X-Request-Id")
					w.Header().Set("Access-Control-Max-Age", "600")
					if !allowAll {
						w.Header().Set("Access-Control-Allow-Credentials", "true")
					}
				}
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders sets defensive response headers on every response.
func SecurityHeaders(hsts bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			h.Set("Cache-Control", "no-store")
			h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			if hsts {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RecoverMiddleware turns a panic into a 500 without leaking internals and
// keeps the server alive.
func RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				// requestid.Middleware runs outside this one (see NewRouter), so
				// the panic line carries the request's correlation ID.
				logger.Log.ErrorCtx(r.Context(), "PANIC", "%s %s: %v\n%s",
					r.Method, r.URL.Path, rec, debug.Stack())
				util.WriteJSON(w, http.StatusInternalServerError, util.ErrorBody(r.Context(), *apperrors.ErrInternal))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// BodyLimitMiddleware caps every request body (default 1 MiB).
func BodyLimitMiddleware(maxBytes int64) func(http.Handler) http.Handler {
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// File uploads (named uploadRouteName) cap their own size.
			if rt := mux.CurrentRoute(r); rt != nil && rt.GetName() == uploadRouteName {
				next.ServeHTTP(w, r)
				return
			}
			if r.ContentLength > maxBytes {
				util.WriteError(w, r, apperrors.New(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request body too large"))
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			next.ServeHTTP(w, r)
		})
	}
}

// requireMetricsAccess allows /metrics for a bearer METRICS_TOKEN (for a
// Prometheus scraper) or else falls through to ADMIN-only JWT auth.
func requireMetricsAccess(token string, adminOnly http.Handler, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1 {
				h.ServeHTTP(w, r)
				return
			}
		}
		adminOnly.ServeHTTP(w, r)
	})
}

// allowedCORSHeaders are the request headers a browser may send cross-origin.
const allowedCORSHeaders = "Content-Type, Authorization, X-Request-Id, Idempotency-Key, X-Refresh-Transport"
