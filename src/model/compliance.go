package model

import "time"

// PrivacyNotice is one language of one version of a school's privacy
// notice (DPDP s.5, Rule 3). Versions are never edited.
type PrivacyNotice struct {
	ID          string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID    string    `json:"schoolId" gorm:"column:school_id"`
	Version     int       `json:"version" gorm:"column:version"`
	Language    string    `json:"language" gorm:"column:language"`
	Title       string    `json:"title" gorm:"column:title"`
	Body        string    `json:"body" gorm:"column:body"`
	PublishedBy *string   `json:"publishedBy,omitempty" gorm:"column:published_by"`
	PublishedAt time.Time `json:"publishedAt" gorm:"column:published_at"`
}

// TableName pins the GORM table name.
func (PrivacyNotice) TableName() string { return "privacy_notices" }

// How a consent was given.
const (
	ConsentMethodOffice       = "OFFICE"
	ConsentMethodParentOnline = "PARENT_ONLINE"
)

// ConsentHistory is one grant or withdrawal, kept for good.
type ConsentHistory struct {
	ID            string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID      string    `json:"schoolId" gorm:"column:school_id"`
	StudentUserID string    `json:"studentUserId" gorm:"column:student_user_id"`
	ConsentType   string    `json:"consentType" gorm:"column:consent_type"`
	Granted       bool      `json:"granted" gorm:"column:granted"`
	NoticeVersion *int      `json:"noticeVersion,omitempty" gorm:"column:notice_version"`
	Method        string    `json:"method" gorm:"column:method"`
	Verification  string    `json:"verification,omitempty" gorm:"column:verification"`
	ActorID       *string   `json:"actorId,omitempty" gorm:"column:actor_id"`
	ActorRole     string    `json:"actorRole" gorm:"column:actor_role"`
	RecordedAt    time.Time `json:"recordedAt" gorm:"column:recorded_at"`
}

// TableName pins the GORM table name.
func (ConsentHistory) TableName() string { return "consent_history" }

// Data request types (DPDP s.11-14) and statuses.
const (
	DataRequestGrievance  = "GRIEVANCE"
	DataRequestAccess     = "ACCESS"
	DataRequestCorrection = "CORRECTION"
	DataRequestErasure    = "ERASURE"
	DataRequestNomination = "NOMINATION"

	DataRequestOpen       = "OPEN"
	DataRequestInProgress = "IN_PROGRESS"
	DataRequestResolved   = "RESOLVED"
	DataRequestRejected   = "REJECTED"
)

// DataRequestTypes lists the accepted request types.
var DataRequestTypes = []string{DataRequestGrievance, DataRequestAccess, DataRequestCorrection, DataRequestErasure, DataRequestNomination}

// DataRequest is a grievance or data-rights request, answered within 90
// days (DueOn).
type DataRequest struct {
	ID            string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID      string     `json:"schoolId" gorm:"column:school_id"`
	RequesterID   *string    `json:"requesterId,omitempty" gorm:"column:requester_id"`
	RequesterRole string     `json:"requesterRole" gorm:"column:requester_role"`
	SubjectUserID string     `json:"subjectUserId" gorm:"column:subject_user_id"`
	RequestType   string     `json:"requestType" gorm:"column:request_type"`
	Details       string     `json:"details" gorm:"column:details"`
	Status        string     `json:"status" gorm:"column:status"`
	DueOn         time.Time  `json:"dueOn" gorm:"column:due_on;type:date"`
	CreatedAt     time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt     time.Time  `json:"updatedAt" gorm:"column:updated_at"`
	ResolvedAt    *time.Time `json:"resolvedAt,omitempty" gorm:"column:resolved_at"`
	ResolvedBy    *string    `json:"resolvedBy,omitempty" gorm:"column:resolved_by"`
	Resolution    string     `json:"resolution,omitempty" gorm:"column:resolution"`
	// Overdue is computed: still open after DueOn.
	Overdue bool `json:"overdue" gorm:"-"`
}

// TableName pins the GORM table name.
func (DataRequest) TableName() string { return "data_requests" }

// Incident severities and statuses.
const (
	SeverityLow      = "LOW"
	SeverityMedium   = "MEDIUM"
	SeverityHigh     = "HIGH"
	SeverityCritical = "CRITICAL"

	IncidentOpen      = "OPEN"
	IncidentContained = "CONTAINED"
	IncidentClosed    = "CLOSED"
)

