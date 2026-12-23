package model

import (
	"sort"
	"time"
)

// RoleStaff is a school staff member whose access comes only from the
// custom roles an ADMIN has assigned to them (a substitute teacher, a
// temporary librarian, a lab assistant...). With no active assignment a
// STAFF user can sign in but reach nothing.
const RoleStaff Role = "STAFF"

// Permission is one thing a custom role may allow. The catalogue is fixed
// in code and limited to day-to-day work on children's records; nothing in
// it creates users, changes roles, waives fees or changes school settings,
// so a custom role can never be used to escalate privileges.
type Permission string

// The permission catalogue.
const (
	PermStudentsDirectory Permission = "students.directory" // name, admission and roll number, division
	PermStudentsProfile   Permission = "students.profile"   // full record: contact, date of birth, address, health
	PermAttendanceRead    Permission = "attendance.read"
	PermAttendanceMark    Permission = "attendance.mark"
	PermMarksRead         Permission = "marks.read" // exam schedule and results
	PermMarksRecord       Permission = "marks.record"
	PermHomeworkManage    Permission = "homework.manage"
	PermTimetableRead     Permission = "timetable.read" // timetable and subjects of a division
	PermFeesRead          Permission = "fees.read"
	PermFeesCollect       Permission = "fees.collect"
	// PermReportsRead is for trustees and management-committee members:
	// school-wide totals only (students, staff, attendance rate, fees
	// collected), never a child's name or record.
	PermReportsRead Permission = "reports.read"
	// PermComplaintsHandle is for trustees: read and act on the complaint
	// box (abuse reported by students and parents), including complaints
	// about the principal. It must cover all divisions.
	PermComplaintsHandle Permission = "complaints.handle"
)

// PermissionInfo describes a permission for the admin screen.
type PermissionInfo struct {
	Key         Permission   `json:"key"`
	Description string       `json:"description"`
	Includes    []Permission `json:"includes,omitempty"`
}

// Catalogue lists every permission, with what each one includes.
var Catalogue = []PermissionInfo{
	{PermStudentsDirectory, "See students' name, admission number, roll number and division", nil},
	{PermStudentsProfile, "See students' full record: contact details, date of birth, address, blood group", []Permission{PermStudentsDirectory}},
	{PermAttendanceRead, "See attendance", nil},
	{PermAttendanceMark, "Mark and correct attendance", []Permission{PermAttendanceRead}},
	{PermMarksRead, "See exams and marks", nil},
	{PermMarksRecord, "Enter and correct marks", []Permission{PermMarksRead}},
	{PermHomeworkManage, "See and set homework", nil},
	{PermTimetableRead, "See the timetable and subjects", nil},
	{PermFeesRead, "See fees, payments and receipts", nil},
	{PermFeesCollect, "Collect fee payments", []Permission{PermFeesRead}},
	{PermReportsRead, "See school-wide totals (for trustees): numbers of students and staff, attendance rate, fees collected; no child's name or record", nil},
	{PermComplaintsHandle, "Read and act on the complaint box (for trustees): abuse and bullying reported by students and parents, including complaints about the principal. Give it for all divisions only", nil},
}

// KnownPermission reports whether p is in the catalogue.
func KnownPermission(p Permission) bool {
	for _, c := range Catalogue {
		if c.Key == p {
			return true
		}
	}
	return false
}

// Expand returns ps plus everything they include, sorted and unique.
func Expand(ps []Permission) []Permission {
	set := map[Permission]bool{}
	for _, p := range ps {
		set[p] = true
		for _, c := range Catalogue {
			if c.Key == p {
				for _, inc := range c.Includes {
					set[inc] = true
				}
			}
		}
	}
	out := make([]Permission, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// CustomRole is a school-defined role: a name and a set of permissions.
// Which divisions and for how long are set per person, on the assignment.
type CustomRole struct {
	ID          string       `json:"id" gorm:"column:id;primaryKey"`
	SchoolID    string       `json:"schoolId" gorm:"column:school_id"`
	Name        string       `json:"name" gorm:"column:name"`
	Description string       `json:"description,omitempty" gorm:"column:description"`
	PermsCSV    string       `json:"-" gorm:"column:permissions"`
	Permissions []Permission `json:"permissions" gorm:"-"`
	IsActive    bool         `json:"isActive" gorm:"column:is_active"`
	CreatedBy   *string      `json:"createdBy,omitempty" gorm:"column:created_by"`
	CreatedAt   time.Time    `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt   time.Time    `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the GORM table name explicitly.
func (CustomRole) TableName() string { return "custom_roles" }

// StaffAssignment gives one STAFF user one custom role, for some divisions
// (or all), from ValidFrom to ValidUntil (open-ended when nil). Revoking
// keeps the row for the record.
type StaffAssignment struct {
	ID           string     `json:"id" gorm:"column:id;primaryKey"`
	SchoolID     string     `json:"schoolId" gorm:"column:school_id"`
	UserID       string     `json:"userId" gorm:"column:user_id"`
	CustomRoleID string     `json:"customRoleId" gorm:"column:custom_role_id"`
	AllDivisions bool       `json:"allDivisions" gorm:"column:all_divisions"`
	ClassIDs     []string   `json:"classIds" gorm:"-"`
	ValidFrom    time.Time  `json:"validFrom" gorm:"column:valid_from"`
	ValidUntil   *time.Time `json:"validUntil,omitempty" gorm:"column:valid_until"`
	CreatedBy    *string    `json:"createdBy,omitempty" gorm:"column:created_by"`
	CreatedAt    time.Time  `json:"createdAt" gorm:"column:created_at"`
	RevokedAt    *time.Time `json:"revokedAt,omitempty" gorm:"column:revoked_at"`
	RevokedBy    *string    `json:"revokedBy,omitempty" gorm:"column:revoked_by"`
	// RoleName is filled on lists (not stored).
	RoleName string `json:"roleName,omitempty" gorm:"-"`
}

// TableName pins the GORM table name explicitly.
func (StaffAssignment) TableName() string { return "staff_assignments" }

// ActiveOn reports whether the assignment is in force on the given day.
func (s StaffAssignment) ActiveOn(day time.Time) bool {
	d := day.Format("2006-01-02")
	if s.RevokedAt != nil || s.ValidFrom.Format("2006-01-02") > d {
		return false
	}
	return s.ValidUntil == nil || s.ValidUntil.Format("2006-01-02") >= d
}

// StaffAssignmentClass is one division of an assignment.
type StaffAssignmentClass struct {
	AssignmentID string `gorm:"column:assignment_id;primaryKey"`
	ClassID      string `gorm:"column:class_id;primaryKey"`
	SchoolID     string `gorm:"column:school_id"`
}

// TableName pins the GORM table name explicitly.
func (StaffAssignmentClass) TableName() string { return "staff_assignment_classes" }
