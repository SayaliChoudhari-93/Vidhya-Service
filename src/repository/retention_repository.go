package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
	"vidhya-service/src/util"
)

// RetentionRepository records who left the school and erases personal data
// when the retention period is over (DATA-09). Every query names the school
// or a user id read from a school-scoped query.
type RetentionRepository struct {
	db *gorm.DB
}

// NewRetentionRepository creates a RetentionRepository.
func NewRetentionRepository(db *gorm.DB) *RetentionRepository { return &RetentionRepository{db: db} }

// ErrAlreadyErased is returned when the personal data is already gone.
var ErrAlreadyErased = errors.New("personal data already erased")

// UserInSchool returns a user of the school, or gorm.ErrRecordNotFound.
func (r *RetentionRepository) UserInSchool(ctx context.Context, schoolID, userID string) (*model.User, error) {
	var u model.User
	err := r.db.WithContext(ctx).Where("id = ? AND school_id = ? AND deleted_at IS NULL", userID, schoolID).Take(&u).Error
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// RecordExit marks a user as having left on the given date, switches the
// login off at once (tokens revoked), ends any custom-role assignment and,
// for a student, stores the TC number.
func (r *RetentionRepository) RecordExit(ctx context.Context, schoolID, userID string, leftOn time.Time, reason, tcNumber, actorID string) error {
	now := time.Now()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.User{}).
			Where("id = ? AND school_id = ? AND personal_data_erased_at IS NULL", userID, schoolID).
			Updates(map[string]interface{}{
				"left_on": leftOn, "leaving_reason": reason, "is_active": false,
				"token_version": gorm.Expr("token_version + 1"), "updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrAlreadyErased
		}
		if err := tx.Where("user_id = ?", userID).Delete(&model.RefreshToken{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.StaffAssignment{}).
			Where("school_id = ? AND user_id = ? AND revoked_at IS NULL", schoolID, userID).
			Updates(map[string]interface{}{"revoked_at": now, "revoked_by": actorID}).Error; err != nil {
			return err
		}
		return tx.Model(&model.Student{}).Where("user_id = ? AND school_id = ?", userID, schoolID).
			Update("tc_number", tcNumber).Error
	})
	if err != nil {
		return fmt.Errorf("RetentionRepository.RecordExit: %w", err)
	}
	return nil
}

// UndoExit clears the leaving date (a student re-admitted, a teacher who
// stayed) and switches the login back on, unless the data is already erased.
func (r *RetentionRepository) UndoExit(ctx context.Context, schoolID, userID string) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.User{}).
			Where("id = ? AND school_id = ? AND personal_data_erased_at IS NULL", userID, schoolID).
			Updates(map[string]interface{}{"left_on": nil, "leaving_reason": "", "is_active": true, "updated_at": time.Now()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrAlreadyErased
		}
		return tx.Model(&model.Student{}).Where("user_id = ? AND school_id = ?", userID, schoolID).
			Update("tc_number", "").Error
	})
	if err != nil {
		return fmt.Errorf("RetentionRepository.UndoExit: %w", err)
	}
	return nil
}

// LeaverRow is one person who left, with when their data is erased.
type LeaverRow struct {
	UserID        string     `json:"userId"`
	Role          model.Role `json:"role"`
	FirstName     string     `json:"firstName"`
	LastName      string     `json:"lastName"`
	LeftOn        time.Time  `json:"leftOn"`
	LeavingReason string     `json:"leavingReason"`
}

// Leavers lists the people of a school who left and whose data is not yet
// erased, earliest first.
func (r *RetentionRepository) Leavers(ctx context.Context, schoolID string) ([]LeaverRow, error) {
	var rows []LeaverRow
	err := r.db.WithContext(ctx).Model(&model.User{}).
		Select("id AS user_id, role, first_name, last_name, left_on, leaving_reason").
		Where("school_id = ? AND left_on IS NOT NULL AND personal_data_erased_at IS NULL AND deleted_at IS NULL", schoolID).
		Order("left_on, id").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("RetentionRepository.Leavers: %w", err)
	}
	return rows, nil
}

// DueForErasure lists users of every school who left on or before cutoff
// and are not yet erased.
func (r *RetentionRepository) DueForErasure(ctx context.Context, cutoff time.Time, limit int) ([]model.User, error) {
	var rows []model.User
	err := r.db.WithContext(ctx).
		Where("left_on IS NOT NULL AND left_on <= ? AND personal_data_erased_at IS NULL", cutoff).
		Order("left_on, id").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("RetentionRepository.DueForErasure: %w", err)
	}
	return rows, nil
}

