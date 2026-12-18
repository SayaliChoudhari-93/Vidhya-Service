package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// ParentRepository manages parent<->student links.
type ParentRepository struct {
	db *gorm.DB
}

// NewParentRepository creates a ParentRepository.
func NewParentRepository(db *gorm.DB) *ParentRepository {
	return &ParentRepository{db: db}
}

// CreateLink inserts a parent_students row.
func (r *ParentRepository) CreateLink(ctx context.Context, link *model.ParentStudent) error {
	if err := r.db.WithContext(ctx).Create(link).Error; err != nil {
		return fmt.Errorf("ParentRepository.CreateLink: %w", err)
	}
	return nil
}

// ExistsLink reports whether a parent is linked to a student.
func (r *ParentRepository) ExistsLink(ctx context.Context, parentUserID, studentUserID string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.ParentStudent{}).
		Where("parent_user_id = ? AND student_user_id = ?", parentUserID, studentUserID).
		Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("ParentRepository.ExistsLink: %w", err)
	}
	return count > 0, nil
}

// ListChildren returns students linked to a parent within a school.
func (r *ParentRepository) ListChildren(ctx context.Context, parentUserID, schoolID string) ([]model.StudentWithUser, error) {
	var out []model.StudentWithUser
	err := r.db.WithContext(ctx).
		Table("parent_students ps").
		Select(`s.*, u.first_name, u.last_name, u.email, u.phone, u.is_active`).
		Joins("JOIN students s ON s.user_id = ps.student_user_id").
		Joins("JOIN users u ON u.id = s.user_id").
		Where("ps.parent_user_id = ? AND ps.school_id = ?", parentUserID, schoolID).
		Order("u.first_name, u.last_name").
		Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("ParentRepository.ListChildren: %w", err)
	}
	return out, nil
}

// DeleteLink removes a parent-student link within a school and reports
// whether a link existed.
func (r *ParentRepository) DeleteLink(ctx context.Context, schoolID, parentUserID, studentUserID string) (bool, error) {
	res := r.db.WithContext(ctx).
		Where("school_id = ? AND parent_user_id = ? AND student_user_id = ?", schoolID, parentUserID, studentUserID).
		Delete(&model.ParentStudent{})
	if res.Error != nil {
		return false, fmt.Errorf("ParentRepository.DeleteLink: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}
