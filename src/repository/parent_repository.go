package repository

import (
	"context"
	"fmt"
	"time"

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
		Where("NOT EXISTS (SELECT 1 FROM parent_access_blocks b WHERE b.parent_user_id = parent_students.parent_user_id " +
			"AND b.student_user_id = parent_students.student_user_id AND b.lifted_at IS NULL)").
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
		Where("NOT EXISTS (SELECT 1 FROM parent_access_blocks b WHERE b.parent_user_id = ps.parent_user_id " +
			"AND b.student_user_id = ps.student_user_id AND b.lifted_at IS NULL)").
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

// ParentContact is how to reach a student's parent.
type ParentContact struct {
	UserID    string `json:"userId"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Phone     string `json:"phone,omitempty"`
}

// ContactsOf returns the active parents of each student of the school,
// linked either way (parent_students or students.parent_id).
func (r *ParentRepository) ContactsOf(ctx context.Context, schoolID string, studentIDs []string) (map[string][]ParentContact, error) {
	out := map[string][]ParentContact{}
	if len(studentIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		StudentUserID string
		ParentContact
	}
	err := r.db.WithContext(ctx).Raw(`
		SELECT l.student_user_id, u.id AS user_id, u.first_name, u.last_name, u.email, u.phone
		FROM (
			SELECT student_user_id, parent_user_id FROM parent_students WHERE school_id = ? AND student_user_id IN ?
			UNION
			SELECT user_id, parent_id FROM students WHERE school_id = ? AND user_id IN ? AND parent_id IS NOT NULL
		) l
		JOIN users u ON u.id = l.parent_user_id
		WHERE u.school_id = ? AND u.role = ? AND u.is_active = ?
		  AND NOT EXISTS (SELECT 1 FROM parent_access_blocks b
		                  WHERE b.parent_user_id = l.parent_user_id AND b.student_user_id = l.student_user_id AND b.lifted_at IS NULL)
		ORDER BY l.student_user_id, u.first_name, u.last_name`,
		schoolID, studentIDs, schoolID, studentIDs, schoolID, model.RoleParent, true).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ParentRepository.ContactsOf: %w", err)
	}
	for _, row := range rows {
		out[row.StudentUserID] = append(out[row.StudentUserID], row.ParentContact)
	}
	return out, nil
}

// ActiveBlockExists reports whether the parent is barred from the student.
func (r *ParentRepository) ActiveBlockExists(ctx context.Context, schoolID, parentUserID, studentUserID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.ParentAccessBlock{}).
		Where("school_id = ? AND parent_user_id = ? AND student_user_id = ? AND lifted_at IS NULL", schoolID, parentUserID, studentUserID).
		Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("ParentRepository.ActiveBlockExists: %w", err)
	}
	return n > 0, nil
}

// CreateBlock stores a block.
func (r *ParentRepository) CreateBlock(ctx context.Context, b *model.ParentAccessBlock) error {
	if err := r.db.WithContext(ctx).Create(b).Error; err != nil {
		return fmt.Errorf("ParentRepository.CreateBlock: %w", err)
	}
	return nil
}

// ParentBlockRow is a block with the parent's name.
type ParentBlockRow struct {
	model.ParentAccessBlock
	ParentFirstName string `json:"parentFirstName"`
	ParentLastName  string `json:"parentLastName"`
}

// BlocksOf lists the blocks on a student, newest first; activeOnly drops
// lifted ones.
func (r *ParentRepository) BlocksOf(ctx context.Context, schoolID, studentUserID string, activeOnly bool) ([]ParentBlockRow, error) {
	var rows []ParentBlockRow
	q := r.db.WithContext(ctx).Table("parent_access_blocks b").
		Select("b.*, u.first_name AS parent_first_name, u.last_name AS parent_last_name").
		Joins("JOIN users u ON u.id = b.parent_user_id").
		Where("b.school_id = ? AND b.student_user_id = ?", schoolID, studentUserID)
	if activeOnly {
		q = q.Where("b.lifted_at IS NULL")
	}
	if err := q.Order("b.created_at DESC, b.id").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("ParentRepository.BlocksOf: %w", err)
	}
	return rows, nil
}

// LiftBlock ends an active block of the student; false when none matched.
func (r *ParentRepository) LiftBlock(ctx context.Context, schoolID, studentUserID, blockID, liftedBy, reason string, at time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&model.ParentAccessBlock{}).
		Where("id = ? AND school_id = ? AND student_user_id = ? AND lifted_at IS NULL", blockID, schoolID, studentUserID).
		Updates(map[string]interface{}{"lifted_at": at, "lifted_by": liftedBy, "lift_reason": reason})
	if res.Error != nil {
		return false, fmt.Errorf("ParentRepository.LiftBlock: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}
