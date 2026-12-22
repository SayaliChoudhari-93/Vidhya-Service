package model

import "time"

// Parent-teacher meetings (PTM).
//
// Why this exists: schools hold PTMs every term. Before this module the
// office phoned or messaged every family by hand, nobody knew who would
// come, and parents had no record of what was discussed. Now a teacher
// schedules the meeting with an agenda, every invited family gets an email
// and an in-app notification, parents accept or decline from the app, and
// after the meeting the teacher records attendance and a summary the family
// can read. Schema: sql/changelogs/030-parent-teacher-meetings.sql.

// Meeting modes.
const (
	MeetingInPerson = "IN_PERSON"
	MeetingOnline   = "ONLINE"
	MeetingPhone    = "PHONE"
)

// Meeting statuses.
const (
	MeetingScheduled = "SCHEDULED"
	MeetingCancelled = "CANCELLED"
	MeetingCompleted = "COMPLETED"
)

// Invite responses.
const (
	InvitePending  = "PENDING"
	InviteAccepted = "ACCEPTED"
	InviteDeclined = "DECLINED"
)

// Meeting is one parent-teacher meeting for a division (class + section).
// A meeting with one family is a meeting whose invite list has one student.
type Meeting struct {
	ID           string    `json:"id" gorm:"column:id;primaryKey"`
	SchoolID     string    `json:"schoolId" gorm:"column:school_id"`
	ClassID      string    `json:"classId" gorm:"column:class_id"`
	Title        string    `json:"title" gorm:"column:title"`
	AgendaJSON   string    `json:"-" gorm:"column:agenda_json"`
	Mode         string    `json:"mode" gorm:"column:mode"`
	Location     string    `json:"location" gorm:"column:location"`
	StartsAt     time.Time `json:"startsAt" gorm:"column:starts_at"`
	EndsAt       time.Time `json:"endsAt" gorm:"column:ends_at"`
	SlotMinutes  int       `json:"slotMinutes" gorm:"column:slot_minutes"`
	Status       string    `json:"status" gorm:"column:status"`
	CancelReason string    `json:"cancelReason,omitempty" gorm:"column:cancel_reason"`
	OrganizerID  *string   `json:"organizerId,omitempty" gorm:"column:organizer_id"`
	CreatedAt    time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt    time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the GORM table name.
func (Meeting) TableName() string { return "meetings" }

// MeetingInvite is one invited student (and so their parents) with their
// time slot, the family's answer and, afterwards, attendance and summary.
type MeetingInvite struct {
	MeetingID     string     `json:"meetingId" gorm:"column:meeting_id;primaryKey"`
	SchoolID      string     `json:"schoolId" gorm:"column:school_id"`
	StudentUserID string     `json:"studentId" gorm:"column:student_user_id;primaryKey"`
	SlotStart     *time.Time `json:"slotStart,omitempty" gorm:"column:slot_start"`
	SlotEnd       *time.Time `json:"slotEnd,omitempty" gorm:"column:slot_end"`
	Response      string     `json:"response" gorm:"column:response"`
	RespondedBy   *string    `json:"respondedBy,omitempty" gorm:"column:responded_by"`
	RespondedAt   *time.Time `json:"respondedAt,omitempty" gorm:"column:responded_at"`
	ParentNote    string     `json:"parentNote,omitempty" gorm:"column:parent_note"`
	Attended      *bool      `json:"attended,omitempty" gorm:"column:attended"`
	Summary       string     `json:"summary,omitempty" gorm:"column:summary"`
}

// TableName pins the GORM table name.
func (MeetingInvite) TableName() string { return "meeting_invites" }

// Kinds of in-app notification.
const (
	NotifyMeetingInvite    = "MEETING_INVITE"
	NotifyMeetingUpdated   = "MEETING_UPDATED"
	NotifyMeetingCancelled = "MEETING_CANCELLED"
	NotifyMeetingSummary   = "MEETING_SUMMARY"
	// NotifyAbsent tells a parent their child was marked absent for the day.
	NotifyAbsent = "ATTENDANCE_ABSENT"
	// NotifyAbsenceCorrected tells them an earlier "absent" was a mistake.
	NotifyAbsenceCorrected = "ATTENDANCE_CORRECTED"
)

// UserNotification is one entry of a person's in-app inbox (the
// "notifications page"). Emails go through NotificationOutbox; this is
// what the app lists, with read/unread state.
type UserNotification struct {
	ID        string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID  string     `json:"schoolId" gorm:"column:school_id"`
	UserID    string     `json:"-" gorm:"column:user_id"`
	Kind      string     `json:"kind" gorm:"column:kind"`
	Title     string     `json:"title" gorm:"column:title"`
	Body      string     `json:"body" gorm:"column:body"`
	LinkType  string     `json:"linkType,omitempty" gorm:"column:link_type"`
	LinkID    string     `json:"linkId,omitempty" gorm:"column:link_id"`
	CreatedAt time.Time  `json:"createdAt" gorm:"column:created_at"`
	ReadAt    *time.Time `json:"readAt,omitempty" gorm:"column:read_at"`
}

// TableName pins the GORM table name.
func (UserNotification) TableName() string { return "user_notifications" }
