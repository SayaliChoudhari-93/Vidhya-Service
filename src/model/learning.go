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
	// CoursePremium belongs to one standard and plays only after the class
	// teacher or the principal approves the student's enrolment.
	CoursePremium = "PREMIUM"
)

// CourseKinds lists every kind.
var CourseKinds = []string{CourseGeneral, CourseSyllabus, CoursePremium}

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
	ID          string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID    *string   `json:"-" gorm:"column:school_id"`
	Kind        string    `json:"kind" gorm:"column:kind"`
	GradeLevel  *int      `json:"gradeLevel,omitempty" gorm:"column:grade_level"`
	SubjectID   *string   `json:"subjectId,omitempty" gorm:"column:subject_id"`
	Title       string    `json:"title" gorm:"column:title"`
	Description string    `json:"description" gorm:"column:description"`
	Status      string    `json:"status" gorm:"column:status"`
	CreatedBy   string    `json:"createdBy" gorm:"column:created_by"`
	CreatedAt   time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt   time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the table.
func (LearningCourse) TableName() string { return "learning_courses" }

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
	CreatedAt time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the table.
func (LearningEnrolment) TableName() string { return "learning_enrolments" }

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
