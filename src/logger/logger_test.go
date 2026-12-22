package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vidhya-service/src/requestid"
)

func TestJSONFormatWritesOneObjectPerLine(t *testing.T) {
	var buf bytes.Buffer
	l := NewWithFormat("info", "json", &buf)
	l.now = func() time.Time { return time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC) }
	l.Debug("", "hidden")
	l.Info("req-1", "hello %s", "world")
	l.Error("", "DB_DOWN", "cannot reach %q", "db")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 lines (debug filtered), got %q", buf.String())
	}
	var first, second map[string]string
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatal(err)
	}
	if first["level"] != "INFO" || first["msg"] != "hello world" || first["requestId"] != "req-1" || first["time"] != "2026-12-21T10:00:00Z" {
		t.Fatalf("first = %v", first)
	}
	if _, ok := first["code"]; ok {
		t.Fatal("empty code must be omitted")
	}
	if second["level"] != "ERROR" || second["code"] != "DB_DOWN" || second["msg"] != `cannot reach "db"` {
		t.Fatalf("second = %v", second)
	}
}

func TestTextFormatIsUnchanged(t *testing.T) {
	var buf bytes.Buffer
	l := NewWithFormat("debug", "TEXT", &buf)
	l.Warn("r9", "careful")
	l.Error("", "E1", "bad")
	out := buf.String()
	if !strings.Contains(out, "[WARN] [req:r9] careful") || !strings.Contains(out, "[ERROR] [E1] bad") {
		t.Fatalf("text output = %q", out)
	}
	if strings.Contains(out, "{") {
		t.Fatal("text format must not write JSON")
	}
}

func TestUnknownFormatFallsBackToText(t *testing.T) {
	var buf bytes.Buffer
	NewWithFormat("info", "xml", &buf).Info("", "x")
	if !strings.Contains(buf.String(), "[INFO] x") {
		t.Fatalf("got %q", buf.String())
	}
}

func TestCtxMethodsAddCorrelationAndCaller(t *testing.T) {
	var buf bytes.Buffer
	l := NewWithFormat("info", "json", &buf)
	var ctx context.Context = context.Background()
	h := requestid.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ctx = r.Context() }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	requestid.InfoFrom(ctx).Set("u-1", "TEACHER", "s-1")

	l.ErrorCtx(ctx, "X_FAILED", "could not %s", "save")
	l.InfoCtx(context.Background(), "no request") // outside a request: no fields
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	var first, second map[string]interface{}
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(lines[1]), &second)
	if first["requestId"] != requestid.FromContext(ctx) || first["userId"] != "u-1" || first["role"] != "TEACHER" ||
		first["schoolId"] != "s-1" || first["code"] != "X_FAILED" || first["msg"] != "could not save" {
		t.Fatalf("first = %v", first)
	}
	if _, ok := second["requestId"]; ok {
		t.Fatalf("second = %v", second)
	}
}

func TestTextFormatShowsCallerAfterMessage(t *testing.T) {
	var buf bytes.Buffer
	l := NewWithFormat("info", "text", &buf)
	l.Access(LevelWarn, Fields{RequestID: "r1", Code: "HTTP_REFUSED", UserID: "u1", Role: "PARENT", SchoolID: "s1"}, "GET /x 403 2ms")
	got := buf.String()
	if !strings.Contains(got, "[WARN] [req:r1] [HTTP_REFUSED] GET /x 403 2ms user=u1 role=PARENT school=s1") {
		t.Fatalf("got %q", got)
	}
}
