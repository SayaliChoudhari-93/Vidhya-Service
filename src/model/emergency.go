package model

import "time"

// Emergency button: a student or anyone working at the school raises an
// alarm (an accident, an injury, a fire, a threat). The principals, the
// student's class teacher and the people the caller picks are told at once,
// in the app and by email. See services/emergency for who sees what.

// Emergency kinds.
const (
	EmergencyAccident = "ACCIDENT"
	EmergencyMedical  = "MEDICAL"
	EmergencyFire     = "FIRE"
	EmergencySafety   = "SAFETY" // a threat, a fight, an intruder
	EmergencyOther    = "OTHER"
)

// EmergencyKinds lists every kind.
var EmergencyKinds = []string{EmergencyAccident, EmergencyMedical, EmergencyFire, EmergencySafety, EmergencyOther}

// Emergency statuses: OPEN until someone answers, then ACKNOWLEDGED, then
// CLOSED by the person who raised it or the principal.
const (
	EmergencyOpen         = "OPEN"
	EmergencyAcknowledged = "ACKNOWLEDGED"
	EmergencyClosed       = "CLOSED"
)

// Why a person was alerted.
const (
	EmergencyReasonPrincipal    = "PRINCIPAL"
	EmergencyReasonClassTeacher = "CLASS_TEACHER"
	EmergencyReasonChosen       = "CHOSEN"
)

// NotifyEmergency is the in-app notification kind of an alert.
const NotifyEmergency = "EMERGENCY"

// Emergency is one alarm.
type Emergency struct {
	ID         string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID   string     `json:"schoolId" gorm:"column:school_id"`
	RaisedBy   string     `json:"raisedBy" gorm:"column:raised_by"`
	RaisedRole Role       `json:"raisedRole" gorm:"column:raised_role"`
	Kind       string     `json:"kind" gorm:"column:kind"`
	Location   string     `json:"location" gorm:"column:location"`
	Note       string     `json:"note,omitempty" gorm:"column:note"`
	Status     string     `json:"status" gorm:"column:status"`
	ClosedBy   *string    `json:"closedBy,omitempty" gorm:"column:closed_by"`
	ClosedAt   *time.Time `json:"closedAt,omitempty" gorm:"column:closed_at"`
	CloseNote  string     `json:"closeNote,omitempty" gorm:"column:close_note"`
	CreatedAt  time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt  time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the GORM table name.
func (Emergency) TableName() string { return "emergencies" }

// EmergencyPerson is someone alerted about an emergency.
type EmergencyPerson struct {
	EmergencyID    string     `json:"-" gorm:"column:emergency_id;primaryKey"`
	UserID         string     `json:"userId" gorm:"column:user_id;primaryKey"`
	SchoolID       string     `json:"-" gorm:"column:school_id"`
	Reason         string     `json:"reason" gorm:"column:reason"`
	AddedBy        string     `json:"addedBy" gorm:"column:added_by"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty" gorm:"column:acknowledged_at"`
	CreatedAt      time.Time  `json:"createdAt" gorm:"column:created_at"`
}

// TableName pins the GORM table name.
func (EmergencyPerson) TableName() string { return "emergency_people" }
