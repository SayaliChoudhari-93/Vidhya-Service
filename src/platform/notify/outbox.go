// Package notify queues outbound notifications (email/SMS/push) for workers.
package notify

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/logger"
	"vidhya-service/src/model"
)

// Outbox queues notification messages. Phase 1 logs and stores rows; a
// future worker or Kafka consumer delivers them.
type Outbox struct {
	db *gorm.DB
}

// NewOutbox creates an Outbox.
func NewOutbox(db *gorm.DB) *Outbox {
	return &Outbox{db: db}
}

// Enqueue stores a notification for later delivery.
func (o *Outbox) Enqueue(ctx context.Context, schoolID *string, channel, recipient, subject, body, payloadJSON string) error {
	row := &model.NotificationOutbox{
		ID:          uuid.NewString(),
		Channel:     channel,
		Recipient:   recipient,
		Subject:     subject,
		Body:        body,
		PayloadJSON: payloadJSON,
		Status:      "PENDING",
		CreatedAt:   time.Now(),
	}
	if schoolID != nil {
		row.SchoolID = schoolID
	}
	if err := o.db.WithContext(ctx).Create(row).Error; err != nil {
		return err
	}
	logger.Log.Info("", "Notification queued: channel=%s recipient=%s subject=%s", channel, recipient, subject)
	return nil
}

// ListPending returns pending notifications (for a future dispatcher).
func (o *Outbox) ListPending(ctx context.Context, limit int) ([]model.NotificationOutbox, error) {
	var rows []model.NotificationOutbox
	err := o.db.WithContext(ctx).Where("status = ?", "PENDING").Order("created_at").Limit(limit).Find(&rows).Error
	return rows, err
}
