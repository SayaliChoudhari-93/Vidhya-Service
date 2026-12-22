package model

import "time"

// FeeNotice records that a fee reminder of one kind went out for one
// instalment, so a family is never reminded twice.
type FeeNotice struct {
	StudentFeeID string    `gorm:"column:student_fee_id;primaryKey"`
	Kind         string    `gorm:"column:kind;primaryKey"`
	SentAt       time.Time `gorm:"column:sent_at"`
}

// TableName pins the GORM table name.
func (FeeNotice) TableName() string { return "fee_notices" }

// In-app notification kinds of notices to families.
const (
	NotifyAbsentStreak       = "ATTENDANCE_ABSENT_STREAK"
	NotifyFeePaid            = "FEE_PAYMENT_RECEIVED"
	NotifyFeeReversed        = "FEE_PAYMENT_REVERSED"
	NotifyFeeDueSoon         = "FEE_DUE_SOON"
	NotifyFeeOverdue         = "FEE_OVERDUE"
	NotifyHoliday            = "SCHOOL_HOLIDAY"
	NotifyHolidayChanged     = "SCHOOL_HOLIDAY_CHANGED"
	NotifyHolidayCancelled   = "SCHOOL_HOLIDAY_CANCELLED"
	NotifyAnnouncement       = "ANNOUNCEMENT"
	NotifyFamilyConcern      = "FAMILY_CONCERN"
	NotifyFamilyConcernReply = "FAMILY_CONCERN_REPLY"
)

// FamilyConcern topics and statuses.
const (
	FamilyConcernOpen   = "OPEN"
	FamilyConcernClosed = "CLOSED"
)

// FamilyConcernTopics are the topics a family concern can have.
var FamilyConcernTopics = []string{"ACADEMIC", "BEHAVIOUR", "HEALTH", "WELLBEING", "ATTENDANCE", "OTHER"}

// FamilyConcern is a thread about one child between the child's parents
// and the school, opened by either side.
type FamilyConcern struct {
	ID            string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID      string     `json:"schoolId" gorm:"column:school_id"`
	StudentUserID string     `json:"studentUserId" gorm:"column:student_user_id"`
	RaisedBy      *string    `json:"raisedBy,omitempty" gorm:"column:raised_by"`
	RaisedByRole  Role       `json:"raisedByRole" gorm:"column:raised_by_role"`
	Topic         string     `json:"topic" gorm:"column:topic"`
	Subject       string     `json:"subject" gorm:"column:subject"`
	Status        string     `json:"status" gorm:"column:status"`
	CreatedAt     time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt     time.Time  `json:"updatedAt" gorm:"column:updated_at"`
	ClosedAt      *time.Time `json:"closedAt,omitempty" gorm:"column:closed_at"`
	ClosedBy      *string    `json:"closedBy,omitempty" gorm:"column:closed_by"`
}

// TableName pins the GORM table name.
func (FamilyConcern) TableName() string { return "family_concerns" }

// FamilyConcernMessage is one message in a family concern. The body is
// encrypted at rest.
type FamilyConcernMessage struct {
	ID         string    `json:"id" gorm:"column:id;primaryKey"`
	ConcernID  string    `json:"concernId" gorm:"column:concern_id"`
	SchoolID   string    `json:"-" gorm:"column:school_id"`
	AuthorID   *string   `json:"authorId,omitempty" gorm:"column:author_id"`
	AuthorRole Role      `json:"authorRole" gorm:"column:author_role"`
	BodyEnc    string    `json:"-" gorm:"column:body_enc"`
	Body       string    `json:"body" gorm:"-"`
	CreatedAt  time.Time `json:"createdAt" gorm:"column:created_at"`
}

// TableName pins the GORM table name.
func (FamilyConcernMessage) TableName() string { return "family_concern_messages" }
