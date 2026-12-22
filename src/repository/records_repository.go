package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// RecordsRepository reads and writes school registers: staff police
// verification and the admission and withdrawal register. Every query names
// the school.
type RecordsRepository struct {
	db *gorm.DB
}

// NewRecordsRepository creates a RecordsRepository.
func NewRecordsRepository(db *gorm.DB) *RecordsRepository { return &RecordsRepository{db: db} }

// StaffRoles are the roles whose police verification the school tracks.
var StaffRoles = []model.Role{model.RolePrincipal, model.RoleTeacher, model.RoleAccountant, model.RoleStaff}

// SetPoliceVerification stores (or, with a nil date, clears) a staff
// member's verification. It returns false when the user is not current
// staff of the school.
func (r *RecordsRepository) SetPoliceVerification(ctx context.Context, schoolID, userID string, on *time.Time, ref string) (bool, error) {
	res := r.db.WithContext(ctx).Model(&model.User{}).
		Where("id = ? AND school_id = ? AND role IN ? AND deleted_at IS NULL AND personal_data_erased_at IS NULL", userID, schoolID, StaffRoles).
		Updates(map[string]interface{}{"police_verified_on": on, "police_verification_ref": ref, "updated_at": time.Now()})
	if res.Error != nil {
		return false, fmt.Errorf("RecordsRepository.SetPoliceVerification: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

// StaffVerification is a staff member and their police verification.
type StaffVerification struct {
	UserID                string     `json:"userId"`
	FirstName             string     `json:"firstName"`
	LastName              string     `json:"lastName"`
	Role                  model.Role `json:"role"`
	PoliceVerifiedOn      *time.Time `json:"policeVerifiedOn,omitempty"`
	PoliceVerificationRef string     `json:"policeVerificationRef,omitempty"`
}

// UnverifiedStaff lists current staff not verified, or verified before
// olderThan (nil: only the unverified).
func (r *RecordsRepository) UnverifiedStaff(ctx context.Context, schoolID string, olderThan *time.Time) ([]StaffVerification, error) {
	q := r.db.WithContext(ctx).Model(&model.User{}).
		Select("id AS user_id, first_name, last_name, role, police_verified_on, police_verification_ref").
		Where("school_id = ? AND role IN ? AND deleted_at IS NULL AND left_on IS NULL AND is_active = ?", schoolID, StaffRoles, true)
	if olderThan != nil {
		q = q.Where("(police_verified_on IS NULL OR police_verified_on < ?)", *olderThan)
	} else {
		q = q.Where("police_verified_on IS NULL")
	}
	var rows []StaffVerification
	if err := q.Order("first_name, last_name, id").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("RecordsRepository.UnverifiedStaff: %w", err)
	}
	return rows, nil
}

// RegisterEntry is one line of the admission and withdrawal register.
type RegisterEntry struct {
	UserID          string     `json:"userId"`
	AdmissionNumber string     `json:"admissionNumber"`
	FirstName       string     `json:"firstName"`
	LastName        string     `json:"lastName"`
	DateOfBirth     *time.Time `json:"dateOfBirth,omitempty"`
	DOBProof        string     `json:"dobProof,omitempty"`
	Gender          string     `json:"gender,omitempty"`
	ClassID         *string    `json:"classId,omitempty"`
	AdmittedOn      time.Time  `json:"admittedOn"`
	LeftOn          *time.Time `json:"leftOn,omitempty"`
	LeavingReason   string     `json:"leavingReason,omitempty"`
	TCNumber        string     `json:"tcNumber,omitempty"`
}

// AdmissionRegister lists every student ever admitted (leavers included,
// erased or not: the register is kept for good), by admission number;
// with from/to, those admitted in that range.
func (r *RecordsRepository) AdmissionRegister(ctx context.Context, schoolID string, from, to *time.Time) ([]RegisterEntry, error) {
	q := r.db.WithContext(ctx).Table("students s").
		Select("s.user_id, s.admission_number, u.first_name, u.last_name, s.date_of_birth, s.dob_proof, s.gender, "+
			"s.class_id, s.created_at AS admitted_on, u.left_on, u.leaving_reason, s.tc_number").
		Joins("JOIN users u ON u.id = s.user_id").
		Where("s.school_id = ?", schoolID)
	if from != nil {
		q = q.Where("s.created_at >= ?", *from)
	}
	if to != nil {
		q = q.Where("s.created_at < ?", *to)
	}
	var rows []RegisterEntry
	if err := q.Order("s.admission_number, s.user_id").Limit(20000).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("RecordsRepository.AdmissionRegister: %w", err)
	}
	return rows, nil
}
