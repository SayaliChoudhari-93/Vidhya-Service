package web

import (
	"bytes"
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/platform/idempotency"
	"vidhya-service/src/util"
)

const idempotencyHeader = "Idempotency-Key"

// IdempotencyMiddleware caches responses for bulk POST retries when
// Idempotency-Key is present.
func IdempotencyMiddleware(store *idempotency.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if store == nil || r.Method != http.MethodPost {
				next.ServeHTTP(w, r)
				return
			}
			key := r.Header.Get(idempotencyHeader)
			if key == "" {
				next.ServeHTTP(w, r)
				return
			}
			schoolID := r.URL.Query().Get("schoolId")
			if schoolID == "" {
				if v, err := resolveSchoolID(r); err == nil {
					schoolID = v
				}
			}
			if cached, err := store.Get(r.Context(), key); err == nil && cached != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(cached.ResponseStatus)
				_, _ = w.Write([]byte(cached.ResponseBody))
				return
			}
			rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK, body: &bytes.Buffer{}}
			next.ServeHTTP(rec, r)
			if schoolID != "" && rec.status >= 200 && rec.status < 300 {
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

// withIdempotency wraps a handler with idempotency middleware for bulk routes.
func withIdempotency(a *app.App, h http.Handler) http.Handler {
	return IdempotencyMiddleware(a.IdempotencyStore)(h)
}

// readBodyLimit decodes JSON with a configured max body size.
func readBodyLimit(a *app.App, w http.ResponseWriter, r *http.Request, dst interface{}) error {
	max := int64(1 << 20)
	if a.Config.Server.MaxBodyBytes > 0 {
		max = a.Config.Server.MaxBodyBytes
	}
	return util.DecodeJSONWithLimit(w, r, dst, max)
}