// SecurityIncident is a personal data breach or cyber incident and the
// reports the law requires.
type SecurityIncident struct {
	ID                 string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID           string     `json:"schoolId" gorm:"column:school_id"`
	Title              string     `json:"title" gorm:"column:title"`
	Description        string     `json:"description" gorm:"column:description"`
	Severity           string     `json:"severity" gorm:"column:severity"`
	DataCategories     string     `json:"dataCategories" gorm:"column:data_categories"`
	Status             string     `json:"status" gorm:"column:status"`
	DetectedAt         time.Time  `json:"detectedAt" gorm:"column:detected_at"`
	CertInReportedAt   *time.Time `json:"certInReportedAt,omitempty" gorm:"column:cert_in_reported_at"`
	CertInReference    string     `json:"certInReference,omitempty" gorm:"column:cert_in_reference"`
	BoardReportedAt    *time.Time `json:"boardReportedAt,omitempty" gorm:"column:board_reported_at"`
	BoardReference     string     `json:"boardReference,omitempty" gorm:"column:board_reference"`
	FamiliesNotifiedAt *time.Time `json:"familiesNotifiedAt,omitempty" gorm:"column:families_notified_at"`
	CreatedBy          *string    `json:"createdBy,omitempty" gorm:"column:created_by"`
	CreatedAt          time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt          time.Time  `json:"updatedAt" gorm:"column:updated_at"`
	ClosedAt           *time.Time `json:"closedAt,omitempty" gorm:"column:closed_at"`
}

// TableName pins the GORM table name.
func (SecurityIncident) TableName() string { return "security_incidents" }

// SecurityIncidentStudent records that a student's family was told.
type SecurityIncidentStudent struct {
	IncidentID    string    `json:"incidentId" gorm:"column:incident_id;primaryKey"`
	SchoolID      string    `json:"schoolId" gorm:"column:school_id"`
	StudentUserID string    `json:"studentUserId" gorm:"column:student_user_id;primaryKey"`
	NotifiedAt    time.Time `json:"notifiedAt" gorm:"column:notified_at"`
	Recipients    int       `json:"recipients" gorm:"column:recipients"`
}

// TableName pins the GORM table name.
func (SecurityIncidentStudent) TableName() string { return "security_incident_students" }

// AuditSeal is the hash of one UTC day of one scope's audit rows, chained
// to the previous day's seal. Scope is the school id, or "" for platform
// rows.
type AuditSeal struct {
	Scope     string    `json:"scope" gorm:"column:scope;primaryKey"`
	Day       time.Time `json:"day" gorm:"column:day;primaryKey;type:date"`
	RowCount  int       `json:"rowCount" gorm:"column:row_count"`
	DayHash   string    `json:"dayHash" gorm:"column:day_hash"`
	ChainHash string    `json:"chainHash" gorm:"column:chain_hash"`
	SealedAt  time.Time `json:"sealedAt" gorm:"column:sealed_at"`
	Purged    bool      `json:"purged" gorm:"column:purged"`
}

// TableName pins the GORM table name.
func (AuditSeal) TableName() string { return "audit_seals" }

// FeeApproval records the fee committee's approval of a year's fees; while
// Locked, the year's fee plans, fee items and late-fee policy cannot change.
type FeeApproval struct {
	AcademicYearID string     `json:"academicYearId" gorm:"column:academic_year_id;primaryKey"`
	SchoolID       string     `json:"schoolId" gorm:"column:school_id"`
	ApprovedOn     time.Time  `json:"approvedOn" gorm:"column:approved_on;type:date"`
	ApprovedBy     string     `json:"approvedBy" gorm:"column:approved_by"`
	Reference      string     `json:"reference,omitempty" gorm:"column:reference"`
	Locked         bool       `json:"locked" gorm:"column:locked"`
	RecordedBy     *string    `json:"recordedBy,omitempty" gorm:"column:recorded_by"`
	RecordedAt     time.Time  `json:"recordedAt" gorm:"column:recorded_at"`
	UnlockedBy     *string    `json:"unlockedBy,omitempty" gorm:"column:unlocked_by"`
	UnlockedAt     *time.Time `json:"unlockedAt,omitempty" gorm:"column:unlocked_at"`
	UnlockReason   string     `json:"unlockReason,omitempty" gorm:"column:unlock_reason"`
}

// TableName pins the GORM table name.
func (FeeApproval) TableName() string { return "fee_approvals" }

// Child-protection concern statuses.
const (
	ConcernOpen     = "OPEN"
	ConcernReported = "REPORTED" // reported to the police / Special Juvenile Police Unit
	ConcernClosed   = "CLOSED"
)

// ChildProtectionConcern is the stored, encrypted form of a concern. Only
// services/childprotection decrypts it; it is never written to a response.
type ChildProtectionConcern struct {
	ID                 string     `gorm:"column:id;primaryKey"`
	SchoolID           string     `gorm:"column:school_id"`
	StudentUserID      string     `gorm:"column:student_user_id"`
	ReportedBy         *string    `gorm:"column:reported_by"`
	ReportedAt         time.Time  `gorm:"column:reported_at"`
	DescriptionEnc     string     `gorm:"column:description_enc"`
	Status             string     `gorm:"column:status"`
	PoliceReportedAt   *time.Time `gorm:"column:police_reported_at"`
	PoliceReferenceEnc *string    `gorm:"column:police_reference_enc"`
	ClosedAt           *time.Time `gorm:"column:closed_at"`
	ClosureNoteEnc     *string    `gorm:"column:closure_note_enc"`
	UpdatedBy          *string    `gorm:"column:updated_by"`
	UpdatedAt          time.Time  `gorm:"column:updated_at"`
}

// TableName pins the GORM table name.
func (ChildProtectionConcern) TableName() string { return "child_protection_concerns" }
