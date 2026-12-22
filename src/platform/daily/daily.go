// Package daily runs a job once a day at a fixed hour, India time. Jobs
// must be idempotent per day (each records what it sent), because a
// restart after the hour runs the day's job again.
package daily

import (
	"context"
	"time"

	"vidhya-service/src/logger"
	"vidhya-service/src/requestid"
)

// IST is the time zone every school served uses.
var IST = time.FixedZone("IST", 5*3600+1800)

// Next is the next time it is hour:00 IST, after now.
func Next(now time.Time, hour int) time.Time {
	t := now.In(IST)
	next := time.Date(t.Year(), t.Month(), t.Day(), hour, 0, 0, 0, IST)
	if !next.After(t) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// Today is the date in India, at midnight UTC (how dates are stored).
func Today(now time.Time) time.Time {
	t := now.In(IST)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// RunAt runs job every day at hour:00 IST until ctx ends; if started after
// the hour, it runs at once too. Each run gets its own correlation ID.
func RunAt(ctx context.Context, hour int, name string, job func(ctx context.Context) error) {
	run := func() {
		rc := requestid.ForJob(ctx, name)
		if err := job(rc); err != nil && ctx.Err() == nil {
			logger.Log.ErrorCtx(rc, "DAILY_JOB_FAILED", "%s: %v", name, err)
		}
	}
	if time.Now().In(IST).Hour() >= hour {
		run()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(Next(time.Now(), hour))):
			run()
		}
	}
}
