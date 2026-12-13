package web

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func TestSecurityHeadersAndCORS(t *testing.T) {
	e := newTestEnv(t, nil)
	r := e.req("GET", "/health", "", nil)
	require.Equal(t, 200, r.Code)
	for _, h := range []string{"X-Content-Type-Options", "X-Frame-Options", "Content-Security-Policy", "Referrer-Policy", "Cache-Control"} {
		require.NotEmpty(t, r.Header().Get(h), h)
	}
	require.NotEmpty(t, r.Header().Get("X-Request-Id"))

	ok := e.req("OPTIONS", "/v1/auth/login", "", nil, "Origin", "https://app.vidhya.test", "Access-Control-Request-Method", "POST")
	require.Equal(t, "https://app.vidhya.test", ok.Header().Get("Access-Control-Allow-Origin"))
	evil := e.req("OPTIONS", "/v1/auth/login", "", nil, "Origin", "https://evil.example", "Access-Control-Request-Method", "POST")
	require.Empty(t, evil.Header().Get("Access-Control-Allow-Origin"))
	require.NotEqual(t, "*", evil.Header().Get("Access-Control-Allow-Origin"))

	// Log injection via request id is neutralised.
	inj := e.req("GET", "/health", "", nil, "X-Request-Id", "abc\nFAKE LOG LINE")
	require.NotContains(t, inj.Header().Get("X-Request-Id"), "\n")
}

func TestHSTSInProductionOnly(t *testing.T) {
	e := newTestEnv(t, nil)
	require.Empty(t, e.req("GET", "/health", "", nil).Header().Get("Strict-Transport-Security"))
	h := SecurityHeaders(true)(okHandler())
	r := e.serve(h, "GET", "/")
	require.Contains(t, r.Header().Get("Strict-Transport-Security"), "max-age=")
}

func TestErrorsNeverLeakInternals(t *testing.T) {
	e := newTestEnv(t, nil)
	r := e.req("POST", "/v1/auth/login", "", "{not json")
	require.Equal(t, 400, r.Code)
	require.NotContains(t, strings.ToLower(r.Body.String()), "invalid character")
	r = e.req("GET", "/v1/schools/does-not-exist", e.admin, nil)
	require.Equal(t, 404, r.Code)
	require.NotContains(t, strings.ToLower(r.Body.String()), "sql")
	require.NotContains(t, strings.ToLower(r.Body.String()), "record not found")
}

func TestPanicsBecome500WithoutStack(t *testing.T) {
	e := newTestEnv(t, nil)
	h := RecoverMiddleware(httpHandlerFunc(func() { panic("boom: secret detail") }))
	r := e.serve(h, "GET", "/")
	require.Equal(t, 500, r.Code)
	require.NotContains(t, r.Body.String(), "secret detail")
}

func TestBodyLimit(t *testing.T) {
	e := newTestEnv(t, map[string]string{"APP_SERVER_MAX_BODY_BYTES": "2048"})
	big := `{"email":"` + strings.Repeat("a", 4096) + `@x.test","password":"x"}`
	r := e.req("POST", "/v1/auth/login", "", big)
	require.Equal(t, 413, r.Code, r.Body.String())
}

func TestRateLimits(t *testing.T) {
	e := newTestEnv(t, map[string]string{"AUTH_RATE_LIMIT_PER_MINUTE": "5", "APP_RATE_LIMIT_PER_MINUTE": "1000"})
	codes := map[int]int{}
	for i := 0; i < 8; i++ {
		codes[e.login("nobody@x.test", "Wrong#Pass2026").Code]++
	}
	require.Equal(t, 5, codes[401])
	require.Equal(t, 3, codes[429])
	// Non-auth endpoints use the general budget.
	require.Equal(t, 200, e.req("GET", "/health", "", nil).Code)

	e2 := newTestEnv(t, map[string]string{"APP_RATE_LIMIT_PER_MINUTE": "3"})
	got429 := false
	for i := 0; i < 6; i++ {
		if e2.req("GET", "/health", "", nil).Code == 429 {
			got429 = true
		}
	}
	require.True(t, got429)
}

