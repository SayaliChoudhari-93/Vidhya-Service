// Package audit records security-relevant and academic change events.
package audit

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/requestid"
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
	if row.RequestID == "" {
		// Rows written by a background job carry the job run's ID.
		row.RequestID = requestid.FromContext(ctx)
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
	return r.Find(ctx, schoolID, Filter{}, limit, offset)
}

// Filter narrows Find. Empty fields match everything.
type Filter struct {
	Action    string // e.g. SENSITIVE_READ, API_POST
	ActorID   string
	ActorRole string
	// StudentID matches rows about that student: as the entity, or named in
	// the details (a list read records every student it returned).
	StudentID string
	From, To  *time.Time
	// HideComplaints drops every row about these complaints: writes and
	// reads of one (entity id), and any row naming it in its details (list
	// reads, writes under it such as its meetings). Used for
	// complaints the viewer may not see, such as one about the principal.
	HideComplaints []string
}

// complaintEntities are the entity types complaint-box rows carry: the
// automatic write rows ("complaints") and the read rows ("complaint").
var complaintEntities = []string{"complaints", "complaint"}

// Find returns the school's audit rows matching f, newest first.
func (r *Recorder) Find(ctx context.Context, schoolID string, f Filter, limit, offset int) ([]model.AuditLog, error) {
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if f.Action != "" {
		q = q.Where("action = ?", f.Action)
	}
	if f.ActorID != "" {
		q = q.Where("actor_id = ?", f.ActorID)
	}
	if f.ActorRole != "" {
		q = q.Where("actor_role = ?", f.ActorRole)
	}
	if f.StudentID != "" {
		q = q.Where("(entity_id = ? OR details LIKE ?)", f.StudentID, `%"`+f.StudentID+`"%`)
	}
	if len(f.HideComplaints) > 0 {
		q = q.Where("NOT (entity_type IN ? AND entity_id IN ?)", complaintEntities, f.HideComplaints)
		for _, id := range f.HideComplaints {
			// Any row naming the complaint, whatever its type: a write under
			// it (a meeting set up or cancelled) carries it in its path.
			q = q.Where("COALESCE(details, '') NOT LIKE ?", `%"`+id+`"%`)
		}
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("created_at < ?", *f.To)
	}
	var rows []model.AuditLog
	err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, err
}
