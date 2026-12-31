package model

import "time"

// Complaint box: abuse and bullying reported by a student or a parent.
// See services/complaint for who may read what.

// Complaint categories.
const (
	ComplaintPhysicalAbuse = "PHYSICAL_ABUSE"
	ComplaintMentalAbuse   = "MENTAL_ABUSE"
	ComplaintSexualAbuse   = "SEXUAL_ABUSE"
	ComplaintBullying      = "BULLYING"
	ComplaintHarassment    = "HARASSMENT"
	ComplaintMisconduct    = "MISCONDUCT"
	ComplaintOther         = "OTHER"
)

// ComplaintCategories lists every category.
var ComplaintCategories = []string{ComplaintPhysicalAbuse, ComplaintMentalAbuse, ComplaintSexualAbuse, ComplaintBullying, ComplaintHarassment, ComplaintMisconduct, ComplaintOther}

// Complaint statuses.
const (
	ComplaintOpen       = "OPEN"
	ComplaintInProgress = "IN_PROGRESS"
	ComplaintResolved   = "RESOLVED"
)

// Complaint is the stored, encrypted form. Only services/complaint
// decrypts it; it is never written to a response.
type Complaint struct {
	ID             string     `gorm:"column:id;primaryKey"`
	SchoolID       string     `gorm:"column:school_id"`
	StudentUserID  *string    `gorm:"column:student_user_id"`
	AboutUserID    *string    `gorm:"column:about_user_id"`
	FiledBy        *string    `gorm:"column:filed_by"`
	FilerRole      string     `gorm:"column:filer_role"`
	Category       string     `gorm:"column:category"`
	AboutPrincipal bool       `gorm:"column:about_principal"`
	DescriptionEnc string     `gorm:"column:description_enc"`
	Status         string     `gorm:"column:status"`
	OutcomeNoteEnc *string    `gorm:"column:outcome_note_enc"`
	FiledAt        time.Time  `gorm:"column:filed_at"`
	ResolvedAt     *time.Time `gorm:"column:resolved_at"`
	UpdatedBy      *string    `gorm:"column:updated_by"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

// TableName pins the GORM table name.
func (Complaint) TableName() string { return "complaints" }

// ComplaintDigest records that a school's daily summary went out.
type ComplaintDigest struct {
	SchoolID   string    `gorm:"column:school_id;primaryKey"`
	DigestDate time.Time `gorm:"column:digest_date;primaryKey;type:date"`
	SentAt     time.Time `gorm:"column:sent_at"`
}

// TableName pins the GORM table name.
func (ComplaintDigest) TableName() string { return "complaint_digests" }

// In-app notification kinds of the complaint box.
const (
	NotifyComplaintFiled   = "COMPLAINT_FILED"
	NotifyComplaintUpdated = "COMPLAINT_UPDATED"
	NotifyComplaintDigest  = "COMPLAINT_DAILY_SUMMARY"
)
