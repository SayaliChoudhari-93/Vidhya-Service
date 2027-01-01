package model

import "time"

// RefreshToken stores a hashed refresh token for session renewal.
type RefreshToken struct {
	ID          string    `json:"id" gorm:"column:id;primaryKey"`
	UserID      string    `json:"userId" gorm:"column:user_id"`
	TokenHash   string    `json:"-" gorm:"column:token_hash"`
	DeviceLabel string    `json:"deviceLabel,omitempty" gorm:"column:device_label"`
	ExpiresAt   time.Time `json:"expiresAt" gorm:"column:expires_at"`
	CreatedAt   time.Time `json:"createdAt" gorm:"column:created_at"`
	// SessionStartedAt is when the user signed in; a session ends for good
	// AUTH_SESSION_MAX_LIFETIME later. Nil on rows from before 045 (use
	// CreatedAt).
	SessionStartedAt *time.Time `json:"sessionStartedAt,omitempty" gorm:"column:session_started_at"`
	// Remember is the user's "keep me signed in on this device" choice.
	Remember bool `json:"remember" gorm:"column:remember"`
}

func (RefreshToken) TableName() string { return "refresh_tokens" }

// MFARecoveryCode is a one-time backup code for two-factor sign-in, used when
// the authenticator app is not available. Only a SHA-256 hash is stored.
type MFARecoveryCode struct {
	ID        string     `json:"id" gorm:"column:id;primaryKey"`
	UserID    string     `json:"userId" gorm:"column:user_id"`
	CodeHash  string     `json:"-" gorm:"column:code_hash"`
	UsedAt    *time.Time `json:"usedAt,omitempty" gorm:"column:used_at"`
	CreatedAt time.Time  `json:"createdAt" gorm:"column:created_at"`
}

func (MFARecoveryCode) TableName() string { return "mfa_recovery_codes" }

// PasswordResetToken is a one-time password reset token.
type PasswordResetToken struct {
	ID        string     `json:"id" gorm:"column:id;primaryKey"`
	UserID    string     `json:"userId" gorm:"column:user_id"`
	TokenHash string     `json:"-" gorm:"column:token_hash"`
	ExpiresAt time.Time  `json:"expiresAt" gorm:"column:expires_at"`
	UsedAt    *time.Time `json:"usedAt,omitempty" gorm:"column:used_at"`
	CreatedAt time.Time  `json:"createdAt" gorm:"column:created_at"`
}

func (PasswordResetToken) TableName() string { return "password_reset_tokens" }

