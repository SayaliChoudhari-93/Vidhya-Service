package logger

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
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
