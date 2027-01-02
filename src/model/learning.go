package model

import "time"

// Learning: each standard's syllabus, courses of videos, premium enrolment
// and progress. Who sees what is in services/learning and
// docs/product/learning.md.

// Course kinds.
const (
	// CourseGeneral is for every student of the school, or of every school
	// when the platform admin made it (SchoolID nil): first aid, fire safety.
	CourseGeneral = "GENERAL"
	// CourseSyllabus follows one standard's syllabus; its students watch
	// without enrolling.
	CourseSyllabus = "SYLLABUS"
	// CoursePremium is the platform's (SchoolID nil): every student of a
	// school whose Premium package is active watches it free; the school
	// pays the company for the package.
	CoursePremium = "PREMIUM"
	// CoursePremiumPro is the platform's: a student enrols, pays the
	// company and the platform admin approves. The school's staff never
	// see these courses or who took them.
	CoursePremiumPro = "PREMIUM_PRO"
)

// CourseKinds lists every kind.
var CourseKinds = []string{CourseGeneral, CourseSyllabus, CoursePremium, CoursePremiumPro}

// SchoolCourseKinds are the kinds a school makes for itself (free).
var SchoolCourseKinds = []string{CourseGeneral, CourseSyllabus}

// Course statuses: students see only PUBLISHED.
const (
	CourseDraft     = "DRAFT"
	CoursePublished = "PUBLISHED"
	CourseArchived  = "ARCHIVED"
)

// Video sources and statuses.
const (
	VideoUpload  = "UPLOAD"
	VideoYouTube = "YOUTUBE"

	VideoPending = "PENDING" // the file is not uploaded yet
	VideoReady   = "READY"
)

// Enrolment statuses of a premium course.
const (
	EnrolmentRequested = "REQUESTED"
	EnrolmentApproved  = "APPROVED"
	EnrolmentRejected  = "REJECTED"
	EnrolmentRevoked   = "REVOKED"
)

// In-app notification kinds of learning.
const (
	NotifyEnrolmentRequested = "ENROLMENT_REQUESTED"
	NotifyEnrolmentDecided   = "ENROLMENT_DECIDED"
)