// AuditLog records who changed what for compliance disputes.
type AuditLog struct {
	ID         string  `json:"id" gorm:"column:id;primaryKey"`
	SchoolID   *string `json:"schoolId,omitempty" gorm:"column:school_id"`
	ActorID    *string `json:"actorId,omitempty" gorm:"column:actor_id"`
	Action     string  `json:"action" gorm:"column:action"`
	EntityType string  `json:"entityType" gorm:"column:entity_type"`
	EntityID   string  `json:"entityId" gorm:"column:entity_id"`
	BeforeJSON string  `json:"beforeJson,omitempty" gorm:"column:before_json"`
	AfterJSON  string  `json:"afterJson,omitempty" gorm:"column:after_json"`
	RequestID  string  `json:"requestId,omitempty" gorm:"column:request_id"`
	// Request context, filled for every write through the API.
	ActorRole  string    `json:"actorRole,omitempty" gorm:"column:actor_role"`
	HTTPMethod string    `json:"httpMethod,omitempty" gorm:"column:http_method"`
	Route      string    `json:"route,omitempty" gorm:"column:route"`
	StatusCode int       `json:"statusCode,omitempty" gorm:"column:status_code"`
	Outcome    string    `json:"outcome,omitempty" gorm:"column:outcome"` // SUCCESS, DENIED, REJECTED, ERROR
	Details    string    `json:"details,omitempty" gorm:"column:details"` // JSON: path ids, never the body
	CreatedAt  time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (AuditLog) TableName() string { return "audit_logs" }

// IdempotencyKey caches a prior response for safe retries.
type IdempotencyKey struct {
	Key            string    `json:"key" gorm:"column:key;primaryKey"`
	SchoolID       string    `json:"schoolId" gorm:"column:school_id"`
	Path           string    `json:"path" gorm:"column:path"`
	ResponseStatus int       `json:"responseStatus" gorm:"column:response_status"`
	ResponseBody   string    `json:"responseBody" gorm:"column:response_body"`
	CreatedAt      time.Time `json:"createdAt" gorm:"column:created_at"`
	ExpiresAt      time.Time `json:"expiresAt" gorm:"column:expires_at"`
}

func (IdempotencyKey) TableName() string { return "idempotency_keys" }

// ParentStudent links a parent user to their child(ren).
type ParentStudent struct {
	ParentUserID  string    `json:"parentUserId" gorm:"column:parent_user_id;primaryKey"`
	StudentUserID string    `json:"studentUserId" gorm:"column:student_user_id;primaryKey"`
	SchoolID      string    `json:"schoolId" gorm:"column:school_id"`
	CreatedAt     time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (ParentStudent) TableName() string { return "parent_students" }

// AcademicYear is a school-scoped academic year (e.g. 2026-27).
type AcademicYear struct {
	ID        string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID  string    `json:"schoolId" gorm:"column:school_id"`
	Name      string    `json:"name" gorm:"column:name"`
	StartDate time.Time `json:"startDate" gorm:"column:start_date"`
	EndDate   time.Time `json:"endDate" gorm:"column:end_date"`
	IsCurrent bool      `json:"isCurrent" gorm:"column:is_current"`
	CreatedAt time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

func (AcademicYear) TableName() string { return "academic_years" }

// Term is a term/semester within an academic year.
type Term struct {
	ID             string    `json:"id" gorm:"column:id;primaryKey"`
	AcademicYearID string    `json:"academicYearId" gorm:"column:academic_year_id"`
	Name           string    `json:"name" gorm:"column:name"`
	StartDate      time.Time `json:"startDate" gorm:"column:start_date"`
	EndDate        time.Time `json:"endDate" gorm:"column:end_date"`
	CreatedAt      time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (Term) TableName() string { return "terms" }

// Holiday is a non-working day for attendance calculations.
type Holiday struct {
	ID             string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID       string    `json:"schoolId" gorm:"column:school_id"`
	AcademicYearID *string   `json:"academicYearId,omitempty" gorm:"column:academic_year_id"`
	Date           time.Time `json:"date" gorm:"column:date"`
	Name           string    `json:"name" gorm:"column:name"`
	CreatedAt      time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (Holiday) TableName() string { return "holidays" }

// TimetableSlot is one period in a class weekly timetable.
type TimetableSlot struct {
	ID           string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID     string    `json:"schoolId" gorm:"column:school_id"`
	ClassID      string    `json:"classId" gorm:"column:class_id"`
	DayOfWeek    int       `json:"dayOfWeek" gorm:"column:day_of_week"`
	PeriodNumber int       `json:"periodNumber" gorm:"column:period_number"`
	SubjectID    string    `json:"subjectId" gorm:"column:subject_id"`
	TeacherID    *string   `json:"teacherId,omitempty" gorm:"column:teacher_id"`
	StartTime    string    `json:"startTime,omitempty" gorm:"column:start_time"`
	EndTime      string    `json:"endTime,omitempty" gorm:"column:end_time"`
	CreatedAt    time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (TimetableSlot) TableName() string { return "timetable_slots" }

// Homework is an assignment for a class/subject.
type Homework struct {
	ID          string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID    string    `json:"schoolId" gorm:"column:school_id"`
	ClassID     string    `json:"classId" gorm:"column:class_id"`
	SubjectID   string    `json:"subjectId" gorm:"column:subject_id"`
	Title       string    `json:"title" gorm:"column:title"`
	Description string    `json:"description,omitempty" gorm:"column:description"`
	DueDate     time.Time `json:"dueDate" gorm:"column:due_date"`
	CreatedBy   string    `json:"createdBy" gorm:"column:created_by"`
	CreatedAt   time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (Homework) TableName() string { return "homework" }

// LeaveStatus is the approval state of a leave request.
type LeaveStatus string

const (
	LeavePending  LeaveStatus = "PENDING"
	LeaveApproved LeaveStatus = "APPROVED"
	LeaveRejected LeaveStatus = "REJECTED"
)

// LeaveRequest is a student or teacher leave application.
type LeaveRequest struct {
	ID         string      `json:"id" gorm:"column:id;primaryKey"`
	SchoolID   string      `json:"schoolId" gorm:"column:school_id"`
	UserID     string      `json:"userId" gorm:"column:user_id"`
	UserType   string      `json:"userType" gorm:"column:user_type"`
	FromDate   time.Time   `json:"fromDate" gorm:"column:from_date"`
	ToDate     time.Time   `json:"toDate" gorm:"column:to_date"`
	Reason     string      `json:"reason,omitempty" gorm:"column:reason"`
	Status     LeaveStatus `json:"status" gorm:"column:status"`
	ReviewedBy *string     `json:"reviewedBy,omitempty" gorm:"column:reviewed_by"`
	CreatedAt  time.Time   `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt  time.Time   `json:"updatedAt" gorm:"column:updated_at"`
	// Filled on lists (not stored): who asked and who reviewed.
	UserName       string `json:"userName,omitempty" gorm:"-"`
	ReviewedByName string `json:"reviewedByName,omitempty" gorm:"-"`
}

func (LeaveRequest) TableName() string { return "leave_requests" }

// Announcement is a school or class notice.
type Announcement struct {
	ID          string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID    string    `json:"schoolId" gorm:"column:school_id"`
	Title       string    `json:"title" gorm:"column:title"`
	Body        string    `json:"body" gorm:"column:body"`
	ClassID     *string   `json:"classId,omitempty" gorm:"column:class_id"`
	GradeLevel  *int      `json:"gradeLevel,omitempty" gorm:"column:grade_level"` // a whole standard
	PublishedBy string    `json:"publishedBy" gorm:"column:published_by"`
	PublishedAt time.Time `json:"publishedAt" gorm:"column:published_at"`
	CreatedAt   time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (Announcement) TableName() string { return "announcements" }

// TeacherAttendanceStatus for staff attendance.
type TeacherAttendanceStatus string

const (
	TeacherPresent TeacherAttendanceStatus = "PRESENT"
	TeacherAbsent  TeacherAttendanceStatus = "ABSENT"
	TeacherLate    TeacherAttendanceStatus = "LATE"
	TeacherHalfDay TeacherAttendanceStatus = "HALF_DAY"
	TeacherOnLeave TeacherAttendanceStatus = "LEAVE"
)

// TeacherAttendance is daily staff attendance.
type TeacherAttendance struct {
	ID            string                  `json:"id" gorm:"column:id;primaryKey"`
	SchoolID      string                  `json:"schoolId" gorm:"column:school_id"`
	TeacherUserID string                  `json:"teacherUserId" gorm:"column:teacher_user_id;uniqueIndex:ux_teacher_attendance_teacher_date"`
	Date          time.Time               `json:"date" gorm:"column:date;uniqueIndex:ux_teacher_attendance_teacher_date"`
	Status        TeacherAttendanceStatus `json:"status" gorm:"column:status"`
	MarkedBy      *string                 `json:"markedBy,omitempty" gorm:"column:marked_by"`
	CreatedAt     time.Time               `json:"createdAt" gorm:"column:created_at"`
}

func (TeacherAttendance) TableName() string { return "teacher_attendance" }

// GradingBand is a configurable grade scale per school.
type GradingBand struct {
	ID            string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID      string    `json:"schoolId" gorm:"column:school_id"`
	MinPercentage float64   `json:"minPercentage" gorm:"column:min_percentage"`
	MaxPercentage float64   `json:"maxPercentage" gorm:"column:max_percentage"`
	Grade         string    `json:"grade" gorm:"column:grade"`
	SortOrder     int       `json:"sortOrder" gorm:"column:sort_order"`
	CreatedAt     time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (GradingBand) TableName() string { return "grading_bands" }

// ClassPromotion records end-of-year class transfers.
type ClassPromotion struct {
	ID                 string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID           string    `json:"schoolId" gorm:"column:school_id"`
	StudentUserID      string    `json:"studentUserId" gorm:"column:student_user_id"`
	FromClassID        *string   `json:"fromClassId,omitempty" gorm:"column:from_class_id"`
	ToClassID          *string   `json:"toClassId,omitempty" gorm:"column:to_class_id"`
	FromAcademicYearID *string   `json:"fromAcademicYearId,omitempty" gorm:"column:from_academic_year_id"`
	ToAcademicYearID   *string   `json:"toAcademicYearId,omitempty" gorm:"column:to_academic_year_id"`
	PromotedBy         *string   `json:"promotedBy,omitempty" gorm:"column:promoted_by"`
	PromotedAt         time.Time `json:"promotedAt" gorm:"column:promoted_at"`
}

func (ClassPromotion) TableName() string { return "class_promotions" }

// NotificationOutbox queues outbound messages (email/SMS/push).
type NotificationOutbox struct {
	ID          string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID    *string    `json:"schoolId,omitempty" gorm:"column:school_id"`
	Channel     string     `json:"channel" gorm:"column:channel"`
	Recipient   string     `json:"recipient" gorm:"column:recipient"`
	Subject     string     `json:"subject,omitempty" gorm:"column:subject"`
	Body        string     `json:"body,omitempty" gorm:"column:body"`
	PayloadJSON string     `json:"payloadJson,omitempty" gorm:"column:payload_json"`
	Status      string     `json:"status" gorm:"column:status"`
	Attempts    int        `json:"attempts" gorm:"column:attempts"`
	LastError   string     `json:"lastError,omitempty" gorm:"column:last_error"`
	NextAttempt *time.Time `json:"nextAttemptAt,omitempty" gorm:"column:next_attempt_at"`
	CreatedAt   time.Time  `json:"createdAt" gorm:"column:created_at"`
	SentAt      *time.Time `json:"sentAt,omitempty" gorm:"column:sent_at"`
	// RequestID is the correlation ID of the request that queued it, so a
	// delivery failure can be traced back to that request.
	RequestID string `json:"requestId,omitempty" gorm:"column:request_id"`
}

// Outbox statuses.
const (
	OutboxPending = "PENDING"
	OutboxSent    = "SENT"
	OutboxFailed  = "FAILED"
)

func (NotificationOutbox) TableName() string { return "notification_outbox" }

// FeeItem is a fee category defined by the school.
type FeeItem struct {
	ID             string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID       string    `json:"schoolId" gorm:"column:school_id"`
	AcademicYearID *string   `json:"academicYearId,omitempty" gorm:"column:academic_year_id"`
	Name           string    `json:"name" gorm:"column:name"`
	Amount         float64   `json:"amount" gorm:"column:amount"`
	CreatedAt      time.Time `json:"createdAt" gorm:"column:created_at"`
}

func (FeeItem) TableName() string { return "fee_items" }

// StudentFee is an assigned fee for a student.
type StudentFee struct {
	ID            string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID      string     `json:"schoolId" gorm:"column:school_id"`
	StudentUserID string     `json:"studentUserId" gorm:"column:student_user_id"`
	FeeItemID     string     `json:"feeItemId" gorm:"column:fee_item_id"`
	AmountDue     float64    `json:"amountDue" gorm:"column:amount_due"`
	AmountPaid    float64    `json:"amountPaid" gorm:"column:amount_paid"`
	Status        string     `json:"status" gorm:"column:status"`
	DueDate       *time.Time `json:"dueDate,omitempty" gorm:"column:due_date"`
	// FeePlanID and Period are set on instalments generated from a plan,
	// e.g. Period "2026-04" (monthly) or "Q1" (quarterly).
	FeePlanID        *string `json:"feePlanId,omitempty" gorm:"column:fee_plan_id"`
	Period           string  `json:"period,omitempty" gorm:"column:period"`
	ConcessionAmount float64 `json:"concessionAmount" gorm:"column:concession_amount"`
	LateFeeAmount    float64 `json:"lateFeeAmount" gorm:"column:late_fee_amount"`
	LateFeeWaived    bool    `json:"lateFeeWaived" gorm:"column:late_fee_waived"`
	WaivedReason     string  `json:"waivedReason,omitempty" gorm:"column:waived_reason"`
	WaivedBy         *string `json:"waivedBy,omitempty" gorm:"column:waived_by"`
	// Outstanding is AmountDue - ConcessionAmount + LateFeeAmount - AmountPaid.
	// It is computed, not stored.
	Outstanding float64   `json:"outstanding" gorm:"-"`
	CreatedAt   time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt   time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

func (StudentFee) TableName() string { return "student_fees" }

// ConsentRecord tracks parental consent for child data processing.
type ConsentRecord struct {
	ID            string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID      string    `json:"schoolId" gorm:"column:school_id"`
	StudentUserID string    `json:"studentUserId" gorm:"column:student_user_id"`
	ConsentType   string    `json:"consentType" gorm:"column:consent_type"`
	Granted       bool      `json:"granted" gorm:"column:granted"`
	GrantedBy     *string   `json:"grantedBy,omitempty" gorm:"column:granted_by"`
	RecordedAt    time.Time `json:"recordedAt" gorm:"column:recorded_at"`
	// How the consent was given: the notice version shown, OFFICE or
	// PARENT_ONLINE, and how the parent was verified (DPDP s.9, Rule 10).
	NoticeVersion *int   `json:"noticeVersion,omitempty" gorm:"column:notice_version"`
	Method        string `json:"method" gorm:"column:method;default:OFFICE"`
	Verification  string `json:"verification,omitempty" gorm:"column:verification"`
}

func (ConsentRecord) TableName() string { return "consent_records" }

// DataRetentionPolicy per-school retention windows.
type DataRetentionPolicy struct {
	SchoolID         string    `json:"schoolId" gorm:"column:school_id;primaryKey"`
	AttendanceYears  int       `json:"attendanceYears" gorm:"column:attendance_years"`
	ExamResultsYears int       `json:"examResultsYears" gorm:"column:exam_results_years"`
	AuditLogYears    int       `json:"auditLogYears" gorm:"column:audit_log_years"`
	UpdatedAt        time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

func (DataRetentionPolicy) TableName() string { return "data_retention_policies" }

// ParentAccessBlock bars a parent from a child, e.g. under a court order.
// Active while LiftedAt is nil.
type ParentAccessBlock struct {
	ID             string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID       string     `json:"schoolId" gorm:"column:school_id"`
	ParentUserID   string     `json:"parentUserId" gorm:"column:parent_user_id"`
	StudentUserID  string     `json:"studentUserId" gorm:"column:student_user_id"`
	Reason         string     `json:"reason" gorm:"column:reason"`
	OrderReference string     `json:"orderReference,omitempty" gorm:"column:order_reference"`
	BlockedBy      *string    `json:"blockedBy,omitempty" gorm:"column:blocked_by"`
	CreatedAt      time.Time  `json:"createdAt" gorm:"column:created_at"`
	LiftedAt       *time.Time `json:"liftedAt,omitempty" gorm:"column:lifted_at"`
	LiftedBy       *string    `json:"liftedBy,omitempty" gorm:"column:lifted_by"`
	LiftReason     string     `json:"liftReason,omitempty" gorm:"column:lift_reason"`
}

func (ParentAccessBlock) TableName() string { return "parent_access_blocks" }
