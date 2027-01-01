package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// UserRepository persists the users table (login identity + RBAC role for
// every principal: admin, principal, teacher, student, parent).
type UserRepository struct {
	db *gorm.DB
}

// NewUserRepository creates a UserRepository.
func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

// Create inserts a new user row.
func (r *UserRepository) Create(ctx context.Context, u *model.User) error {
	if err := r.db.WithContext(ctx).Create(u).Error; err != nil {
		return fmt.Errorf("UserRepository.Create: %w", err)
	}
	return nil
}

// GetByID fetches a user by ID.
func (r *UserRepository) GetByID(ctx context.Context, id string) (*model.User, error) {
	var u model.User
	if err := r.db.WithContext(ctx).First(&u, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("UserRepository.GetByID: %w", err)
	}
	return &u, nil
}

// GetByEmail fetches a user by email (case-insensitive), used for login.
func (r *UserRepository) GetByEmail(ctx context.Context, email string) (*model.User, error) {
	var u model.User
	if err := r.db.WithContext(ctx).First(&u, "lower(email) = lower(?)", email).Error; err != nil {
		return nil, fmt.Errorf("UserRepository.GetByEmail: %w", err)
	}
	return &u, nil
}

// Update persists changes to an existing user row.
func (r *UserRepository) Update(ctx context.Context, u *model.User) error {
	if err := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", u.ID).Updates(u).Error; err != nil {
		return fmt.Errorf("UserRepository.Update: %w", err)
	}
	return nil
}

// Delete soft-deletes a user by ID (deactivates rather than hard-deleting, to
// preserve referential integrity with attendance/exam history). It also
// revokes every outstanding access/refresh token for the user immediately.
func (r *UserRepository) Delete(ctx context.Context, id string) error {
	return r.SetActive(ctx, id, false)
}

// SetActive activates/deactivates a user. Either way the token version is
// bumped and refresh tokens are deleted so existing sessions end at once.
func (r *UserRepository) SetActive(ctx context.Context, id string, active bool) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.User{}).Where("id = ?", id).Updates(map[string]interface{}{
			"is_active":     active,
			"token_version": gorm.Expr("token_version + 1"),
			"updated_at":    time.Now(),
		}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", id).Delete(&model.RefreshToken{}).Error
	})
	if err != nil {
		return fmt.Errorf("UserRepository.SetActive: %w", err)
	}
	return nil
}

// SchoolActive reports whether the school exists and is active. Platform
// users (no school) are not checked by callers.
func (r *UserRepository) SchoolActive(ctx context.Context, schoolID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.School{}).Where("id = ? AND is_active = ?", schoolID, true).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("UserRepository.SchoolActive: %w", err)
	}
	return n == 1, nil
}

// UpdateColumns updates the given columns (including zero values, which
// Update/Updates with a struct would silently skip).
func (r *UserRepository) UpdateColumns(ctx context.Context, id string, cols map[string]interface{}) error {
	cols["updated_at"] = time.Now()
	if err := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Updates(cols).Error; err != nil {
		return fmt.Errorf("UserRepository.UpdateColumns: %w", err)
	}
	return nil
}

// RevokeSessions bumps the token version (invalidating every access token)
// and deletes all refresh tokens for the user.
// RevokeAllSessions ends every session of every user: all token versions
// move on and all refresh tokens are deleted. It returns how many refresh
// tokens were deleted.
func (r *UserRepository) RevokeAllSessions(ctx context.Context) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.User{}).Where("1 = 1").
			UpdateColumn("token_version", gorm.Expr("token_version + 1")).Error; err != nil {
			return err
		}
		res := tx.Where("1 = 1").Delete(&model.RefreshToken{})
		n = res.RowsAffected
		return res.Error
	})
	if err != nil {
		return 0, fmt.Errorf("UserRepository.RevokeAllSessions: %w", err)
	}
	return n, nil
}

func (r *UserRepository) RevokeSessions(ctx context.Context, id string) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.User{}).Where("id = ?", id).
			Update("token_version", gorm.Expr("token_version + 1")).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", id).Delete(&model.RefreshToken{}).Error
	})
	if err != nil {
		return fmt.Errorf("UserRepository.RevokeSessions: %w", err)
	}
	return nil
}

// RegisterFailedLogin atomically increments the failed-login counter and
// returns the new value.
func (r *UserRepository) RegisterFailedLogin(ctx context.Context, id string) (int, error) {
	var u model.User
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.User{}).Where("id = ?", id).
			Update("failed_login_count", gorm.Expr("failed_login_count + 1")).Error; err != nil {
			return err
		}
		return tx.Select("failed_login_count").First(&u, "id = ?", id).Error
	})
	if err != nil {
		return 0, fmt.Errorf("UserRepository.RegisterFailedLogin: %w", err)
	}
	return u.FailedLoginCount, nil
}

// ListBySchool lists users for a school, optionally filtered by role.
func (r *UserRepository) ListBySchool(ctx context.Context, schoolID string, role *model.Role, limit, offset int) ([]model.User, error) {
	var users []model.User
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if role != nil {
		q = q.Where("role = ?", *role)
	}
	if err := q.Order("created_at desc").Limit(limit).Offset(offset).Find(&users).Error; err != nil {
		return nil, fmt.Errorf("UserRepository.ListBySchool: %w", err)
	}
	return users, nil
}

// ExistsByEmail reports whether an active user with this email already exists.
func (r *UserRepository) ExistsByEmail(ctx context.Context, email string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.User{}).
		Where("lower(email) = lower(?) AND is_active = true", email).Count(&count).Error; err != nil {
		return false, fmt.Errorf("UserRepository.ExistsByEmail: %w", err)
	}
	return count > 0, nil
}

// ExistsByNamePhone reports whether an active user with the same first
// name, last name, and phone number already exists. This is the guard
// against accidentally creating the same person twice (e.g. re-submitting
// a student/teacher onboarding form): names alone are too common to be a
// reliable identity signal, but name+phone together is a strong duplicate
// indicator. schoolID is nil for platform-wide ADMIN accounts, in which
// case the check is scoped to other school-less admins only.
func (r *UserRepository) ExistsByNamePhone(ctx context.Context, schoolID *string, firstName, lastName, phone string) (bool, error) {
	var count int64
	q := r.db.WithContext(ctx).Model(&model.User{}).
		Where("lower(first_name) = lower(?) AND lower(last_name) = lower(?) AND phone = ? AND is_active = true",
			firstName, lastName, phone)
	if schoolID != nil {
		q = q.Where("school_id = ?", *schoolID)
	} else {
		q = q.Where("school_id IS NULL")
	}
	if err := q.Count(&count).Error; err != nil {
		return false, fmt.Errorf("UserRepository.ExistsByNamePhone: %w", err)
	}
	return count > 0, nil
}

// ClaimTOTPStep records step as the user's last accepted TOTP step, but only
// if it is newer than the stored one. It reports false when the step was
// already used (or an older code was sent), which blocks replaying a code.
// The check and the update are a single statement, so two requests racing
// with the same code cannot both succeed.
func (r *UserRepository) ClaimTOTPStep(ctx context.Context, id string, step int64) (bool, error) {
	res := r.db.WithContext(ctx).Model(&model.User{}).
		Where("id = ? AND mfa_last_step < ?", id, step).
		Updates(map[string]interface{}{"mfa_last_step": step, "updated_at": time.Now()})
	if res.Error != nil {
		return false, fmt.Errorf("UserRepository.ClaimTOTPStep: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}
