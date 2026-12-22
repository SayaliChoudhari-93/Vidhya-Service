// Package logger provides a minimal structured logger for Vidhya Service.
//
// It intentionally avoids any external logging framework so the service has
// zero dependency risk here. It writes leveled lines to stdout, which is
// what both local `docker compose logs` and AWS CloudWatch expect:
//
//   - TEXT (default): "2026/12/21 10:00:00 [INFO] [req:abc] message key=value"
//   - JSON (LOG_FORMAT=JSON): one object per line with time, level, msg and,
//     when present, requestId, code and the request fields (userId, role,
//     schoolId, method, route, status, durationMs), so CloudWatch Logs
//     Insights and other tools can filter on fields.
//
// Correlation: every line written for a request carries its request ID
// (see package requestid). Use the *Ctx methods in code that has a context:
// they add the request ID and the verified caller (user, role, school IDs)
// without each call site passing them. What never goes in a log line:
// passwords, tokens, OTPs, request or response bodies, names, emails (mask
// them with notify.MaskEmail), phone numbers, query strings.
package logger

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"vidhya-service/src/requestid"
)

// Level represents a log severity level.
type Level int

// Log levels, ordered by severity.
const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

// Logger is a small leveled logger writing to stdout.
type Logger struct {
	minLevel Level
	json     bool
	out      io.Writer
	std      *log.Logger
	mu       sync.Mutex
	now      func() time.Time
}

// Log is the package-level logger instance used across the service.
var Log = New("INFO")

// New creates a text Logger configured with the given minimum level
// (DEBUG, INFO, WARN, ERROR - case-insensitive; defaults to INFO).
func New(levelName string) *Logger {
	return NewWithFormat(levelName, "TEXT", os.Stdout)
}

// NewWithFormat creates a Logger writing TEXT or JSON lines to out. An
// unknown format writes TEXT.
func NewWithFormat(levelName, format string, out io.Writer) *Logger {
	return &Logger{
		minLevel: parseLevel(levelName),
		json:     strings.EqualFold(strings.TrimSpace(format), "JSON"),
		out:      out,
		std:      log.New(out, "", log.LstdFlags),
		now:      time.Now,
	}
}

func parseLevel(name string) Level {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "DEBUG":
		return LevelDebug
	case "WARN", "WARNING":
		return LevelWarn
	case "ERROR":
		return LevelError
	default:
		return LevelInfo
	}
}

type jsonLine struct {
	Time       string `json:"time"`
	Level      string `json:"level"`
	RequestID  string `json:"requestId,omitempty"`
	Code       string `json:"code,omitempty"`
	Msg        string `json:"msg"`
	UserID     string `json:"userId,omitempty"`
	Role       string `json:"role,omitempty"`
	SchoolID   string `json:"schoolId,omitempty"`
	Method     string `json:"method,omitempty"`
	Route      string `json:"route,omitempty"`
	Status     int    `json:"status,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
}

// Fields are the structured parts of a line. All are optional.
type Fields struct {
	RequestID, Code        string
	UserID, Role, SchoolID string
	Method, Route          string
	Status                 int
	DurationMs, Bytes      int64
}

func (l *Logger) write(level Level, levelName, requestID, code, msg string) {
	l.writeFields(level, levelName, Fields{RequestID: requestID, Code: code}, msg)
}

func (l *Logger) writeFields(level Level, levelName string, f Fields, msg string) {
	if level < l.minLevel {
		return
	}
	if l.json {
		b, err := json.Marshal(jsonLine{Time: l.now().UTC().Format(time.RFC3339Nano), Level: levelName,
			RequestID: f.RequestID, Code: f.Code, Msg: msg, UserID: f.UserID, Role: f.Role, SchoolID: f.SchoolID,
			Method: f.Method, Route: f.Route, Status: f.Status, DurationMs: f.DurationMs, Bytes: f.Bytes})
		if err != nil {
			return
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		_, _ = l.out.Write(append(b, '\n'))
		return
	}
	if f.Code != "" {
		msg = fmt.Sprintf("[%s] %s", f.Code, msg)
	}
	var kv []string
	for _, p := range [][2]string{{"user", f.UserID}, {"role", f.Role}, {"school", f.SchoolID}} {
		if p[1] != "" {
			kv = append(kv, p[0]+"="+p[1])
		}
	}
	if len(kv) > 0 {
		msg += " " + strings.Join(kv, " ")
	}
	if f.RequestID != "" {
		l.std.Printf("[%s] [req:%s] %s", levelName, f.RequestID, msg)
		return
	}
	l.std.Printf("[%s] %s", levelName, msg)
}

// fromCtx collects the correlation fields a context carries.
func fromCtx(ctx context.Context, code string) Fields {
	f := Fields{RequestID: requestid.FromContext(ctx), Code: code}
	f.UserID, f.Role, f.SchoolID = requestid.InfoFrom(ctx).Get()
	return f
}

// InfoCtx logs at INFO with the context's request ID and caller.
func (l *Logger) InfoCtx(ctx context.Context, format string, args ...interface{}) {
	l.writeFields(LevelInfo, "INFO", fromCtx(ctx, ""), fmt.Sprintf(format, args...))
}

// WarnCtx logs at WARN with the context's request ID and caller.
func (l *Logger) WarnCtx(ctx context.Context, format string, args ...interface{}) {
	l.writeFields(LevelWarn, "WARN", fromCtx(ctx, ""), fmt.Sprintf(format, args...))
}

// ErrorCtx logs at ERROR with a stable code, the context's request ID and
// caller.
func (l *Logger) ErrorCtx(ctx context.Context, code, format string, args ...interface{}) {
	l.writeFields(LevelError, "ERROR", fromCtx(ctx, code), fmt.Sprintf(format, args...))
}

// Access writes the one line logged for every HTTP request (see
// web.AccessLog). The level follows the outcome: ERROR for 5xx, WARN for
// refusals worth watching (401, 403, 429) and slow requests, INFO otherwise.
func (l *Logger) Access(level Level, f Fields, msg string) {
	names := map[Level]string{LevelDebug: "DEBUG", LevelInfo: "INFO", LevelWarn: "WARN", LevelError: "ERROR"}
	l.writeFields(level, names[level], f, msg)
}

// Debug logs a debug-level message, optionally tagged with a request ID.
func (l *Logger) Debug(requestID, format string, args ...interface{}) {
	l.write(LevelDebug, "DEBUG", requestID, "", fmt.Sprintf(format, args...))
}

// Info logs an info-level message, optionally tagged with a request ID.
func (l *Logger) Info(requestID, format string, args ...interface{}) {
	l.write(LevelInfo, "INFO", requestID, "", fmt.Sprintf(format, args...))
}

// Warn logs a warning-level message, optionally tagged with a request ID.
func (l *Logger) Warn(requestID, format string, args ...interface{}) {
	l.write(LevelWarn, "WARN", requestID, "", fmt.Sprintf(format, args...))
}

// Error logs an error-level message. code is a short machine-readable tag
// used to grep logs; it may be left empty.
func (l *Logger) Error(requestID, code, format string, args ...interface{}) {
	l.write(LevelError, "ERROR", requestID, code, fmt.Sprintf(format, args...))
}

// Configure re-initializes the package-level Log with the given level and
// format (TEXT or JSON).
func Configure(levelName, format string) {
	Log = NewWithFormat(levelName, format, os.Stdout)
}