// ErasedUser describes one erasure for the audit log.
type ErasedUser struct {
	UserID   string
	SchoolID string
	Role     model.Role
}

// EraseStudent erases a student's personal data and, in the same
// transaction, every parent left with no child in the school. It keeps
// the academic record: name, admission number, date of birth, gender,
// classes, attendance, marks, TC number, fees and consents.
func (r *RetentionRepository) EraseStudent(ctx context.Context, schoolID, studentID string, now time.Time) ([]ErasedUser, error) {
	var erased []ErasedUser
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ok, err := eraseLogin(tx, schoolID, studentID, now, false)
		if err != nil || !ok {
			return err
		}
		erased = append(erased, ErasedUser{UserID: studentID, SchoolID: schoolID, Role: model.RoleStudent})

		var parents []string
		if err := tx.Model(&model.ParentStudent{}).Where("school_id = ? AND student_user_id = ?", schoolID, studentID).
			Pluck("parent_user_id", &parents).Error; err != nil {
			return err
		}
		var direct []string
		if err := tx.Model(&model.Student{}).Where("school_id = ? AND user_id = ? AND parent_id IS NOT NULL", schoolID, studentID).
			Pluck("parent_id", &direct).Error; err != nil {
			return err
		}
		parents = append(parents, direct...)

		if err := tx.Model(&model.Student{}).Where("school_id = ? AND user_id = ?", schoolID, studentID).
			Updates(map[string]interface{}{"address": "", "blood_group": "", "parent_id": nil, "updated_at": now}).Error; err != nil {
			return err
		}
		for _, q := range []struct {
			m     interface{}
			where string
		}{
			{&model.ParentStudent{}, "school_id = ? AND student_user_id = ?"},
			{&model.StudentSensitiveProfile{}, "school_id = ? AND student_user_id = ?"},
			{&model.ParentAccessBlock{}, "school_id = ? AND student_user_id = ?"},
		} {
			if err := tx.Where(q.where, schoolID, studentID).Delete(q.m).Error; err != nil {
				return err
			}
		}
		// Free text a family typed: activity registration answers.
		if err := tx.Model(&model.ActivityRegistration{}).Where("school_id = ? AND student_user_id = ?", schoolID, studentID).
			Update("response", "").Error; err != nil {
			return err
		}

		seen := map[string]bool{}
		for _, p := range parents {
			if seen[p] {
				continue
			}
			seen[p] = true
			var links int64
			if err := tx.Model(&model.ParentStudent{}).Where("school_id = ? AND parent_user_id = ?", schoolID, p).Count(&links).Error; err != nil {
				return err
			}
			var direct int64
			if err := tx.Model(&model.Student{}).Where("school_id = ? AND parent_id = ?", schoolID, p).Count(&direct).Error; err != nil {
				return err
			}
			if links+direct > 0 {
				continue // still the parent of a child in the school
			}
			ok, err := eraseLogin(tx, schoolID, p, now, true)
			if err != nil {
				return err
			}
			if ok {
				if err := tx.Where("school_id = ? AND parent_user_id = ?", schoolID, p).Delete(&model.ParentAccessBlock{}).Error; err != nil {
					return err
				}
				erased = append(erased, ErasedUser{UserID: p, SchoolID: schoolID, Role: model.RoleParent})
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("RetentionRepository.EraseStudent: %w", err)
	}
	return erased, nil
}

// EraseStaff erases the personal data of a teacher, accountant, principal
// or STAFF user who left. The name stays (it is on marks, attendance and
// audit history); contact details, login and custom roles go.
func (r *RetentionRepository) EraseStaff(ctx context.Context, schoolID, userID string, now time.Time) (bool, error) {
	var ok bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		ok, err = eraseLogin(tx, schoolID, userID, now, false)
		if err != nil || !ok {
			return err
		}
		var ids []string
		if err := tx.Model(&model.StaffAssignment{}).Where("school_id = ? AND user_id = ?", schoolID, userID).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) > 0 {
			if err := tx.Where("assignment_id IN ?", ids).Delete(&model.StaffAssignmentClass{}).Error; err != nil {
				return err
			}
			return tx.Where("id IN ?", ids).Delete(&model.StaffAssignment{}).Error
		}
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("RetentionRepository.EraseStaff: %w", err)
	}
	return ok, nil
}

