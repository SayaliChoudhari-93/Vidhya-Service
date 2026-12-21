package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// StaffRepository persists custom roles and their assignments to STAFF users.
type StaffRepository struct {
	db *gorm.DB
}

// NewStaffRepository creates a StaffRepository.
func NewStaffRepository(db *gorm.DB) *StaffRepository { return &StaffRepository{db: db} }

// CreateRole inserts a custom role.
func (r *StaffRepository) CreateRole(ctx context.Context, role *model.CustomRole) error {
	if err := r.db.WithContext(ctx).Create(role).Error; err != nil {
		return fmt.Errorf("StaffRepository.CreateRole: %w", err)
	}
	return nil
}

// SaveRole updates a custom role's editable fields.
func (r *StaffRepository) SaveRole(ctx context.Context, role *model.CustomRole) error {
	err := r.db.WithContext(ctx).Model(&model.CustomRole{}).Where("id = ? AND school_id = ?", role.ID, role.SchoolID).
		Updates(map[string]interface{}{
			"name": role.Name, "description": role.Description, "permissions": role.PermsCSV,
			"is_active": role.IsActive, "updated_at": time.Now(),
		}).Error
	if err != nil {
		return fmt.Errorf("StaffRepository.SaveRole: %w", err)
	}
	return nil
}

// GetRole returns a custom role of the school, or gorm.ErrRecordNotFound.
func (r *StaffRepository) GetRole(ctx context.Context, schoolID, id string) (*model.CustomRole, error) {
	var role model.CustomRole
	if err := r.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).First(&role).Error; err != nil {
		return nil, err
	}
	return &role, nil
}

// ListRoles returns the school's custom roles by name.
func (r *StaffRepository) ListRoles(ctx context.Context, schoolID string) ([]model.CustomRole, error) {
	var roles []model.CustomRole
	if err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).Order("name").Limit(500).Find(&roles).Error; err != nil {
		return nil, fmt.Errorf("StaffRepository.ListRoles: %w", err)
	}
	return roles, nil
}

// RoleNameTaken reports whether another role of the school has this name
// (case-insensitive).
func (r *StaffRepository) RoleNameTaken(ctx context.Context, schoolID, name, exceptID string) (bool, error) {
	var n int64
	q := r.db.WithContext(ctx).Model(&model.CustomRole{}).Where("school_id = ? AND lower(name) = lower(?)", schoolID, name)
	if exceptID != "" {
		q = q.Where("id <> ?", exceptID)
	}
	if err := q.Count(&n).Error; err != nil {
		return false, fmt.Errorf("StaffRepository.RoleNameTaken: %w", err)
	}
	return n > 0, nil
}

// CreateAssignment inserts an assignment and its divisions in one transaction.
func (r *StaffRepository) CreateAssignment(ctx context.Context, as *model.StaffAssignment) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(as).Error; err != nil {
			return err
		}
		for _, c := range as.ClassIDs {
			if err := tx.Create(&model.StaffAssignmentClass{AssignmentID: as.ID, ClassID: c, SchoolID: as.SchoolID}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("StaffRepository.CreateAssignment: %w", err)
	}
	return nil
}

// Assignments returns a user's assignments (revoked ones too, newest
// first) with their divisions.
func (r *StaffRepository) Assignments(ctx context.Context, schoolID, userID string) ([]model.StaffAssignment, error) {
	var rows []model.StaffAssignment
	if err := r.db.WithContext(ctx).Where("school_id = ? AND user_id = ?", schoolID, userID).
		Order("created_at DESC").Limit(200).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("StaffRepository.Assignments: %w", err)
	}
	return rows, r.attachClasses(ctx, rows)
}

func (r *StaffRepository) attachClasses(ctx context.Context, rows []model.StaffAssignment) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
		rows[i].ClassIDs = []string{}
	}
	var links []model.StaffAssignmentClass
	if err := r.db.WithContext(ctx).Where("assignment_id IN ?", ids).Order("class_id").Find(&links).Error; err != nil {
		return fmt.Errorf("StaffRepository.attachClasses: %w", err)
	}
	for _, l := range links {
		for i := range rows {
			if rows[i].ID == l.AssignmentID {
				rows[i].ClassIDs = append(rows[i].ClassIDs, l.ClassID)
			}
		}
	}
	return nil
}

// ActiveGrant is an assignment in force together with its role's permissions.
type ActiveGrant struct {
	Assignment  model.StaffAssignment
	Permissions string
}

// LiveGrants returns the user's unrevoked assignments whose custom role is
// active. The caller filters by date.
func (r *StaffRepository) LiveGrants(ctx context.Context, userID string) ([]ActiveGrant, error) {
	var rows []model.StaffAssignment
	err := r.db.WithContext(ctx).Table("staff_assignments").
		Joins("JOIN custom_roles cr ON cr.id = staff_assignments.custom_role_id AND cr.is_active = ?", true).
		Where("staff_assignments.user_id = ? AND staff_assignments.revoked_at IS NULL", userID).
		Select("staff_assignments.*").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("StaffRepository.LiveGrants: %w", err)
	}
	if err := r.attachClasses(ctx, rows); err != nil {
		return nil, err
	}
	out := make([]ActiveGrant, 0, len(rows))
	for _, a := range rows {
		var role model.CustomRole
		if err := r.db.WithContext(ctx).Select("permissions").Where("id = ?", a.CustomRoleID).First(&role).Error; err != nil {
			return nil, fmt.Errorf("StaffRepository.LiveGrants role: %w", err)
		}
		out = append(out, ActiveGrant{Assignment: a, Permissions: role.PermsCSV})
	}
	return out, nil
}

// Revoke ends an assignment now. It returns false when there was no live
// assignment with that id for the user in the school.
func (r *StaffRepository) Revoke(ctx context.Context, schoolID, userID, assignmentID, by string) (bool, error) {
	res := r.db.WithContext(ctx).Model(&model.StaffAssignment{}).
		Where("id = ? AND school_id = ? AND user_id = ? AND revoked_at IS NULL", assignmentID, schoolID, userID).
		Updates(map[string]interface{}{"revoked_at": time.Now(), "revoked_by": by})
	if res.Error != nil {
		return false, fmt.Errorf("StaffRepository.Revoke: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

// StaffUsers lists the school's STAFF users.
func (r *StaffRepository) StaffUsers(ctx context.Context, schoolID string, limit, offset int) ([]model.User, error) {
	var users []model.User
	if err := r.db.WithContext(ctx).Where("school_id = ? AND role = ?", schoolID, model.RoleStaff).
		Order("first_name, last_name").Limit(limit).Offset(offset).Find(&users).Error; err != nil {
		return nil, fmt.Errorf("StaffRepository.StaffUsers: %w", err)
	}
	return users, nil
}

// IsStaffOf reports whether userID is a STAFF user of the school.
func (r *StaffRepository) IsStaffOf(ctx context.Context, schoolID, userID string) (bool, error) {
	var n int64
	if err := r.db.WithContext(ctx).Model(&model.User{}).
		Where("id = ? AND school_id = ? AND role = ?", userID, schoolID, model.RoleStaff).Count(&n).Error; err != nil {
		return false, fmt.Errorf("StaffRepository.IsStaffOf: %w", err)
	}
	return n == 1, nil
}