func TestMetricsAccess(t *testing.T) {
	e := newTestEnv(t, map[string]string{"METRICS_TOKEN": "scrape-token-0123456789"})
	w := e.seedSchool("MET")
	require.Equal(t, 401, e.req("GET", "/metrics", "", nil).Code)
	require.Equal(t, 401, e.req("GET", "/metrics", "wrong", nil).Code)
	require.Equal(t, 403, e.req("GET", "/metrics", w.PrincipalTok, nil).Code)
	require.Equal(t, 200, e.req("GET", "/metrics", "scrape-token-0123456789", nil).Code)
	require.Equal(t, 200, e.req("GET", "/metrics", e.admin, nil).Code)
}

func TestIdempotencyIsScopedPerSchoolAndUser(t *testing.T) {
	e := newTestEnv(t, nil)
	a := e.seedSchool("IDA")
	b := e.seedSchool("IDB")
	body := func(w *world) map[string]interface{} {
		return map[string]interface{}{"classId": w.Class1, "date": "2026-07-05",
			"entries": []map[string]string{{"studentId": w.Student1, "status": "PRESENT"}}}
	}
	r1 := e.req("POST", "/v1/schools/"+a.SchoolID+"/attendance/bulk", a.PrincipalTok, body(a), "Idempotency-Key", "same-key")
	require.Contains(t, []int{200, 201}, r1.Code, r1.Body.String())
	r2 := e.req("POST", "/v1/schools/"+a.SchoolID+"/attendance/bulk", a.PrincipalTok, body(a), "Idempotency-Key", "same-key")
	require.Equal(t, "true", r2.Header().Get("Idempotent-Replayed"))
	require.Equal(t, r1.Body.String(), r2.Body.String())
	// School B using the same key must NOT receive school A's cached response.
	r3 := e.req("POST", "/v1/schools/"+b.SchoolID+"/attendance/bulk", b.PrincipalTok, body(b), "Idempotency-Key", "same-key")
	require.Empty(t, r3.Header().Get("Idempotent-Replayed"))
	require.NotContains(t, r3.Body.String(), a.Student1)
	require.Equal(t, 400, e.req("POST", "/v1/schools/"+a.SchoolID+"/attendance/bulk", a.PrincipalTok, body(a),
		"Idempotency-Key", strings.Repeat("k", 200)).Code)
}

func TestEmailNotifications(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("MAIL")
	base := "/v1/schools/" + w.SchoolID

	// Onboarding queued invites for the principal and two teachers.
	require.EqualValues(t, 3, e.count(&model.NotificationOutbox{}, "school_id = ? AND subject LIKE ?", w.SchoolID, "Welcome to%"))

	// Class announcement with email fan-out reaches students and parents of that class only.
	before := e.count(&model.NotificationOutbox{})
	var res struct {
		EmailsQueued int `json:"emailsQueued"`
	}
	e.must(201, "POST", base+"/announcements", w.PrincipalTok, map[string]interface{}{
		"title": "PTM on Saturday", "body": "Parent-teacher meeting at 10am", "classId": w.Class1, "notifyEmail": true,
	}).json(&res)
	require.Equal(t, 3, res.EmailsQueued, "student1 + parent1 + teacher1 (class & subject teacher)")
	require.Equal(t, before+3, e.count(&model.NotificationOutbox{}))
	require.Zero(t, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "t2@mail.test", "%PTM%"))
	require.Zero(t, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "s2@mail.test", "%PTM%"))

	// Staff can audit the outbox; addresses are masked and bodies hidden.
	r := e.must(200, "GET", base+"/notifications", w.PrincipalTok, nil)
	require.NotContains(t, r.Body.String(), "s1@mail.test")
	require.NotContains(t, r.Body.String(), "Parent-teacher meeting")
	require.Equal(t, 403, e.req("GET", base+"/notifications", w.Teacher1Tok, nil).Code)

	// The dispatcher delivers everything pending (log sender in tests) and clears bodies.
	n, err := e.a.MailDispatcher.DispatchOnce(context.Background())
	require.NoError(t, err)
	require.Positive(t, n)
	require.Zero(t, e.count(&model.NotificationOutbox{}, "status = ?", model.OutboxPending))
	require.Zero(t, e.count(&model.NotificationOutbox{}, "body <> ''"))
}
