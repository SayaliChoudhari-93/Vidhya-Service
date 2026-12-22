// Package logger provides a minimal structured logger for Vidhya Service.
//
// It intentionally avoids any external logging framework so the service has
// zero dependency risk here. It writes leveled lines to stdout, which is
// what both local `docker compose logs` and AWS CloudWatch expect:
//
//   - TEXT (default): "2026/12/21 10:00:00 [INFO] [req:abc] message"
//   - JSON (LOG_FORMAT=JSON): one object per line with time, level, msg and,
//     when present, requestId and code, so CloudWatch Logs Insights and
//     other tools can filter on fields.
package logger

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"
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
	Time      string `json:"time"`
	Level     string `json:"level"`
	RequestID string `json:"requestId,omitempty"`
	Code      string `json:"code,omitempty"`
	Msg       string `json:"msg"`
}

func (l *Logger) write(level Level, levelName, requestID, code, msg string) {
	if level < l.minLevel {
		return
	}
	if l.json {
		b, err := json.Marshal(jsonLine{Time: l.now().UTC().Format(time.RFC3339Nano), Level: levelName,
			RequestID: requestID, Code: code, Msg: msg})
		if err != nil {
			return
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		_, _ = l.out.Write(append(b, '\n'))
		return
	}
	if code != "" {
		msg = fmt.Sprintf("[%s] %s", code, msg)
	}
	if requestID != "" {
		l.std.Printf("[%s] [req:%s] %s", levelName, requestID, msg)
		return
	}
	l.std.Printf("[%s] %s", levelName, msg)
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