// eraseLogin removes a user's contact details and every way to sign in,
// and the free text of their leave applications and data requests. dropName also replaces
// the name (parents: their name is no longer tied to any child). It
// returns false when the user is already erased.
func eraseLogin(tx *gorm.DB, schoolID, userID string, now time.Time, dropName bool) (bool, error) {
	var u model.User
	if err := tx.Where("id = ? AND school_id = ?", userID, schoolID).Take(&u).Error; err != nil {
		return false, err
	}
	if u.PersonalDataErasedAt != nil {
		return false, nil
	}
	upd := map[string]interface{}{
		"email": "erased-" + userID + "@erased.invalid", "phone": "", "password_hash": util.UnusablePasswordHash,
		"is_active": false, "mfa_enabled": false, "mfa_secret": "", "mfa_pending_secret": "",
		"failed_login_count": 0, "locked_until": nil, "police_verification_ref": "",
		"token_version": gorm.Expr("token_version + 1"), "personal_data_erased_at": now, "updated_at": now,
	}
	if dropName {
		upd["first_name"], upd["last_name"] = "Erased", "parent"
	}
	if u.LeftOn == nil {
		// A parent leaves with their last child.
		upd["left_on"], upd["leaving_reason"] = now.Truncate(24*time.Hour), model.LeavingOther
	}
	if err := tx.Model(&model.User{}).Where("id = ?", userID).Updates(upd).Error; err != nil {
		return false, err
	}
	for _, m := range []interface{}{&model.RefreshToken{}, &model.PasswordResetToken{}, &model.MFARecoveryCode{}} {
		if err := tx.Where("user_id = ?", userID).Delete(m).Error; err != nil {
			return false, err
		}
	}
	if err := tx.Model(&model.LeaveRequest{}).Where("school_id = ? AND user_id = ?", schoolID, userID).
		Update("reason", "").Error; err != nil {
		return false, err
	}
	// Grievances and data requests they wrote, or that were about them,
	// keep their dates and outcome but lose the free text.
	if err := tx.Model(&model.DataRequest{}).Where("school_id = ? AND (requester_id = ? OR subject_user_id = ?)", schoolID, userID, userID).
		Updates(map[string]interface{}{"details": "", "resolution": ""}).Error; err != nil {
		return false, err
	}
	// Queued or sent emails still hold the address and the message.
	if err := tx.Where("recipient = ?", u.Email).Delete(&model.NotificationOutbox{}).Error; err != nil {
		return false, err
	}
	return true, nil
}

// PurgeAuditLogs deletes a school's audit rows from before the UTC day of
// cutoff (school "" means platform rows, which have no school) and returns
// how many. Whole days go, so the seals of those days (audit_seals) are
// marked purged instead of failing verification.
func (r *RetentionRepository) PurgeAuditLogs(ctx context.Context, schoolID string, cutoff time.Time) (int64, error) {
	c := cutoff.UTC()
	day := time.Date(c.Year(), c.Month(), c.Day(), 0, 0, 0, 0, time.UTC)
	var n int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Where("created_at < ?", day)
		if schoolID == "" {
			q = q.Where("school_id IS NULL")
		} else {
			q = q.Where("school_id = ?", schoolID)
		}
		res := q.Delete(&model.AuditLog{})
		if res.Error != nil {
			return res.Error
		}
		n = res.RowsAffected
		return tx.Model(&model.AuditSeal{}).Where("scope = ? AND day < ? AND purged = ?", schoolID, day, false).
			Update("purged", true).Error
	})
	if err != nil {
		return 0, fmt.Errorf("RetentionRepository.PurgeAuditLogs: %w", err)
	}
	return n, nil
}

// AuditYearsBySchool returns every school with its audit-log retention in
// years (0 when the school has no policy row).
func (r *RetentionRepository) AuditYearsBySchool(ctx context.Context) (map[string]int, error) {
	var rows []struct {
		ID    string
		Years *int
	}
	err := r.db.WithContext(ctx).Table("schools").
		Select("schools.id AS id, data_retention_policies.audit_log_years AS years").
		Joins("LEFT JOIN data_retention_policies ON data_retention_policies.school_id = schools.id").
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("RetentionRepository.AuditYearsBySchool: %w", err)
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		if row.Years != nil {
			out[row.ID] = *row.Years
		} else {
			out[row.ID] = 0
		}
	}
	return out, nil
}
