package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/requestid"
)

// Correlation IDs: one per request, on every log line, error body, audit
// row and queued email that request causes (see package requestid).

// captureLogs sends log output to a buffer (JSON) for the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := logger.Log
	logger.Log = logger.NewWithFormat("DEBUG", "JSON", &buf)
	t.Cleanup(func() { logger.Log = prev })
	return &buf
}

func logLines(t *testing.T, buf *bytes.Buffer) []map[string]interface{} {
	t.Helper()
	var out []map[string]interface{}
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]interface{}
		require.NoError(t, json.Unmarshal([]byte(l), &m), l)
		out = append(out, m)
	}
	return out
}

func accessLines(t *testing.T, buf *bytes.Buffer) []map[string]interface{} {
	var out []map[string]interface{}
	for _, l := range logLines(t, buf) {
		if l["route"] != nil {
			out = append(out, l)
		}
	}
	return out
}

func TestEveryRequestGetsOneAccessLineWithItsCorrelationID(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("COR")
	buf := captureLogs(t)

	res := e.req("GET", "/v1/schools/"+w.SchoolID+"/students/"+w.Student1+"?search=Aarav+Sharma", w.PrincipalTok, nil)
	require.Equal(t, 200, res.Code)
	id := res.Header().Get(requestid.Header)
	require.NotEmpty(t, id, "every response carries X-Request-Id")

	lines := accessLines(t, buf)
	require.Len(t, lines, 1, "exactly one access line per request")
	l := lines[0]
	require.Equal(t, id, l["requestId"])
	require.Equal(t, "INFO", l["level"])
	require.Equal(t, "GET", l["method"])
	require.Equal(t, prefix+"/v1/schools/{school_id}/students/{student_id}", l["route"], "the route template, not the raw URL")
	require.EqualValues(t, 200, l["status"])
	require.Equal(t, w.Principal, l["userId"], "who called, filled in once the token is verified")
	require.Equal(t, "PRINCIPAL", l["role"])
	require.Equal(t, w.SchoolID, l["schoolId"])
	require.Contains(t, l, "bytes")
	raw := buf.String()
	require.NotContains(t, raw, "Aarav", "query strings never reach the logs")
	require.NotContains(t, raw, "search=")
	require.NotContains(t, raw, w.PrincipalTok, "tokens never reach the logs")
}

func TestCorrelationIDIsPerRequestNotPerSession(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PER")
	seen := map[string]bool{}
	for i := 0; i < 5; i++ { // same user, same token: one session
		id := e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/students/"+w.Student1, w.Student1Tok, nil).Header().Get(requestid.Header)
		require.False(t, seen[id], "each request has its own ID")
		seen[id] = true
	}
}

func TestRefusalsAndErrorsCarryTheIDInTheBodyAndLogAtTheRightLevel(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("REF")
	buf := captureLogs(t)

	cases := []struct {
		name, method, path, token, level, code string
		status                                 int
	}{
		{"no token", "GET", "/v1/schools/" + w.SchoolID + "/students", "", "WARN", "HTTP_REFUSED", 401},
		{"wrong role", "GET", "/v1/schools/" + w.SchoolID + "/audit-logs", w.Parent1Tok, "WARN", "HTTP_REFUSED", 403},
		{"not found", "GET", "/v1/schools/" + w.SchoolID + "/students/nope", w.PrincipalTok, "INFO", "", 404},
		{"no such route", "GET", "/v1/nowhere/at-all", w.PrincipalTok, "INFO", "", 404},
	}
	for _, c := range cases {
		buf.Reset()
		res := e.req(c.method, c.path, c.token, nil)
		require.Equal(t, c.status, res.Code, c.name)
		id := res.Header().Get(requestid.Header)
		require.NotEmpty(t, id, c.name)
		require.Equal(t, id, res.m()["requestId"], "%s: the error body names the request so a user can quote it", c.name)
		lines := accessLines(t, buf)
		require.Len(t, lines, 1, c.name)
		require.Equal(t, c.level, lines[0]["level"], c.name)
		if c.code != "" {
			require.Equal(t, c.code, lines[0]["code"], c.name)
		}
		require.Equal(t, id, lines[0]["requestId"], c.name)
	}
	// A 404 from the fallback logs "unmatched", never the scanner's text.
	require.NotContains(t, buf.String(), "nowhere")
}

