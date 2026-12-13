package web

import (
	"bytes"
	"net/http"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/platform/idempotency"
	"vidhya-service/src/util"
)

const idempotencyHeader = "Idempotency-Key"

// IdempotencyMiddleware caches successful responses for bulk POST retries
// when an Idempotency-Key header is present.
//
// The stored key is namespaced by school, caller and path (then hashed), so
// a key chosen by one user can never replay - or leak - another user's or
// another school's cached response. It must run AFTER AuthMiddleware.
func IdempotencyMiddleware(store *idempotency.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if store == nil || r.Method != http.MethodPost {
				next.ServeHTTP(w, r)
				return
			}
			clientKey := r.Header.Get(idempotencyHeader)
			if clientKey == "" {
				next.ServeHTTP(w, r)
				return
			}
			if len(clientKey) > 128 {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "Idempotency-Key must be at most 128 characters"))
				return
			}
			claims := ClaimsFromContext(r.Context())
			schoolID, err := resolveSchoolID(r)
			if claims == nil || err != nil {
				// Let the handler produce the proper 401/403.
				next.ServeHTTP(w, r)
				return
			}
			key := util.HashToken(schoolID + "|" + claims.UserID + "|" + r.URL.Path + "|" + clientKey)

			if cached, err := store.Get(r.Context(), key); err == nil && cached != nil {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Idempotent-Replayed", "true")
				w.WriteHeader(cached.ResponseStatus)
				_, _ = w.Write([]byte(cached.ResponseBody))
				return
			}
			rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK, body: &bytes.Buffer{}}
			next.ServeHTTP(rec, r)
			if rec.status >= 200 && rec.status < 300 {
				_ = store.Save(r.Context(), key, schoolID, r.URL.Path, rec.status, rec.body.String())
			}
		})
	}
}

type responseRecorder struct {
	http.ResponseWriter
	status int
	body   *bytes.Buffer
}

func (r *responseRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *responseRecorder) Write(b []byte) (int, error) {
	if r.body != nil {
		_, _ = r.body.Write(b)
	}
	return r.ResponseWriter.Write(b)
}
