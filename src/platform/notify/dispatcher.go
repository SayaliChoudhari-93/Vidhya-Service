package notify

import (
	"context"
	"encoding/base64"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/requestid"
)

func base64Std(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// Dispatcher polls the outbox and delivers pending emails.
type Dispatcher struct {
	db          *gorm.DB
	sender      Sender
	interval    time.Duration
	maxAttempts int
	batchSize   int
}

// NewDispatcher creates a Dispatcher.
func NewDispatcher(db *gorm.DB, sender Sender, interval time.Duration, maxAttempts int) *Dispatcher {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	return &Dispatcher{db: db, sender: sender, interval: interval, maxAttempts: maxAttempts, batchSize: 50}
}

// Run polls until ctx is cancelled.
func (d *Dispatcher) Run(ctx context.Context) {
	ticker := time.NewTicker(d.interval)
	defer ticker.Stop()
	for {
		// Each poll is one job run with its own correlation ID.
		run := requestid.ForJob(ctx, "mail")
		if _, err := d.DispatchOnce(run); err != nil && ctx.Err() == nil {
			logger.Log.ErrorCtx(run, "MAIL_DISPATCH_ERROR", "%s", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// DispatchOnce delivers one batch and returns how many were sent.
//
// Each row is claimed with a conditional UPDATE (attempts = attempts+1
// WHERE attempts = <seen>), so several service instances can run the
// dispatcher concurrently without sending the same email twice.
func (d *Dispatcher) DispatchOnce(ctx context.Context) (int, error) {
	var rows []model.NotificationOutbox
	err := d.db.WithContext(ctx).
		Where("status = ? AND channel = ? AND (next_attempt_at IS NULL OR next_attempt_at <= ?)",
			model.OutboxPending, ChannelEmail, time.Now()).
		Order("created_at").Limit(d.batchSize).Find(&rows).Error
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, row := range rows {
		if ctx.Err() != nil {
			return sent, ctx.Err()
		}
		// Claim: push next_attempt_at forward so other workers skip it.
		lease := time.Now().Add(2 * time.Minute)
		res := d.db.WithContext(ctx).Model(&model.NotificationOutbox{}).
			Where("id = ? AND status = ? AND attempts = ?", row.ID, model.OutboxPending, row.Attempts).
			Updates(map[string]interface{}{"attempts": row.Attempts + 1, "next_attempt_at": lease})
		if res.Error != nil || res.RowsAffected != 1 {
			continue // another worker claimed it
		}
		attempt := row.Attempts + 1

		sendErr := d.sender.Send(ctx, row.Recipient, row.Subject, row.Body)
		if sendErr == nil {
			now := time.Now()
			// Body is cleared once delivered: it may hold one-time links.
			d.db.WithContext(ctx).Model(&model.NotificationOutbox{}).Where("id = ?", row.ID).
				Updates(map[string]interface{}{"status": model.OutboxSent, "sent_at": now, "body": "", "last_error": ""})
			sent++
			continue
		}

		updates := map[string]interface{}{"last_error": truncate(sendErr.Error(), 500)}
		if attempt >= d.maxAttempts {
			updates["status"] = model.OutboxFailed
			// Logged under the ID of the request that queued the email, so
			// the failure joins that request's lines.
			logger.Log.Error(originOf(ctx, row), "MAIL_FAILED", "giving up on notification %s after %d attempts: %s", row.ID, attempt, sendErr)
		} else {
			// Exponential back-off: 30s, 1m, 2m, 4m, ...
			backoff := time.Duration(30<<uint(attempt-1)) * time.Second
			updates["next_attempt_at"] = time.Now().Add(backoff)
			logger.Log.Warn(originOf(ctx, row), "notification %s attempt %d failed, retrying in %s: %s", row.ID, attempt, backoff, sendErr)
		}
		d.db.WithContext(ctx).Model(&model.NotificationOutbox{}).Where("id = ?", row.ID).Updates(updates)
	}
	return sent, nil
}

// originOf is the correlation ID to log a delivery under: the request that
// queued the email, else the dispatcher run.
func originOf(ctx context.Context, row model.NotificationOutbox) string {
	if row.RequestID != "" {
		return row.RequestID
	}
	return requestid.FromContext(ctx)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
