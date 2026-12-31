package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
)

// RequireExpert refuses to give a teacher a subject they are not expert
// in (teacher_subjects). A nil or empty teacher means "no teacher yet" and
// passes. Every place a teacher gets a subject (a division's subject, a
// timetable period) calls it, so the rule holds whatever screen or API
// call is used.
func RequireExpert(ctx context.Context, db *gorm.DB, teacherID *string, subjectID string) error {
	if teacherID == nil || *teacherID == "" {
		return nil
	}
	var n int64
	if err := db.WithContext(ctx).Model(&model.TeacherSubject{}).
		Where("teacher_user_id = ? AND subject_id = ?", *teacherID, subjectID).Count(&n).Error; err != nil {
		return fmt.Errorf("repository.RequireExpert: %w", err)
	}
	if n == 0 {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload,
			"this teacher is not an expert in this subject; add the subject to the teacher's expertise first")
	}
	return nil
}

// RequireExpert is RequireExpert on the repository's database.
func (r *AcademicRepository) RequireExpert(ctx context.Context, teacherID *string, subjectID string) error {
	return RequireExpert(ctx, r.db, teacherID, subjectID)
}

// RequireExpert is RequireExpert on the repository's database.
func (r *PilotRepository) RequireExpert(ctx context.Context, teacherID *string, subjectID string) error {
	return RequireExpert(ctx, r.db, teacherID, subjectID)
}