// Syllabus is one standard's syllabus for an academic year.
type Syllabus struct {
	ID           string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID     string    `json:"-" gorm:"column:school_id"`
	GradeLevel   int       `json:"gradeLevel" gorm:"column:grade_level"`
	AcademicYear string    `json:"academicYear" gorm:"column:academic_year"`
	SubjectID    *string   `json:"subjectId,omitempty" gorm:"column:subject_id"`
	Title        string    `json:"title" gorm:"column:title"`
	Content      string    `json:"content" gorm:"column:content"`
	FileKey      *string   `json:"-" gorm:"column:file_key"`
	FileName     *string   `json:"fileName,omitempty" gorm:"column:file_name"`
	FileSize     *int64    `json:"fileSize,omitempty" gorm:"column:file_size"`
	CreatedBy    string    `json:"createdBy" gorm:"column:created_by"`
	UpdatedBy    *string   `json:"updatedBy,omitempty" gorm:"column:updated_by"`
	CreatedAt    time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt    time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the table.
func (Syllabus) TableName() string { return "syllabi" }

// LearningCourse is a titled set of videos in order.
type LearningCourse struct {
	ID       string  `json:"id" gorm:"column:id;primaryKey"`
	SchoolID *string `json:"-" gorm:"column:school_id"`
	Kind     string  `json:"kind" gorm:"column:kind"`
	// GradeLevel is the lowest of the course's standards (GradeTags); it
	// decides who sees it: that standard and every higher one.
	GradeLevel *int `json:"gradeLevel,omitempty" gorm:"column:grade_level"`
	// GradeTags lists the course's standards as ",5,6,7,"; nil: every
	// standard.
	GradeTags *string `json:"-" gorm:"column:grade_tags"`
	SubjectID *string `json:"subjectId,omitempty" gorm:"column:subject_id"`
	// PlatformSubject is a platform course's subject name (a school's
	// course has SubjectID instead).
	PlatformSubject *string `json:"-" gorm:"column:subject_name"`
	Title           string  `json:"title" gorm:"column:title"`
	Description     string  `json:"description" gorm:"column:description"`
	Status          string  `json:"status" gorm:"column:status"`
	// PricePaise is a premium course's fee in paise (₹10 = 1000). Free
	// courses are 0.
	PricePaise int       `json:"pricePaise" gorm:"column:price_paise;not null;default:0"`
	CreatedBy  string    `json:"createdBy" gorm:"column:created_by"`
	CreatedAt  time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt  time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the table.
func (LearningCourse) TableName() string { return "learning_courses" }

// Premium Pro enrolment statuses: the student enrols (AWAITING_PAYMENT),
// pays the company and gives the reference (PAYMENT_SUBMITTED), and the
// platform admin approves (APPROVED) or refuses (REJECTED); an approval
// can be withdrawn (REVOKED).
const (
	ProAwaitingPayment  = "AWAITING_PAYMENT"
	ProPaymentSubmitted = "PAYMENT_SUBMITTED"
	ProApproved         = "APPROVED"
	ProRejected         = "REJECTED"
	ProRevoked          = "REVOKED"
)

// ProEnrolment is a student's Premium Pro enrolment. No school route
// reads this table.
type ProEnrolment struct {
	ID                 string     `json:"id" gorm:"column:id;primaryKey"`
	CourseID           string     `json:"courseId" gorm:"column:course_id;uniqueIndex:uq_pro_enrolment"`
	StudentID          string     `json:"studentId" gorm:"column:student_id;uniqueIndex:uq_pro_enrolment"`
	SchoolID           string     `json:"schoolId" gorm:"column:school_id"`
	Status             string     `json:"status" gorm:"column:status"`
	Note               string     `json:"note" gorm:"column:note"`
	AmountPaise        int        `json:"amountPaise" gorm:"column:amount_paise"`
	PaymentMode        *string    `json:"paymentMode,omitempty" gorm:"column:payment_mode"`
	PaymentRef         *string    `json:"paymentRef,omitempty" gorm:"column:payment_ref;uniqueIndex:uq_pro_payment_ref"`
	PaymentSubmittedAt *time.Time `json:"paymentSubmittedAt,omitempty" gorm:"column:payment_submitted_at"`
	PaymentSubmittedBy *string    `json:"paymentSubmittedBy,omitempty" gorm:"column:payment_submitted_by"`
	DecidedBy          *string    `json:"decidedBy,omitempty" gorm:"column:decided_by"`
	DecidedAt          *time.Time `json:"decidedAt,omitempty" gorm:"column:decided_at"`
	Reason             string     `json:"reason" gorm:"column:reason"`
	CreatedAt          time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt          time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the table.
func (ProEnrolment) TableName() string { return "learning_pro_enrolments" }

// PremiumPackage is a school's Premium package: its students watch PREMIUM
// courses up to and including Until (a day in India).
type PremiumPackage struct {
	SchoolID  string     `json:"schoolId" gorm:"column:school_id;primaryKey"`
	Until     *time.Time `json:"until,omitempty" gorm:"column:premium_until"`
	Note      string     `json:"note" gorm:"column:note"`
	UpdatedBy *string    `json:"updatedBy,omitempty" gorm:"column:updated_by"`
	UpdatedAt time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the table.
func (PremiumPackage) TableName() string { return "school_premium_packages" }

// ActiveOn reports whether the package covers the day today (YYYY-MM-DD
// at midnight UTC, as daily.Today gives it).
func (p *PremiumPackage) ActiveOn(today time.Time) bool {
	return p != nil && p.Until != nil && !p.Until.Before(today)
}

// Statuses of a Premium package order.
const (
	OrderAwaitingPayment  = "AWAITING_PAYMENT"
	OrderPaymentSubmitted = "PAYMENT_SUBMITTED"
	OrderApproved         = "APPROVED"
	OrderRejected         = "REJECTED"
	OrderCancelled        = "CANCELLED"
)

// PackageOrder is a school's order for the Premium package: the principal
// orders 1 to 3 years at the school's price (fixed at ordering),
// pays the company and gives the reference; the platform admin approves,
// which extends the school's package to EndsOn.
type PackageOrder struct {
	ID                 string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID           string     `json:"schoolId" gorm:"column:school_id"`
	Years              int        `json:"years" gorm:"column:years"`
	AmountPaise        int        `json:"amountPaise" gorm:"column:amount_paise"`
	ListPricePaise     int        `json:"listPricePaise" gorm:"column:list_price_paise"`
	Status             string     `json:"status" gorm:"column:status"`
	Note               string     `json:"note" gorm:"column:note"`
	OrderedBy          *string    `json:"orderedBy,omitempty" gorm:"column:ordered_by"`
	PaymentMode        *string    `json:"paymentMode,omitempty" gorm:"column:payment_mode"`
	PaymentRef         *string    `json:"paymentRef,omitempty" gorm:"column:payment_ref;uniqueIndex:uq_package_order_ref"`
	PaymentSubmittedAt *time.Time `json:"paymentSubmittedAt,omitempty" gorm:"column:payment_submitted_at"`
	PaymentSubmittedBy *string    `json:"paymentSubmittedBy,omitempty" gorm:"column:payment_submitted_by"`
	DecidedBy          *string    `json:"decidedBy,omitempty" gorm:"column:decided_by"`
	DecidedAt          *time.Time `json:"decidedAt,omitempty" gorm:"column:decided_at"`
	Reason             string     `json:"reason" gorm:"column:reason"`
	StartsOn           *time.Time `json:"-" gorm:"column:starts_on"`
	EndsOn             *time.Time `json:"-" gorm:"column:ends_on"`
	CreatedAt          time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt          time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the table.
func (PackageOrder) TableName() string { return "premium_package_orders" }

// Open reports whether the order still waits for payment or approval.
func (o *PackageOrder) Open() bool {
	return o.Status == OrderAwaitingPayment || o.Status == OrderPaymentSubmitted
}

// PackagePriceList is the platform's price list of the Premium package
// (one row, id "platform"), in paise for 1, 2 and 3 years.
type PackagePriceList struct {
	ID        string    `gorm:"column:id;primaryKey"`
	Price1Y   int       `gorm:"column:price_1y_paise"`
	Price2Y   int       `gorm:"column:price_2y_paise"`
	Price3Y   int       `gorm:"column:price_3y_paise"`
	UpdatedBy *string   `gorm:"column:updated_by"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

// TableName pins the table.
func (PackagePriceList) TableName() string { return "premium_package_price_list" }

// DefaultPackagePrices is the price list before the admin changes it:
// Rs. 20,000, 40,000 and 50,000 for 1, 2 and 3 years.
var DefaultPackagePrices = [3]int{2000000, 4000000, 5000000}

// SchoolPackagePrice is a school's own prices (a concession), set by the
// platform admin. A nil price: the price list's.
type SchoolPackagePrice struct {
	SchoolID  string    `gorm:"column:school_id;primaryKey"`
	Price1Y   *int      `gorm:"column:price_1y_paise"`
	Price2Y   *int      `gorm:"column:price_2y_paise"`
	Price3Y   *int      `gorm:"column:price_3y_paise"`
	Reason    string    `gorm:"column:reason"`
	UpdatedBy *string   `gorm:"column:updated_by"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

// TableName pins the table.
func (SchoolPackagePrice) TableName() string { return "school_package_prices" }

// Payment modes of a premium course fee.
var LearningPaymentModes = []string{"CASH", "UPI", "CARD", "CHEQUE", "BANK_TRANSFER", "ONLINE", "DEMO"}

// LearningVideo is one lesson of a course.
type LearningVideo struct {
	ID              string    `json:"id" gorm:"column:id;primaryKey"`
	CourseID        string    `json:"courseId" gorm:"column:course_id"`
	Title           string    `json:"title" gorm:"column:title"`
	Description     string    `json:"description" gorm:"column:description"`
	Position        int       `json:"position" gorm:"column:position"`
	Source          string    `json:"source" gorm:"column:source"`
	Status          string    `json:"status" gorm:"column:status"`
	StorageKey      *string   `json:"-" gorm:"column:storage_key"`
	MimeType        *string   `json:"mimeType,omitempty" gorm:"column:mime_type"`
	SizeBytes       *int64    `json:"sizeBytes,omitempty" gorm:"column:size_bytes"`
	DurationSeconds *int      `json:"durationSeconds,omitempty" gorm:"column:duration_seconds"`
	YouTubeID       *string   `json:"-" gorm:"column:youtube_id"`
	CreatedBy       string    `json:"createdBy" gorm:"column:created_by"`
	CreatedAt       time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt       time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the table.
func (LearningVideo) TableName() string { return "learning_videos" }

// LearningEnrolment is a student's request for a premium course.
type LearningEnrolment struct {
	ID        string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID  string     `json:"-" gorm:"column:school_id"`
	CourseID  string     `json:"courseId" gorm:"column:course_id"`
	StudentID string     `json:"studentId" gorm:"column:student_id"`
	Status    string     `json:"status" gorm:"column:status"`
	Note      string     `json:"note" gorm:"column:note"`
	DecidedBy *string    `json:"decidedBy,omitempty" gorm:"column:decided_by"`
	DecidedAt *time.Time `json:"decidedAt,omitempty" gorm:"column:decided_at"`
	Reason    string     `json:"reason" gorm:"column:reason"`
	// AmountPaise is the fee fixed when the enrolment was approved; the
	// course plays once PaidAt is set (or the amount is 0).
	AmountPaise    int        `json:"amountPaise" gorm:"column:amount_paise;not null;default:0"`
	PaidAt         *time.Time `json:"paidAt,omitempty" gorm:"column:paid_at"`
	PaymentMode    *string    `json:"paymentMode,omitempty" gorm:"column:payment_mode"`
	PaymentRef     *string    `json:"paymentRef,omitempty" gorm:"column:payment_ref"`
	ReceiptNo      *string    `json:"receiptNo,omitempty" gorm:"column:receipt_no"`
	PaidRecordedBy *string    `json:"paidRecordedBy,omitempty" gorm:"column:paid_recorded_by"`
	CreatedAt      time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt      time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the table.
func (LearningEnrolment) TableName() string { return "learning_enrolments" }

// Paid reports whether nothing is left to pay.
func (e *LearningEnrolment) Paid() bool { return e.AmountPaise == 0 || e.PaidAt != nil }

// LearningCertificate is issued when a student finishes every lesson of a
// course. Names are copied at the time, so later edits do not change it.
type LearningCertificate struct {
	ID          string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID    string    `json:"-" gorm:"column:school_id"`
	CourseID    string    `json:"courseId" gorm:"column:course_id"`
	StudentID   string    `json:"studentId" gorm:"column:student_id"`
	Serial      string    `json:"serial" gorm:"column:serial"`
	StudentName string    `json:"studentName" gorm:"column:student_name"`
	CourseTitle string    `json:"courseTitle" gorm:"column:course_title"`
	CourseKind  string    `json:"courseKind" gorm:"column:course_kind"`
	GradeLevel  *int      `json:"gradeLevel,omitempty" gorm:"column:grade_level"`
	Lessons     int       `json:"lessons" gorm:"column:lessons"`
	CompletedAt time.Time `json:"completedAt" gorm:"column:completed_at"`
	CreatedAt   time.Time `json:"createdAt" gorm:"column:created_at"`
}

// TableName pins the table.
func (LearningCertificate) TableName() string { return "learning_certificates" }

// LearningProgress is how far a student has watched one video.
type LearningProgress struct {
	VideoID         string     `json:"videoId" gorm:"column:video_id;primaryKey"`
	StudentID       string     `json:"studentId" gorm:"column:student_id;primaryKey"`
	SchoolID        string     `json:"-" gorm:"column:school_id"`
	PositionSeconds int        `json:"positionSeconds" gorm:"column:position_seconds"`
	CompletedAt     *time.Time `json:"completedAt,omitempty" gorm:"column:completed_at"`
	UpdatedAt       time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the table.
func (LearningProgress) TableName() string { return "learning_progress" }
