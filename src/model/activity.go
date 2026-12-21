package model

import "time"

// Co-curricular activities: cultural programmes, sports, debates, speech,
// quizzes, science exhibitions and the like. An activity is announced to
// the whole school, to some standards or to some divisions; students
// register themselves (or a parent registers them); teachers or STAFF are
// put in charge; after the event the in-charges record the winners.

// Activity categories.
const (
	ActivityCultural          = "CULTURAL"
	ActivitySports            = "SPORTS"
	ActivityDebate            = "DEBATE"
	ActivityElocution         = "ELOCUTION" // speech, recitation, storytelling
	ActivityQuiz              = "QUIZ"
	ActivityScienceExhibition = "SCIENCE_EXHIBITION"
	ActivityScienceResearch   = "SCIENCE_RESEARCH"
	ActivityArt               = "ART"
	ActivityMusic             = "MUSIC"
	ActivityDance             = "DANCE"
	ActivityDrama             = "DRAMA"
	ActivityLiterary          = "LITERARY" // essay, poetry, creative writing
	ActivityClub              = "CLUB"     // eco club, robotics club, ...
	ActivityCommunityService  = "COMMUNITY_SERVICE"
	ActivityFieldTrip         = "FIELD_TRIP"
	ActivityOther             = "OTHER"
)

// ActivityCategories lists every category, in display order.
var ActivityCategories = []string{
	ActivityCultural, ActivitySports, ActivityDebate, ActivityElocution, ActivityQuiz,
	ActivityScienceExhibition, ActivityScienceResearch, ActivityArt, ActivityMusic, ActivityDance,
	ActivityDrama, ActivityLiterary, ActivityClub, ActivityCommunityService, ActivityFieldTrip, ActivityOther,
}

// Activity statuses. DRAFT is seen only by ADMIN, PRINCIPAL and the
// in-charges; PUBLISHED is announced and open for registration within its
// window; COMPLETED has its results published; CANCELLED stays visible so
// registered students learn of it.
const (
	ActivityDraft     = "DRAFT"
	ActivityPublished = "PUBLISHED"
	ActivityCompleted = "COMPLETED"
	ActivityCancelled = "CANCELLED"
)

