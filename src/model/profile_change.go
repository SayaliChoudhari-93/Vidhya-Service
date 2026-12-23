package model

import "time"

// Profile change requests: a user asks to change their phone number, or a
// student's address (the student, or a parent for their child); the office
// (ADMIN or PRINCIPAL) approves or rejects. Nothing changes until approved,
// so a mistyped or malicious change never lands unseen.
const (
	ProfileFieldPhone   = "PHONE"
	ProfileFieldAddress = "ADDRESS"

	ProfileChangePending  = "PENDING"
	ProfileChangeApproved = "APPROVED"
	ProfileChangeRejected = "REJECTED"
)

// ProfileChangeFields lists the fields a user may ask to change.
var ProfileChangeFields = []string{ProfileFieldPhone, ProfileFieldAddress}

// ProfileChangeRequest is one requested change.
type ProfileChangeRequest struct {
	ID          string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID    string     `json:"schoolId" gorm:"column:school_id"`
	RequestedBy string     `json:"requestedBy" gorm:"column:requested_by"`
	SubjectID   string     `json:"subjectUserId" gorm:"column:subject_user_id"` // whose record changes
	Field       string     `json:"field" gorm:"column:field"`
	OldValue    string     `json:"oldValue,omitempty" gorm:"column:old_value"`
	NewValue    string     `json:"newValue" gorm:"column:new_value"`
	Note        string     `json:"note,omitempty" gorm:"column:note"`
	Status      string     `json:"status" gorm:"column:status"`
	ReviewedBy  *string    `json:"reviewedBy,omitempty" gorm:"column:reviewed_by"`
	ReviewedAt  *time.Time `json:"reviewedAt,omitempty" gorm:"column:reviewed_at"`
	ReviewNote  string     `json:"reviewNote,omitempty" gorm:"column:review_note"`
	CreatedAt   time.Time  `json:"createdAt" gorm:"column:created_at"`

	// Filled on lists (not stored).
	RequestedByName string `json:"requestedByName,omitempty" gorm:"-"`
	SubjectName     string `json:"subjectName,omitempty" gorm:"-"`
}

// TableName pins the GORM table name explicitly.
func (ProfileChangeRequest) TableName() string { return "profile_change_requests" }