func TestHealthChecksAreNotLogged(t *testing.T) {
	e := newTestEnv(t, nil)
	buf := captureLogs(t)
	e.req("GET", "/health", "", nil)
	require.Empty(t, accessLines(t, buf), "load-balancer probes would flood the logs")
}

func TestUpstreamIDIsReusedOnlyWhenSafe(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("UPS")
	path := "/v1/schools/" + w.SchoolID + "/students/" + w.Student1
	res := e.req("GET", path, w.Student1Tok, nil, requestid.Header, "web-7f3a9c")
	require.Equal(t, "web-7f3a9c", res.Header().Get(requestid.Header), "an ID from the web app or gateway joins its logs to ours")
	for _, bad := range []string{"x\nINFO fake line", strings.Repeat("a", 65), "<script>", "a b"} {
		got := e.req("GET", path, w.Student1Tok, nil, requestid.Header, bad).Header().Get(requestid.Header)
		require.NotEqual(t, bad, got, "an unsafe ID is replaced, so nobody can inject log lines")
		require.True(t, requestid.IsSafe(got))
	}
}

func TestPanicIsLoggedWithTheRequestsID(t *testing.T) {
	buf := captureLogs(t)
	h := Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }),
		requestid.Middleware, AccessLog, RecoverMiddleware)
	r := httptest.NewRequest("GET", "/x", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	require.Equal(t, 500, rec.Code)
	id := rec.Header().Get(requestid.Header)
	var body map[string]interface{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, id, body["requestId"])
	var panicLine, access map[string]interface{}
	for _, l := range logLines(t, buf) {
		if l["code"] == "PANIC" {
			panicLine = l
		}
		if l["code"] == "HTTP_5XX" {
			access = l
		}
	}
	require.NotNil(t, panicLine, buf.String())
	require.Equal(t, id, panicLine["requestId"], "before this change panic lines had no request ID")
	require.NotNil(t, access, "the panic still produces its one access line, at ERROR")
	require.Equal(t, "ERROR", access["level"])
	require.Equal(t, id, access["requestId"])
}

func TestQueuedEmailKeepsTheRequestsIDForTheDispatcher(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("MAIL")
	soon := time.Now().Add(72 * time.Hour).Truncate(time.Minute)
	// Scheduling a meeting emails the parents during this request.
	res := e.must(201, "POST", "/v1/schools/"+w.SchoolID+"/meetings", w.Teacher1Tok, map[string]interface{}{
		"classId": w.Class1, "title": "Term 1 review", "startsAt": soon.Format(time.RFC3339), "endsAt": soon.Add(time.Hour).Format(time.RFC3339),
	})
	id := res.Header().Get(requestid.Header)
	var rows []model.NotificationOutbox
	require.NoError(t, e.a.DB.Where("school_id = ? AND subject LIKE ?", w.SchoolID, "%Term 1 review%").Find(&rows).Error)
	require.NotEmpty(t, rows)
	for _, r := range rows {
		require.Equal(t, id, r.RequestID, "the email row names the request that queued it")
	}

	// A delivery that keeps failing is logged under that same ID.
	buf := captureLogs(t)
	d := notify.NewDispatcher(e.a.DB, failingSender{}, 0, 1)
	_, err := d.DispatchOnce(requestid.ForJob(context.Background(), "mail"))
	require.NoError(t, err)
	found := 0
	for _, l := range logLines(t, buf) {
		for _, r := range rows {
			if l["code"] == "MAIL_FAILED" && strings.Contains(l["msg"].(string), r.ID) {
				require.Equal(t, id, l["requestId"], "failure of a meeting email joins the scheduling request")
				found++
			}
		}
	}
	require.Equal(t, len(rows), found, buf.String())
	require.NotContains(t, buf.String(), "@", "recipient addresses are not logged in full")
}

type failingSender struct{}

func (failingSender) Send(context.Context, string, string, string) error {
	return errors.New("smtp: connection refused")
}

func TestWritesAuditedUnderTheRequestsID(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("AUD")
	res := e.must(200, "PUT", "/v1/schools/"+w.SchoolID+"/classes/"+w.Class1, w.PrincipalTok, map[string]interface{}{"name": "Class 1", "section": "B"})
	id := res.Header().Get(requestid.Header)
	require.Positive(t, e.count(&model.AuditLog{}, "request_id = ?", id), "the audit row joins the request's log lines")
}
