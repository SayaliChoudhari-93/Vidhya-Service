package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"vidhya-service/src/model"
)

// FamilyRepository answers "who should be told?" for notices to families
// and staff (absence streaks, fees, holidays, announcements, concerns).
type FamilyRepository struct {
	db *gorm.DB
}

// NewFamilyRepository creates a FamilyRepository.
func NewFamilyRepository(db *gorm.DB) *FamilyRepository {
	return &FamilyRepository{db: db}
}

// StudentFirstNames returns the first name of each of the school's students.
func (r *FamilyRepository) StudentFirstNames(ctx context.Context, schoolID string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct{ ID, FirstName string }
	err := r.db.WithContext(ctx).Model(&model.User{}).Select("id, first_name").
		Where("school_id = ? AND id IN ? AND role = ?", schoolID, ids, model.RoleStudent).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("FamilyRepository.StudentFirstNames: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = row.FirstName
	}
	return out, nil
}

// AudienceParents returns the active parents an announcement reaches: of a
// division, of a standard, or (both nil) of the whole school. A parent
// barred from a child by a court order is not reached through that child.
func (r *FamilyRepository) AudienceParents(ctx context.Context, schoolID string, classID *string, gradeLevel *int) ([]Recipient, error) {
	q := r.db.WithContext(ctx).Model(&model.User{}).Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND is_active = ? AND role = ?", schoolID, true, model.RoleParent)
	var classes *gorm.DB
	switch {
	case classID != nil && *classID != "":
		classes = r.db.Model(&model.Class{}).Select("id").Where("id = ? AND school_id = ?", *classID, schoolID)
	case gradeLevel != nil:
		classes = r.db.Model(&model.Class{}).Select("id").Where("grade_level = ? AND school_id = ?", *gradeLevel, schoolID)
	}
	if classes != nil {
		students := r.db.Model(&model.Student{}).Select("user_id").Where("class_id IN (?)", classes)
		linked := r.db.Model(&model.ParentStudent{}).Select("parent_user_id").Where("student_user_id IN (?)", students).
			Where("NOT EXISTS (SELECT 1 FROM parent_access_blocks b WHERE b.parent_user_id = parent_students.parent_user_id " +
				"AND b.student_user_id = parent_students.student_user_id AND b.lifted_at IS NULL)")
		direct := r.db.Model(&model.Student{}).Select("parent_id").Where("class_id IN (?) AND parent_id IS NOT NULL", classes)
		q = q.Where("id IN (?) OR id IN (?)", linked, direct)
	}
	var out []Recipient
	if err := q.Order("id").Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("FamilyRepository.AudienceParents: %w", err)
	}
	return out, nil
}

// ClassTeacherOf returns the active class teacher of the student's division.
func (r *FamilyRepository) ClassTeacherOf(ctx context.Context, schoolID, studentID string) (*Recipient, error) {
	var out []Recipient
	err := r.db.WithContext(ctx).Table("students s").
		Select("u.id AS user_id, u.first_name, u.email, u.role").
		Joins("JOIN classes c ON c.id = s.class_id").
		Joins("JOIN users u ON u.id = c.class_teacher_id").
		Where("s.school_id = ? AND s.user_id = ? AND u.is_active = ?", schoolID, studentID, true).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("FamilyRepository.ClassTeacherOf: %w", err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return &out[0], nil
}

// People returns the active users of the school among ids.
func (r *FamilyRepository) People(ctx context.Context, schoolID string, ids []string) ([]Recipient, error) {
	var out []Recipient
	if len(ids) == 0 {
		return out, nil
	}
	err := r.db.WithContext(ctx).Model(&model.User{}).Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND is_active = ? AND id IN ?", schoolID, true, ids).Order("id").Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("FamilyRepository.People: %w", err)
	}
	return out, nil
}

// Principals returns the school's active principals.
func (r *FamilyRepository) Principals(ctx context.Context, schoolID string) ([]Recipient, error) {
	var out []Recipient
	err := r.db.WithContext(ctx).Model(&model.User{}).Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND is_active = ? AND role = ?", schoolID, true, model.RolePrincipal).Order("id").Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("FamilyRepository.Principals: %w", err)
	}
	return out, nil
}

// RecentWholeDayAttendance returns a student's whole-day marks on or before
// day, newest first (at most limit).
func (r *FamilyRepository) RecentWholeDayAttendance(ctx context.Context, schoolID, studentID string, day time.Time, limit int) ([]model.Attendance, error) {
	var rows []model.Attendance
	err := r.db.WithContext(ctx).Where("school_id = ? AND student_id = ? AND subject_id IS NULL AND date <= ?", schoolID, studentID, day).
		Order("date DESC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("FamilyRepository.RecentWholeDayAttendance: %w", err)
	}
	return rows, nil
}

// ApprovedLeaves returns a student's approved leave overlapping [from, to].
func (r *FamilyRepository) ApprovedLeaves(ctx context.Context, schoolID, studentID string, from, to time.Time) ([]model.LeaveRequest, error) {
	var rows []model.LeaveRequest
	err := r.db.WithContext(ctx).Where("school_id = ? AND user_id = ? AND status = ? AND from_date <= ? AND to_date >= ?",
		schoolID, studentID, model.LeaveApproved, to, from).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("FamilyRepository.ApprovedLeaves: %w", err)
	}
	return rows, nil
}

// OpenFeesDueOn returns the school's unpaid instalments due on day.
func (r *FamilyRepository) OpenFeesDueOn(ctx context.Context, schoolID string, day time.Time) ([]model.StudentFee, error) {
	var rows []model.StudentFee
	err := r.db.WithContext(ctx).Where("school_id = ? AND due_date = ? AND status IN ?", schoolID, day,
		[]string{model.FeeDue, model.FeePartial}).Order("student_user_id, id").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("FamilyRepository.OpenFeesDueOn: %w", err)
	}
	return rows, nil
}

// ClaimFeeNotice records that a notice of kind about the instalment went
// out. It returns false when it already had.
func (r *FamilyRepository) ClaimFeeNotice(ctx context.Context, studentFeeID, kind string, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&model.FeeNotice{StudentFeeID: studentFeeID, Kind: kind, SentAt: now})
	if res.Error != nil {
		return false, fmt.Errorf("FamilyRepository.ClaimFeeNotice: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ActiveSchools returns the IDs of active schools.
func (r *FamilyRepository) ActiveSchools(ctx context.Context) ([]string, error) {
	var ids []string
	if err := r.db.WithContext(ctx).Model(&model.School{}).Where("is_active = ?", true).Order("id").Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("FamilyRepository.ActiveSchools: %w", err)
	}
	return ids, nil
}
