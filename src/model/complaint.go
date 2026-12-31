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
	ID             string  `gorm:"column:id;primaryKey"`
	SchoolID       string  `gorm:"column:school_id"`
	StudentUserID  *string `gorm:"column:student_user_id"`
	AboutUserID    *string `gorm:"column:about_user_id"`
	FiledBy        *string `gorm:"column:filed_by"`
	FilerRole      string  `gorm:"column:filer_role"`
	Category       string  `gorm:"column:category"`
	AboutPrincipal bool    `gorm:"column:about_principal"`
	DescriptionEnc string  `gorm:"column:description_enc"`
	Status         string  `gorm:"column:status"`
	OutcomeNoteEnc *string `gorm:"column:outcome_note_enc"`
	// FilerNoteEnc is the filer's closing note when they resolve it.
	FilerNoteEnc    *string    `gorm:"column:filer_note_enc"`
	ResolvedByFiler bool       `gorm:"column:resolved_by_filer"`
	FiledAt         time.Time  `gorm:"column:filed_at"`
	ResolvedAt      *time.Time `gorm:"column:resolved_at"`
	UpdatedBy       *string    `gorm:"column:updated_by"`
	UpdatedAt       time.Time  `gorm:"column:updated_at"`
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
	// NotifyComplaintMeeting invites someone to a meeting set up from a
	// complaint; it says when and where, never what the complaint says.
	NotifyComplaintMeeting          = "COMPLAINT_MEETING"
	NotifyComplaintMeetingCancelled = "COMPLAINT_MEETING_CANCELLED"
	NotifyComplaintClosedByFiler    = "COMPLAINT_CLOSED_BY_FILER"
)

// Complaint meeting statuses.
const (
	ComplaintMeetingScheduled = "SCHEDULED"
	ComplaintMeetingCancelled = "CANCELLED"
)

// ComplaintMeeting is a meeting the principal (or a trustee) sets up after
// reading a complaint.
type ComplaintMeeting struct {
	ID           string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID     string     `json:"-" gorm:"column:school_id"`
	ComplaintID  string     `json:"complaintId" gorm:"column:complaint_id"`
	StartsAt     time.Time  `json:"startsAt" gorm:"column:starts_at"`
	EndsAt       time.Time  `json:"endsAt" gorm:"column:ends_at"`
	Location     string     `json:"location" gorm:"column:location"`
	Note         string     `json:"note,omitempty" gorm:"column:note"`
	Status       string     `json:"status" gorm:"column:status"`
	CreatedBy    *string    `json:"createdBy,omitempty" gorm:"column:created_by"`
	CancelledBy  *string    `json:"cancelledBy,omitempty" gorm:"column:cancelled_by"`
	CancelledAt  *time.Time `json:"cancelledAt,omitempty" gorm:"column:cancelled_at"`
	CancelReason string     `json:"cancelReason,omitempty" gorm:"column:cancel_reason"`
	CreatedAt    time.Time  `json:"createdAt" gorm:"column:created_at"`
}

// TableName pins the GORM table name.
func (ComplaintMeeting) TableName() string { return "complaint_meetings" }

// ComplaintMeetingPerson is one person invited to a complaint meeting.
type ComplaintMeetingPerson struct {
	MeetingID string `gorm:"column:meeting_id;primaryKey"`
	UserID    string `gorm:"column:user_id;primaryKey"`
	SchoolID  string `gorm:"column:school_id"`
}

// TableName pins the GORM table name.
func (ComplaintMeetingPerson) TableName() string { return "complaint_meeting_people" }
