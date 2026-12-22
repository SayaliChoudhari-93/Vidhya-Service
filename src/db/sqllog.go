package db

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"vidhya-service/src/logger"
)

// sqlLogger replaces GORM's default logger, for two reasons:
//
//  1. Correlation. A slow or failed statement is logged with the request
//     ID, user and school of the request that ran it (repositories pass
//     the request context through WithContext). A slow page can then be
//     traced to the exact query.
//  2. No personal data. GORM's default logger prints statements with their
//     values filled in (names, phone numbers, Aadhaar ciphertext). This
//     one logs the parameterised SQL only ("WHERE id = $1"), see
//     ParamsFilter.
//
// It logs only what matters: statements slower than slowSQL (WARN
// SLOW_SQL) and errors (ERROR SQL_ERROR). "Record not found" is a normal
// outcome (it becomes a 404) and is not logged. Normal queries are never
// logged.
type sqlLogger struct {
	slow time.Duration
}

const slowSQL = 200 * time.Millisecond

// NewSQLLogger returns the GORM logger used in production.
//
// It also sets gormlogger.RecorderParamsFilter. GORM's Scan/Row/Rows
// methods record the statement through a separate recorder that ignores
// the logger's own ParamsFilter; without this, a failed Raw(...).Scan
// would log its values (TestSQLLoggerThroughGORMHidesValues).
func NewSQLLogger() gormlogger.Interface {
	gormlogger.RecorderParamsFilter = func(_ context.Context, sql string, _ ...interface{}) (string, []interface{}) {
		return sql, nil
	}
	return sqlLogger{slow: slowSQL}
}

func (l sqlLogger) LogMode(gormlogger.LogLevel) gormlogger.Interface { return l }

func (l sqlLogger) Info(ctx context.Context, msg string, args ...interface{}) {}

func (l sqlLogger) Warn(ctx context.Context, msg string, args ...interface{}) {
	logger.Log.WarnCtx(ctx, "gorm: "+msg, args...)
}

func (l sqlLogger) Error(ctx context.Context, msg string, args ...interface{}) {
	logger.Log.ErrorCtx(ctx, "SQL_ERROR", "gorm: "+msg, args...)
}

// ParamsFilter drops the bound values, so logged SQL never contains data.
func (l sqlLogger) ParamsFilter(_ context.Context, sql string, _ ...interface{}) (string, []interface{}) {
	return sql, nil
}

func (l sqlLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	elapsed := time.Since(begin)
	switch {
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound) && !errors.Is(err, context.Canceled):
		sql, rows := fc()
		logger.Log.ErrorCtx(ctx, "SQL_ERROR", "%s (rows=%d, %dms): %s", sql, rows, elapsed.Milliseconds(), errText(err))
	case elapsed > l.slow:
		sql, rows := fc()
		logger.Log.WarnCtx(ctx, "SLOW_SQL %dms rows=%d: %s", elapsed.Milliseconds(), rows, sql)
	}
}

// errText keeps driver errors short; they never contain bound values.
func errText(err error) string {
	s := err.Error()
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
