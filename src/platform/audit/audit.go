// Package audit records security-relevant and academic change events.
package audit

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/logger"
	"vidhya-service/src/model"
)

// Recorder writes audit log rows.
type Recorder struct {
	db *gorm.DB
}

// NewRecorder creates an audit Recorder.
func NewRecorder(db *gorm.DB) *Recorder {
	return &Recorder{db: db}
}

// Record inserts an audit log entry. Failures are logged by callers; audit
// must not break the primary request path.
func (r *Recorder) Record(ctx context.Context, schoolID, actorID, action, entityType, entityID, before, after, requestID string) error {
	row := &model.AuditLog{
		ID:         uuid.NewString(),
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		BeforeJSON: before,
		AfterJSON:  after,
		RequestID:  requestID,
		CreatedAt:  time.Now(),
	}
	if schoolID != "" {
		row.SchoolID = &schoolID
	}
	if actorID != "" {
		row.ActorID = &actorID
	}
	if err := r.db.WithContext(ctx).Create(row).Error; err != nil {
		// Callers treat auditing as best effort; a lost entry must still be
		// visible in the logs. Only the action and entity type are logged.
		logger.Log.Error(requestID, "AUDIT_WRITE_FAILED", "audit %s on %s not recorded: %s", action, entityType, err)
		return err
	}
	return nil
}

// RecordEntry inserts a full audit row (ID and time are filled in). If the
// school no longer exists the row is kept without it, so no event is lost.
func (r *Recorder) RecordEntry(ctx context.Context, row *model.AuditLog) error {
	if row.ID == "" {
		row.ID = uuid.NewString()
	}
	if row.CreatedAt.IsZero() {
		row.CreatedAt = time.Now()
	}
	err := r.db.WithContext(ctx).Create(row).Error
	if err != nil && row.SchoolID != nil {
		row.SchoolID = nil
		err = r.db.WithContext(ctx).Create(row).Error
	}
	if err != nil {
		logger.Log.Error(row.RequestID, "AUDIT_WRITE_FAILED", "audit %s on %s not recorded: %s", row.Action, row.EntityType, err)
	}
	return err
}

// List returns recent audit entries for a school.
func (r *Recorder) List(ctx context.Context, schoolID string, limit, offset int) ([]model.AuditLog, error) {
	var rows []model.AuditLog
	err := r.db.WithContext(ctx).
		Where("school_id = ?", schoolID).
		Order("created_at DESC").
		Limit(limit).Offset(offset).
		Find(&rows).Error
	return rows, err
}
