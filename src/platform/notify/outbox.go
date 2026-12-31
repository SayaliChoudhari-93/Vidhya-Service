// Package notify implements outbound notifications using the transactional
// outbox pattern: business code enqueues a row (optionally inside the same
// DB transaction as the change that caused it) and a background Dispatcher
// delivers it through a Sender (SMTP in production, log in development),
// retrying with exponential back-off.
package notify

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/requestid"
)

// Channels supported by the outbox table's CHECK constraint.
const (
	ChannelEmail = "EMAIL"
	ChannelSMS   = "SMS"
	ChannelPush  = "PUSH"
)

// Outbox queues notification messages.
type Outbox struct {
	db *gorm.DB
}

// NewOutbox creates an Outbox.
func NewOutbox(db *gorm.DB) *Outbox {
	return &Outbox{db: db}
}

// WithDB returns an Outbox bound to another handle, typically a transaction,
// so the notification commits (or rolls back) with the business change.
func (o *Outbox) WithDB(db *gorm.DB) *Outbox {
	return &Outbox{db: db}
}

// Enqueue stores a notification for later delivery.
func (o *Outbox) Enqueue(ctx context.Context, schoolID *string, channel, recipient, subject, body, payloadJSON string) error {
	now := time.Now()
	row := &model.NotificationOutbox{
		ID:          uuid.NewString(),
		SchoolID:    schoolID,
		Channel:     channel,
		Recipient:   recipient,
		Subject:     subject,
		Body:        body,
		PayloadJSON: payloadJSON,
		Status:      model.OutboxPending,
		NextAttempt: &now,
		CreatedAt:   now,
		RequestID:   requestid.FromContext(ctx),
	}
	if err := o.db.WithContext(ctx).Create(row).Error; err != nil {
		return fmt.Errorf("notify.Enqueue: %w", err)
	}
	// Never log the body: it can contain one-time links.
	logger.Log.InfoCtx(ctx, "Notification queued: id=%s channel=%s recipient=%s", row.ID, channel, MaskEmail(recipient))
	return nil
}

// EnqueueEmail is a convenience wrapper for a rendered email Message.
func (o *Outbox) EnqueueEmail(ctx context.Context, schoolID *string, to string, msg Message) error {
	return o.Enqueue(ctx, schoolID, ChannelEmail, to, msg.Subject, msg.Body, "")
}

// ListPending returns notifications that are due for (re)delivery.
func (o *Outbox) ListPending(ctx context.Context, limit int) ([]model.NotificationOutbox, error) {
	var rows []model.NotificationOutbox
	err := o.db.WithContext(ctx).
		Where("status = ? AND (next_attempt_at IS NULL OR next_attempt_at <= ?)", model.OutboxPending, time.Now()).
		Order("created_at").Limit(limit).Find(&rows).Error
	return rows, err
}

// MaskEmail hides most of the local part of an address for logs
// ("riya.sharma@x.in" -> "r***@x.in").
func MaskEmail(email string) string {
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" {
		return "***"
	}
	return local[:1] + "***@" + domain
}

// ListBySchool returns a school's notifications, newest first.
func (o *Outbox) ListBySchool(ctx context.Context, schoolID, status string, limit, offset int) ([]model.NotificationOutbox, error) {
	return o.ListForViewer(ctx, schoolID, status, "", limit, offset)
}

// ListForViewer is ListBySchool for a viewer who may see only their own
// complaint-box mail (the principal): complaint emails to anyone but
// ownEmail are left out, since a complaint can be about the principal and
// even its subject or recipient would tell them. An empty ownEmail lists
// everything (the platform admin).
func (o *Outbox) ListForViewer(ctx context.Context, schoolID, status, ownEmail string, limit, offset int) ([]model.NotificationOutbox, error) {
	var rows []model.NotificationOutbox
	q := o.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if ownEmail != "" {
		q = q.Where("NOT (subject LIKE ? AND LOWER(recipient) <> LOWER(?))", "%] "+ComplaintSubjectTag+"%", ownEmail)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, err
}
