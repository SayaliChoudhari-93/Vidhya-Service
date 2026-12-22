package db

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"vidhya-service/src/logger"
	"vidhya-service/src/requestid"
)

func TestSQLLoggerLogsOnlySlowAndFailedWithCorrelationAndNoValues(t *testing.T) {
	var buf bytes.Buffer
	prev := logger.Log
	logger.Log = logger.NewWithFormat("DEBUG", "JSON", &buf)
	defer func() { logger.Log = prev }()

	l := NewSQLLogger().(sqlLogger)
	ctx := requestid.ForJob(context.Background(), "test")
	sql, vars := l.ParamsFilter(ctx, "SELECT * FROM users WHERE phone = $1", "+919812345678")
	if vars != nil || strings.Contains(sql, "9812") {
		t.Fatal("bound values must never be logged")
	}
	fc := func() (string, int64) { return sql, 1 }

	l.Trace(ctx, time.Now(), fc, nil)                                   // fast, fine: nothing
	l.Trace(ctx, time.Now(), fc, gorm.ErrRecordNotFound)                // a 404: nothing
	l.Trace(ctx, time.Now().Add(-time.Second), fc, nil)                 // slow
	l.Trace(ctx, time.Now(), fc, errors.New("relation does not exist")) // error
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want slow + error only, got %q", buf.String())
	}
	if !strings.Contains(lines[0], "SLOW_SQL") || !strings.Contains(lines[1], `"code":"SQL_ERROR"`) {
		t.Fatal(buf.String())
	}
	id := requestid.FromContext(ctx)
	for _, ln := range lines {
		if !strings.Contains(ln, `"requestId":"`+id+`"`) {
			t.Fatal("every SQL line carries the request ID:", ln)
		}
	}
	if strings.Contains(buf.String(), "9812") {
		t.Fatal("values leaked")
	}
}

func TestSQLLoggerThroughGORMHidesValues(t *testing.T) {
	var buf bytes.Buffer
	prev := logger.Log
	logger.Log = logger.NewWithFormat("DEBUG", "JSON", &buf)
	defer func() { logger.Log = prev }()

	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: NewSQLLogger()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestid.ForJob(context.Background(), "gorm")
	var n int
	_ = gdb.WithContext(ctx).Raw("SELECT count(*) FROM no_such_table WHERE phone = ?", "+919812345678").Scan(&n).Error
	out := buf.String()
	if !strings.Contains(out, "SQL_ERROR") || !strings.Contains(out, requestid.FromContext(ctx)) {
		t.Fatalf("the failed query is logged with its request ID: %q", out)
	}
	if strings.Contains(out, "9812345678") {
		t.Fatalf("GORM must log the statement without its values: %q", out)
	}
}
