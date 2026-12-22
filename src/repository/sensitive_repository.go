package repository

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"vidhya-service/src/model"
)

// SensitiveRepository stores the encrypted sensitive profile of students.
// It never sees plaintext: services/sensitive encrypts before Save and
// decrypts after Get. Every query names the school.
type SensitiveRepository struct {
	db *gorm.DB
}

// NewSensitiveRepository creates a SensitiveRepository.
func NewSensitiveRepository(db *gorm.DB) *SensitiveRepository { return &SensitiveRepository{db: db} }

// Get returns the stored profile of a student, or nil when none exists.
func (r *SensitiveRepository) Get(ctx context.Context, schoolID, studentID string) (*model.StudentSensitiveProfile, error) {
	var p model.StudentSensitiveProfile
	err := r.db.WithContext(ctx).
		Where("school_id = ? AND student_user_id = ?", schoolID, studentID).
		Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("SensitiveRepository.Get: %w", err)
	}
	return &p, nil
}

// AadhaarHolder returns the student in the school whose Aadhaar has this
// keyed hash, or "" when none.
func (r *SensitiveRepository) AadhaarHolder(ctx context.Context, schoolID, hash string) (string, error) {
	var ids []string
	err := r.db.WithContext(ctx).Model(&model.StudentSensitiveProfile{}).
		Where("school_id = ? AND aadhaar_hash = ?", schoolID, hash).
		Limit(1).Pluck("student_user_id", &ids).Error
	if err != nil {
		return "", fmt.Errorf("SensitiveRepository.AadhaarHolder: %w", err)
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

// Update loads the student's row under a row lock (a new, empty row when
// none exists), lets apply change it, then writes every column back, all in
// one transaction, so two concurrent edits (a parent's medical update and
// the office's Aadhaar entry) cannot overwrite each other.
func (r *SensitiveRepository) Update(ctx context.Context, schoolID, studentID string,
	apply func(tx *SensitiveRepository, p *model.StudentSensitiveProfile) error) (*model.StudentSensitiveProfile, error) {
	var out *model.StudentSensitiveProfile
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p model.StudentSensitiveProfile
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("school_id = ? AND student_user_id = ?", schoolID, studentID).
			Take(&p).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			p = model.StudentSensitiveProfile{StudentUserID: studentID, SchoolID: schoolID}
		} else if err != nil {
			return err
		}
		if err := apply(&SensitiveRepository{db: tx}, &p); err != nil {
			return err
		}
		if err := (&SensitiveRepository{db: tx}).save(ctx, &p); err != nil {
			return err
		}
		out = &p
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("SensitiveRepository.Update: %w", err)
	}
	return out, nil
}

// save inserts or replaces the whole row (every column, including the ones
// cleared to NULL).
func (r *SensitiveRepository) save(ctx context.Context, p *model.StudentSensitiveProfile) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "student_user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"aadhaar_enc", "aadhaar_last4", "aadhaar_hash", "category_enc", "allergies_enc",
			"emergency_conditions_enc", "medical_notes_enc", "accommodations_enc", "updated_by", "updated_at",
		}),
	}).Create(p).Error
}
