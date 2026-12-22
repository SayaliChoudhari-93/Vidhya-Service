package model

import "time"

// StudentSensitiveProfile is the stored, encrypted form of a student's
// Aadhaar, social category and medical details (one row per student). The
// *Enc fields hold ciphertext; only services/sensitive decrypts them, and
// this struct is never written to an API response.
type StudentSensitiveProfile struct {
	StudentUserID          string    `gorm:"column:student_user_id;primaryKey"`
	SchoolID               string    `gorm:"column:school_id"`
	AadhaarEnc             *string   `gorm:"column:aadhaar_enc"`
	AadhaarLast4           *string   `gorm:"column:aadhaar_last4"`
	AadhaarHash            *string   `gorm:"column:aadhaar_hash"`
	CategoryEnc            *string   `gorm:"column:category_enc"`
	AllergiesEnc           *string   `gorm:"column:allergies_enc"`
	EmergencyConditionsEnc *string   `gorm:"column:emergency_conditions_enc"`
	MedicalNotesEnc        *string   `gorm:"column:medical_notes_enc"`
	AccommodationsEnc      *string   `gorm:"column:accommodations_enc"`
	UpdatedBy              *string   `gorm:"column:updated_by"`
	CreatedAt              time.Time `gorm:"column:created_at"`
	UpdatedAt              time.Time `gorm:"column:updated_at"`
}

// TableName pins the GORM table name explicitly.
func (StudentSensitiveProfile) TableName() string { return "student_sensitive_profiles" }

// Social categories recorded for admission quotas and government returns.
// EWS and DG (disadvantaged group) are the Delhi RTE quota categories.
const (
	CategoryGeneral = "GENERAL"
	CategorySC      = "SC"
	CategoryST      = "ST"
	CategoryOBC     = "OBC"
	CategoryEWS     = "EWS"
	CategoryDG      = "DG"
)

// SocialCategories lists the accepted category values.
var SocialCategories = []string{CategoryGeneral, CategorySC, CategoryST, CategoryOBC, CategoryEWS, CategoryDG}