// Activity is one co-curricular event or programme.
type Activity struct {
	ID          string `json:"id" gorm:"column:id;primaryKey"`
	SchoolID    string `json:"schoolId" gorm:"column:school_id"`
	Title       string `json:"title" gorm:"column:title"`
	Category    string `json:"category" gorm:"column:category"`
	Description string `json:"description,omitempty" gorm:"column:description"`
	Venue       string `json:"venue,omitempty" gorm:"column:venue"`
	// StartDate and EndDate are the days the activity is held.
	StartDate time.Time `json:"startDate" gorm:"column:start_date"`
	EndDate   time.Time `json:"endDate" gorm:"column:end_date"`
	// Registration is open from RegistrationOpens to RegistrationCloses
	// (inclusive) once the activity is published.
	RegistrationOpens  time.Time `json:"registrationOpens" gorm:"column:registration_opens"`
	RegistrationCloses time.Time `json:"registrationCloses" gorm:"column:registration_closes"`
	// Capacity limits registrations; 0 means no limit.
	Capacity int `json:"capacity" gorm:"column:capacity"`
	// RegistrationQuestion, when set, is asked of every student who
	// registers ("Which event: 100 m, 200 m or relay?", "Topic of your
	// project"); the answer is kept on the registration.
	RegistrationQuestion string     `json:"registrationQuestion,omitempty" gorm:"column:registration_question"`
	Status               string     `json:"status" gorm:"column:status"`
	PublishedAt          *time.Time `json:"publishedAt,omitempty" gorm:"column:published_at"`
	CompletedAt          *time.Time `json:"completedAt,omitempty" gorm:"column:completed_at"`
	CancelReason         string     `json:"cancelReason,omitempty" gorm:"column:cancel_reason"`
	CreatedBy            *string    `json:"createdBy,omitempty" gorm:"column:created_by"`
	CreatedAt            time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt            time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the GORM table name explicitly.
func (Activity) TableName() string { return "activities" }

// ActivityAudience names who an activity is for: one division (ClassID) or
// every division of a standard (GradeLevel). An activity with no audience
// rows is for the whole school.
type ActivityAudience struct {
	ID         string  `json:"-" gorm:"column:id;primaryKey"`
	ActivityID string  `json:"-" gorm:"column:activity_id"`
	SchoolID   string  `json:"-" gorm:"column:school_id"`
	ClassID    *string `json:"classId,omitempty" gorm:"column:class_id"`
	GradeLevel *int    `json:"gradeLevel,omitempty" gorm:"column:grade_level"`
}

// TableName pins the GORM table name explicitly.
func (ActivityAudience) TableName() string { return "activity_audiences" }

// ActivityInCharge is a teacher, STAFF user or principal responsible for an
// activity. In-charges see its registrations and record its results.
type ActivityInCharge struct {
	ActivityID string    `json:"-" gorm:"column:activity_id;primaryKey"`
	UserID     string    `json:"userId" gorm:"column:user_id;primaryKey"`
	SchoolID   string    `json:"-" gorm:"column:school_id"`
	Duty       string    `json:"duty,omitempty" gorm:"column:duty"` // "coordinator", "judge", ...
	AssignedBy *string   `json:"assignedBy,omitempty" gorm:"column:assigned_by"`
	CreatedAt  time.Time `json:"createdAt" gorm:"column:created_at"`
}

// TableName pins the GORM table name explicitly.
func (ActivityInCharge) TableName() string { return "activity_in_charges" }

// Registration statuses.
const (
	RegistrationRegistered = "REGISTERED"
	RegistrationWithdrawn  = "WITHDRAWN"
)

// Result positions, in order.
const (
	PositionWinner         = "WINNER"
	PositionFirstRunnerUp  = "FIRST_RUNNER_UP"
	PositionSecondRunnerUp = "SECOND_RUNNER_UP"
	PositionSpecialMention = "SPECIAL_MENTION"
	PositionParticipated   = "PARTICIPATED"
)

// ResultPositions lists the positions in rank order.
var ResultPositions = []string{PositionWinner, PositionFirstRunnerUp, PositionSecondRunnerUp, PositionSpecialMention, PositionParticipated}

// ActivityRegistration is one student's enrolment in an activity, and
// after the event their result.
type ActivityRegistration struct {
	ID            string `json:"id" gorm:"column:id;primaryKey"`
	ActivityID    string `json:"activityId" gorm:"column:activity_id"`
	SchoolID      string `json:"schoolId" gorm:"column:school_id"`
	StudentUserID string `json:"studentUserId" gorm:"column:student_user_id"`
	// ClassID is the student's division when they registered, so counts by
	// division stay right after promotion.
	ClassID      *string    `json:"classId,omitempty" gorm:"column:class_id"`
	Status       string     `json:"status" gorm:"column:status"`
	Response     string     `json:"response,omitempty" gorm:"column:response"` // answer to the registration question
	RegisteredBy string     `json:"registeredBy" gorm:"column:registered_by"`
	WithdrawnAt  *time.Time `json:"withdrawnAt,omitempty" gorm:"column:withdrawn_at"`
	Attended     *bool      `json:"attended,omitempty" gorm:"column:attended"`
	Position     string     `json:"position,omitempty" gorm:"column:position"`
	Award        string     `json:"award,omitempty" gorm:"column:award"` // "Gold medal", "Best speaker"
	Remarks      string     `json:"remarks,omitempty" gorm:"column:remarks"`
	CreatedAt    time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt    time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the GORM table name explicitly.
func (ActivityRegistration) TableName() string { return "activity_registrations" }
