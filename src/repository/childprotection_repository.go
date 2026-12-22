package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// ChildProtectionRepository stores child-protection concerns (encrypted by
// services/childprotection). Every query names the school.
type ChildProtectionRepository struct {
	db *gorm.DB
}

// NewChildProtectionRepository creates a ChildProtectionRepository.
func NewChildProtectionRepository(db *gorm.DB) *ChildProtectionRepository {
	return &ChildProtectionRepository{db: db}
}

// ConcernRow is a stored concern with the student's name.
type ConcernRow struct {
	model.ChildProtectionConcern
	FirstName string
	LastName  string
}

// Create stores a concern.
func (r *ChildProtectionRepository) Create(ctx context.Context, c *model.ChildProtectionConcern) error {
	if err := r.db.WithContext(ctx).Create(c).Error; err != nil {
		return fmt.Errorf("ChildProtectionRepository.Create: %w", err)
	}
	return nil
}

func (r *ChildProtectionRepository) query(ctx context.Context, schoolID string) *gorm.DB {
	return r.db.WithContext(ctx).Table("child_protection_concerns c").
		Select("c.*, u.first_name, u.last_name").
		Joins("JOIN users u ON u.id = c.student_user_id").
		Where("c.school_id = ?", schoolID)
}

// Get returns a concern of the school, or gorm.ErrRecordNotFound.
func (r *ChildProtectionRepository) Get(ctx context.Context, schoolID, id string) (*ConcernRow, error) {
	var rows []ConcernRow
	if err := r.query(ctx, schoolID).Where("c.id = ?", id).Limit(1).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("ChildProtectionRepository.Get: %w", err)
	}
	if len(rows) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &rows[0], nil
}

// List returns the school's concerns, newest first; status "" for all.
func (r *ChildProtectionRepository) List(ctx context.Context, schoolID, status string) ([]ConcernRow, error) {
	q := r.query(ctx, schoolID)
	if status != "" {
		q = q.Where("c.status = ?", status)
	}
	var rows []ConcernRow
	if err := q.Order("c.reported_at DESC, c.id").Limit(500).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("ChildProtectionRepository.List: %w", err)
	}
	return rows, nil
}

// Save writes a changed concern.
func (r *ChildProtectionRepository) Save(ctx context.Context, c *model.ChildProtectionConcern) error {
	err := r.db.WithContext(ctx).Model(&model.ChildProtectionConcern{}).Where("school_id = ? AND id = ?", c.SchoolID, c.ID).
		Updates(map[string]interface{}{
			"status": c.Status, "police_reported_at": c.PoliceReportedAt, "police_reference_enc": c.PoliceReferenceEnc,
			"closed_at": c.ClosedAt, "closure_note_enc": c.ClosureNoteEnc, "updated_by": c.UpdatedBy, "updated_at": c.UpdatedAt,
		}).Error
	if err != nil {
		return fmt.Errorf("ChildProtectionRepository.Save: %w", err)
	}
	return nil
}
