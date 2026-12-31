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
// in code. By the owner's decision a custom role is an assistant's role:
// it lets a STAFF user see records and mark attendance, nothing more. No
// permission creates or deletes anything (users, students, homework,
// exams), records marks, takes money, waives fees, changes settings or
// manages roles, so a custom role can never be used to escalate
// privileges or to make a risky change.
type Permission string

// The permission catalogue. Keys read area.what[.action].
const (
	// Students (narrowed to the assignment's divisions).
	PermStudentsDirectory Permission = "students.directory" // name, admission and roll number, division
	PermStudentsProfile   Permission = "students.profile"   // full record: contact, date of birth, address, health
	// Parents (of the students in the assignment's divisions).
	PermParentsDirectory Permission = "parents.directory" // name and which child
	PermParentsContact   Permission = "parents.contact"   // phone and email
	// Teachers (school-wide: a teacher is not in one division).
	PermTeachersDirectory      Permission = "teachers.directory" // name, employee number, designation
	PermTeachersContact        Permission = "teachers.contact"   // phone and email
	PermTeachersWorkload       Permission = "teachers.workload"  // which subjects and divisions they teach
	PermTeachersTimetable      Permission = "teachers.timetable" // the whole school's timetable with teachers
	PermTeachersAttendanceRead Permission = "teachers.attendance.read"
	PermTeachersAttendanceMark Permission = "teachers.attendance.mark"
	// Staff (school-wide): other STAFF users and accountants.
	PermStaffDirectory Permission = "staff.directory" // names, designations, organisation chart
	PermStaffContact   Permission = "staff.contact"   // phone and email
	// Day-to-day work in the assignment's divisions.
	PermAttendanceRead Permission = "attendance.read"
	PermAttendanceMark Permission = "attendance.mark" // the only change to children's records a custom role allows
	PermExamsRead      Permission = "exams.read"      // exam schedule only
	PermMarksRead      Permission = "marks.read"      // exam results (includes the schedule)
	PermHomeworkRead   Permission = "homework.read"
	PermTimetableRead  Permission = "timetable.read" // timetable and subjects of a division
	PermFeesRead       Permission = "fees.read"
	// PermReportsRead is for trustees and management-committee members:
	// school-wide totals and charts only (students, staff, attendance rate,
	// fees collected), never a child's name or record.
	PermReportsRead Permission = "reports.read"
	// PermComplaintsHandle is for trustees: read and act on the complaint
	// box (abuse reported by students and parents), including complaints
	// about the principal. It must cover all divisions.
	PermComplaintsHandle Permission = "complaints.handle"
)

// Retired permissions: they allowed changes the owner decided a custom role
// must never make. A role saved with one keeps the rest of its
// permissions; the retired key is ignored and cannot be given again.
const (
	PermMarksRecord    Permission = "marks.record"
	PermHomeworkManage Permission = "homework.manage"
	PermFeesCollect    Permission = "fees.collect"
)

// Scope says whether a permission is narrowed to the assignment's
// divisions or covers the whole school.
type Scope string

// Scopes.
const (
	ScopeDivision Scope = "DIVISION"
	ScopeSchool   Scope = "SCHOOL"
)

// PermissionInfo describes a permission for the admin screen.
type PermissionInfo struct {
	Key         Permission   `json:"key"`
	Area        string       `json:"area"`
	Description string       `json:"description"`
	Scope       Scope        `json:"scope"`
	Writes      bool         `json:"writes,omitempty"`
	Includes    []Permission `json:"includes,omitempty"`
}

// Catalogue lists every permission, grouped by area, with what each one
// includes.
var Catalogue = []PermissionInfo{
	{PermStudentsDirectory, "Students", "See students' name, admission number, roll number and division", ScopeDivision, false, nil},
	{PermStudentsProfile, "Students", "See students' full record: contact details, date of birth, address, blood group", ScopeDivision, false, []Permission{PermStudentsDirectory}},
	{PermParentsDirectory, "Parents", "See parents' names and which child is theirs", ScopeDivision, false, nil},
	{PermParentsContact, "Parents", "See parents' phone number and email", ScopeDivision, false, []Permission{PermParentsDirectory}},
	{PermTeachersDirectory, "Teachers", "See the list of teachers: name, employee number, designation", ScopeSchool, false, nil},
	{PermTeachersContact, "Teachers", "See teachers' phone number and email", ScopeSchool, false, []Permission{PermTeachersDirectory}},
	{PermTeachersWorkload, "Teachers", "See which subjects and divisions each teacher teaches", ScopeSchool, false, []Permission{PermTeachersDirectory}},
	{PermTeachersTimetable, "Teachers", "See the whole school's timetable, with the teacher of each period", ScopeSchool, false, nil},
	{PermTeachersAttendanceRead, "Teachers", "See teachers' attendance", ScopeSchool, false, nil},
	{PermTeachersAttendanceMark, "Teachers", "Mark and correct teachers' attendance", ScopeSchool, true, []Permission{PermTeachersAttendanceRead}},
	{PermStaffDirectory, "Staff", "See the list of staff and the organisation chart: names and designations", ScopeSchool, false, nil},
	{PermStaffContact, "Staff", "See staff members' phone number and email", ScopeSchool, false, []Permission{PermStaffDirectory}},
	{PermAttendanceRead, "Attendance", "See students' attendance", ScopeDivision, false, nil},
	{PermAttendanceMark, "Attendance", "Mark and correct students' attendance", ScopeDivision, true, []Permission{PermAttendanceRead}},
	{PermExamsRead, "Exams", "See the exam schedule", ScopeDivision, false, nil},
	{PermMarksRead, "Exams", "See exam results and marks (cannot enter or change them)", ScopeDivision, false, []Permission{PermExamsRead}},
	{PermHomeworkRead, "Academics", "See homework set for the division", ScopeDivision, false, nil},
	{PermTimetableRead, "Academics", "See the division's timetable and subjects", ScopeDivision, false, nil},
	{PermFeesRead, "Fees", "See fees, payments and receipts (cannot collect or waive)", ScopeDivision, false, nil},
	{PermReportsRead, "Trustees", "See school-wide totals and charts: numbers of students and staff, attendance rate, fees collected; no child's name or record", ScopeSchool, false, nil},
	{PermComplaintsHandle, "Trustees", "Read and act on the complaint box: abuse and bullying reported by students and parents, including complaints about the principal. Give it for all divisions only", ScopeDivision, true, nil},
}

// ScopeOf returns the scope of a permission (division for unknown keys).
func ScopeOf(p Permission) Scope {
	for _, c := range Catalogue {
		if c.Key == p {
			return c.Scope
		}
	}
	return ScopeDivision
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
// Retired and unknown keys are dropped.
func Expand(ps []Permission) []Permission {
	set := map[Permission]bool{}
	for _, p := range ps {
		if !KnownPermission(p) {
			continue // retired or unknown: never granted
		}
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
