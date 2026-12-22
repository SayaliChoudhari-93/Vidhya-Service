package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// FamilyConcernRepository stores family concerns and their messages.
type FamilyConcernRepository struct {
	db *gorm.DB
}

// NewFamilyConcernRepository creates a FamilyConcernRepository.
func NewFamilyConcernRepository(db *gorm.DB) *FamilyConcernRepository {
	return &FamilyConcernRepository{db: db}
}

// Create stores a concern and its first message together.
func (r *FamilyConcernRepository) Create(ctx context.Context, c *model.FamilyConcern, m *model.FamilyConcernMessage) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(c).Error; err != nil {
			return fmt.Errorf("FamilyConcernRepository.Create: %w", err)
		}
		if err := tx.Create(m).Error; err != nil {
			return fmt.Errorf("FamilyConcernRepository.Create: message: %w", err)
		}
		return nil
	})
}

// Get loads one concern of the school.
func (r *FamilyConcernRepository) Get(ctx context.Context, schoolID, id string) (*model.FamilyConcern, error) {
	var c model.FamilyConcern
	if err := r.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).Take(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// AddMessage appends a message and touches the concern.
func (r *FamilyConcernRepository) AddMessage(ctx context.Context, c *model.FamilyConcern, m *model.FamilyConcernMessage) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(m).Error; err != nil {
			return fmt.Errorf("FamilyConcernRepository.AddMessage: %w", err)
		}
		return tx.Model(c).Where("id = ? AND school_id = ?", c.ID, c.SchoolID).Update("updated_at", m.CreatedAt).Error
	})
}

// Save stores a changed concern.
func (r *FamilyConcernRepository) Save(ctx context.Context, c *model.FamilyConcern) error {
	if err := r.db.WithContext(ctx).Save(c).Error; err != nil {
		return fmt.Errorf("FamilyConcernRepository.Save: %w", err)
	}
	return nil
}

// Messages returns a concern's messages, oldest first.
func (r *FamilyConcernRepository) Messages(ctx context.Context, schoolID, concernID string) ([]model.FamilyConcernMessage, error) {
	var out []model.FamilyConcernMessage
	err := r.db.WithContext(ctx).Where("concern_id = ? AND school_id = ?", concernID, schoolID).Order("created_at, id").Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("FamilyConcernRepository.Messages: %w", err)
	}
	return out, nil
}

// FamilyConcernFilter narrows List. Exactly one of the viewer fields is
// used: AllOfSchool (principal), TeacherID (raised by them, or about a
// child in a division they are class teacher of) or ParentID (their
// linked children, not under a court-order block).
type FamilyConcernFilter struct {
	Status      string
	StudentID   string
	AllOfSchool bool
	TeacherID   string
	ParentID    string
}

// List returns the concerns a viewer may see, newest activity first.
func (r *FamilyConcernRepository) List(ctx context.Context, schoolID string, f FamilyConcernFilter) ([]model.FamilyConcern, error) {
	q := r.db.WithContext(ctx).Where("family_concerns.school_id = ?", schoolID)
	if f.Status != "" {
		q = q.Where("family_concerns.status = ?", f.Status)
	}
	if f.StudentID != "" {
		q = q.Where("family_concerns.student_user_id = ?", f.StudentID)
	}
	switch {
	case f.AllOfSchool:
	case f.TeacherID != "":
		classTaught := r.db.Model(&model.Class{}).Select("id").Where("class_teacher_id = ? AND school_id = ?", f.TeacherID, schoolID)
		students := r.db.Model(&model.Student{}).Select("user_id").Where("class_id IN (?)", classTaught)
		q = q.Where("family_concerns.raised_by = ? OR family_concerns.student_user_id IN (?)", f.TeacherID, students)
	case f.ParentID != "":
		linked := r.db.Model(&model.ParentStudent{}).Select("student_user_id").Where("parent_user_id = ?", f.ParentID).
			Where("NOT EXISTS (SELECT 1 FROM parent_access_blocks b WHERE b.parent_user_id = parent_students.parent_user_id " +
				"AND b.student_user_id = parent_students.student_user_id AND b.lifted_at IS NULL)")
		q = q.Where("family_concerns.student_user_id IN (?)", linked)
	default:
		return []model.FamilyConcern{}, nil
	}
	var out []model.FamilyConcern
	if err := q.Order("family_concerns.updated_at DESC, family_concerns.id").Limit(200).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("FamilyConcernRepository.List: %w", err)
	}
	return out, nil
}

// IsClassTeacherOf reports whether teacherID is the class teacher of the
// student's division.
func (r *FamilyConcernRepository) IsClassTeacherOf(ctx context.Context, schoolID, teacherID, studentID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Table("students s").Joins("JOIN classes c ON c.id = s.class_id").
		Where("s.school_id = ? AND s.user_id = ? AND c.class_teacher_id = ?", schoolID, studentID, teacherID).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("FamilyConcernRepository.IsClassTeacherOf: %w", err)
	}
	return n > 0, nil
}
