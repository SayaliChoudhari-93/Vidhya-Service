package model

import "time"

// Role permissions: what each fixed role may do, school by school.
//
// Every fixed role (teacher, accountant, parent, student, principal) has a
// default set of permissions. A school's principal, or the platform admin,
// switches them on or off for their school; only the platform admin does
// so for the principal. Nobody configures the platform admin.
//
// Safe by construction:
//   - a permission only gates routes the role can already reach (the
//     router's role list, frozen in expectedRBAC): switching it on never
//     gives a role more than the router allows, and the handler's own
//     row-level checks (own divisions, own child, own school) always apply;
//   - self-service and legal rights are not in the catalogue and cannot be
//     switched off: signing in, notifications, the privacy notice, data
//     requests, consents, the complaint box and child-protection reports;
//   - STAFF (custom roles) has its own catalogue (custom_role.go).

// RoleCapability is one switchable permission of a fixed role.
type RoleCapability struct {
	Key         string   `json:"key"`
	Role        Role     `json:"role"`
	Group       string   `json:"group"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	DefaultOn   bool     `json:"defaultOn"`
	Routes      []string `json:"-"` // "METHOD /v1/schools/{school_id}/..."
}

// ConfigurableRoles are the fixed roles whose permissions a school sets.
var ConfigurableRoles = []Role{RoleTeacher, RoleAccountant, RoleParent, RoleStudent, RolePrincipal}

// CanConfigureRole reports whether actor may change target's permissions:
// the platform admin any configurable role; the principal every one but
// their own.
func CanConfigureRole(actor, target Role) bool {
	known := false
	for _, r := range ConfigurableRoles {
		if r == target {
			known = true
		}
	}
	switch {
	case !known:
		return false
	case actor == RoleAdmin:
		return true
	case actor == RolePrincipal:
		return target != RolePrincipal
	}
	return false
}

const capPrefix = "/v1/schools/{school_id}/"

func capRoutes(method string, paths ...string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, method+" "+capPrefix+p)
	}
	return out
}

func capJoin(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

var (
	feeViewRoutes = capRoutes("GET", "students/{student_id}/fees", "students/{student_id}/payments",
		"payments/{payment_id}/receipt", "payments/{payment_id}/receipt.pdf")
	reportCardRoutes = capRoutes("GET", "students/{student_id}/marksheet", "students/{student_id}/marksheet/pdf",
		"students/{student_id}/marksheet/report", "students/{student_id}/marks/export.csv")
	attendanceViewRoutes = capRoutes("GET", "students/{student_id}/attendance", "students/{student_id}/attendance/export.csv",
		"students/{student_id}/attendance/summary")
	familyConcernRoutes = capJoin(
		capRoutes("POST", "students/{student_id}/family-concerns", "family-concerns/{family_concern_id}/messages", "family-concerns/{family_concern_id}/close"),
		capRoutes("GET", "family-concerns", "family-concerns/{family_concern_id}"))
	enrolRoutes = capJoin(capRoutes("POST", "activities/{activity_id}/registrations"),
		capRoutes("DELETE", "activities/{activity_id}/registrations/{student_id}"))
	leaveRoutes = capRoutes("POST", "leave-requests")
)

// RoleCapabilities is the catalogue. Keys are "<role>.<name>" and never
// change once released (schools store them).
var RoleCapabilities = []RoleCapability{
	// ------------------------------------------------------------ teacher ---
	{Key: "teacher.attendance.mark", Role: RoleTeacher, Group: "Classroom", Label: "Mark student attendance", DefaultOn: true,
		Description: "Take and correct the attendance register of the divisions they teach.",
		Routes:      capJoin(capRoutes("POST", "attendance", "attendance/bulk"), capRoutes("DELETE", "attendance/{attendance_id}"))},
	{Key: "teacher.exams.manage", Role: RoleTeacher, Group: "Exams", Label: "Create and change exams", DefaultOn: true,
		Description: "Schedule, change and delete exams for the divisions they teach.",
		Routes:      capJoin(capRoutes("POST", "exams"), capRoutes("PUT", "exams/{exam_id}"), capRoutes("DELETE", "exams/{exam_id}"))},
	{Key: "teacher.marks.enter", Role: RoleTeacher, Group: "Exams", Label: "Enter marks", DefaultOn: true,
		Description: "Enter and correct marks for exams in the divisions they teach (until results are published).",
		Routes: capJoin(capRoutes("POST", "exams/{exam_id}/results", "exams/{exam_id}/results/bulk"),
			capRoutes("PUT", "exams/{exam_id}/results/{result_id}"), capRoutes("DELETE", "exams/{exam_id}/results/{result_id}"))},
	{Key: "teacher.remarks.write", Role: RoleTeacher, Group: "Exams", Label: "Write report-card remarks", DefaultOn: true,
		Description: "Write the class teacher's remark on a student's report card.",
		Routes:      capRoutes("PUT", "students/{student_id}/remarks")},
	{Key: "teacher.homework.manage", Role: RoleTeacher, Group: "Classroom", Label: "Set homework", DefaultOn: true,
		Description: "Set, change and delete homework for the divisions they teach.",
		Routes:      capJoin(capRoutes("POST", "homework"), capRoutes("PUT", "homework/{homework_id}"), capRoutes("DELETE", "homework/{homework_id}"))},
	{Key: "teacher.meetings.manage", Role: RoleTeacher, Group: "Families", Label: "Hold parent-teacher meetings", DefaultOn: true,
		Description: "Plan, change, cancel and record the outcome of meetings with parents of their divisions.",
		Routes: capJoin(capRoutes("POST", "meetings", "meetings/{meeting_id}/cancel"),
			capRoutes("PUT", "meetings/{meeting_id}", "meetings/{meeting_id}/outcome"))},
	{Key: "teacher.family-concerns", Role: RoleTeacher, Group: "Families", Label: "Family concerns", DefaultOn: true,
		Description: "Raise, read and answer concerns about a child with the child's parents. Off: the principal handles them.",
		Routes:      familyConcernRoutes},
	{Key: "teacher.parents.contacts", Role: RoleTeacher, Group: "Families", Label: "See parents' contact details", DefaultOn: true,
		Description: "See the names and phone numbers of the parents of students they teach.",
		Routes:      capRoutes("GET", "students/{student_id}/parents")},
	{Key: "teacher.students.sensitive", Role: RoleTeacher, Group: "Students", Label: "See medical and support needs", DefaultOn: true,
		Description: "See a taught student's medical notes, allergies and accommodations (Aadhaar stays masked).",
		Routes:      capRoutes("GET", "students/{student_id}/sensitive-profile")},
	{Key: "teacher.fees.view", Role: RoleTeacher, Group: "Students", Label: "See students' fees", DefaultOn: true,
		Description: "See the fees, payments and receipts of students they teach.",
		Routes:      feeViewRoutes},
	{Key: "teacher.activities.manage", Role: RoleTeacher, Group: "Classroom", Label: "Run activities", DefaultOn: true,
		Description: "Run the co-curricular activities they are in charge of: enrol students, record results, complete.",
		Routes: capJoin(capRoutes("PUT", "activities/{activity_id}", "activities/{activity_id}/results"),
			capRoutes("POST", "activities/{activity_id}/complete"), enrolRoutes)},
	{Key: "teacher.leave.request", Role: RoleTeacher, Group: "Self-service", Label: "Ask for leave in the app", DefaultOn: true,
		Description: "Ask for leave in the app. Off: leave is asked for another way.",
		Routes:      leaveRoutes},
	{Key: "teacher.departments.head", Role: RoleTeacher, Group: "Heads of department", Label: "Heads of department", DefaultOn: true,
		Description: "A teacher appointed head of a subject sees its teachers, marks their attendance and approves their leave. Off: the principal does it all.",
		Routes: capJoin(capRoutes("GET", "departments", "departments/{subject_id}/teacher-attendance", "departments/{subject_id}/leave-requests"),
			capRoutes("POST", "departments/{subject_id}/teacher-attendance", "departments/{subject_id}/leave-requests/{leave_id}/review"))},

	// --------------------------------------------------------- accountant ---
	{Key: "accountant.fees.collect", Role: RoleAccountant, Group: "Fees", Label: "Record payments", DefaultOn: true,
		Description: "Record fee payments at the counter and issue receipts.",
		Routes:      capRoutes("POST", "student-fees/{student_fee_id}/payments", "students/{student_id}/payments")},
	{Key: "accountant.fees.reports", Role: RoleAccountant, Group: "Fees", Label: "Fee reports", DefaultOn: true,
		Description: "See dues, the day book of payments, divisions not yet billed and the fee approval.",
		Routes:      capRoutes("GET", "fees/outstanding", "fees/unbilled-divisions", "payments", "fees/approvals/{year_id}")},
	{Key: "accountant.students.directory", Role: RoleAccountant, Group: "Students", Label: "Find students", DefaultOn: true,
		Description: "List and search students to collect their fees.",
		Routes:      capRoutes("GET", "students", "students/search", "students/{student_id}")},
	{Key: "accountant.parents.contacts", Role: RoleAccountant, Group: "Students", Label: "See parents' contact details", DefaultOn: true,
		Description: "See the names and phone numbers of a student's parents, to follow up dues.",
		Routes:      capRoutes("GET", "students/{student_id}/parents")},
	{Key: "accountant.students.sensitive", Role: RoleAccountant, Group: "Students", Label: "See category for concessions", DefaultOn: true,
		Description: "See a student's sensitive profile as the accountant may (category for concessions; Aadhaar masked).",
		Routes:      capRoutes("GET", "students/{student_id}/sensitive-profile")},

	// ------------------------------------------------------------- parent ---
	{Key: "parent.attendance.view", Role: RoleParent, Group: "My child", Label: "See attendance", DefaultOn: true,
		Description: "See their child's attendance, summary and download.", Routes: attendanceViewRoutes},
	{Key: "parent.reportcard.view", Role: RoleParent, Group: "My child", Label: "See report cards", DefaultOn: true,
		Description: "See their child's published results and report card.", Routes: reportCardRoutes},
	{Key: "parent.fees.view", Role: RoleParent, Group: "My child", Label: "See fees", DefaultOn: true,
		Description: "See their child's fees, payments and receipts.", Routes: feeViewRoutes},
	{Key: "parent.leave.request", Role: RoleParent, Group: "My child", Label: "Ask for leave for their child", DefaultOn: true,
		Description: "Ask for leave for their child in the app.", Routes: leaveRoutes},
	{Key: "parent.activities.enrol", Role: RoleParent, Group: "My child", Label: "Enrol in activities", DefaultOn: true,
		Description: "Enrol their child in co-curricular activities, or withdraw.", Routes: enrolRoutes},
	{Key: "parent.meetings.respond", Role: RoleParent, Group: "School", Label: "Answer meeting invitations", DefaultOn: true,
		Description: "Accept or decline parent-teacher meeting invitations in the app.",
		Routes:      capRoutes("POST", "meetings/{meeting_id}/invites/{student_id}/response")},
	{Key: "parent.family-concerns", Role: RoleParent, Group: "School", Label: "Family concerns", DefaultOn: true,
		Description: "Raise, read and answer concerns about their child with the school.", Routes: familyConcernRoutes},
	{Key: "parent.medical.edit", Role: RoleParent, Group: "My child", Label: "Update medical details", DefaultOn: true,
		Description: "Update their child's medical notes and allergies.",
		Routes:      capRoutes("PUT", "students/{student_id}/sensitive-profile")},

	// ------------------------------------------------------------ student ---
	{Key: "student.attendance.view", Role: RoleStudent, Group: "My school", Label: "See my attendance", DefaultOn: true,
		Description: "See their own attendance, summary and download.", Routes: attendanceViewRoutes},
	{Key: "student.reportcard.view", Role: RoleStudent, Group: "My school", Label: "See my report card", DefaultOn: true,
		Description: "See their own published results and report card.", Routes: reportCardRoutes},
	{Key: "student.fees.view", Role: RoleStudent, Group: "My school", Label: "See my fees", DefaultOn: true,
		Description: "See their own fees, payments and receipts.", Routes: feeViewRoutes},
	{Key: "student.leave.request", Role: RoleStudent, Group: "My school", Label: "Ask for leave", DefaultOn: true,
		Description: "Ask for leave in the app.", Routes: leaveRoutes},
	{Key: "student.activities.enrol", Role: RoleStudent, Group: "My school", Label: "Enrol in activities", DefaultOn: true,
		Description: "Enrol themself in co-curricular activities, or withdraw.", Routes: enrolRoutes},

	// ---------------------------------------------- principal (admin only) ---
	{Key: "principal.role-permissions", Role: RolePrincipal, Group: "Management", Label: "Set role permissions", DefaultOn: true,
		Description: "Switch the permissions of teachers, accountants, parents and students on or off for the school.",
		Routes:      capJoin(capRoutes("PUT", "role-permissions/{role}"), capRoutes("POST", "role-permissions/{role}/reset"))},
	{Key: "principal.custom-roles", Role: RolePrincipal, Group: "Management", Label: "Custom roles and staff", DefaultOn: true,
		Description: "Create custom roles and staff, and give or take back their roles.",
		Routes: capJoin(capRoutes("POST", "custom-roles", "staff", "staff/{user_id}/assignments"), capRoutes("PUT", "custom-roles/{role_id}"),
			capRoutes("DELETE", "staff/{user_id}/assignments/{assignment_id}"))},
	{Key: "principal.fees.setup", Role: RolePrincipal, Group: "Fees", Label: "Set up and approve fees", DefaultOn: true,
		Description: "Fee items, plans, policy and concession types, billing divisions, and approving the year's fees.",
		Routes: capJoin(capRoutes("POST", "fee-items", "fee-plans", "fee-plans/{fee_plan_id}/generate", "fee-plans/{fee_plan_id}/classes",
			"concession-types", "fees/approvals/{year_id}"),
			capRoutes("PUT", "fee-items/{fee_item_id}", "fee-policy"),
			capRoutes("DELETE", "fee-items/{fee_item_id}", "fee-plans/{fee_plan_id}", "concession-types/{concession_type_id}"))},
	{Key: "principal.aadhaar.reveal", Role: RolePrincipal, Group: "Privacy", Label: "Reveal Aadhaar", DefaultOn: true,
		Description: "Reveal a student's full Aadhaar number (each reveal is audited).",
		Routes:      capRoutes("POST", "students/{student_id}/aadhaar/reveal")},
	{Key: "principal.hod.appoint", Role: RolePrincipal, Group: "Management", Label: "Appoint heads of department", DefaultOn: true,
		Description: "Appoint, change or remove the head of a subject.",
		Routes:      capRoutes("PUT", "subjects/{subject_id}/hod")},
}

// RoleCapabilityByKey finds a capability.
func RoleCapabilityByKey(key string) (RoleCapability, bool) {
	for _, c := range RoleCapabilities {
		if c.Key == key {
			return c, true
		}
	}
	return RoleCapability{}, false
}

// RolePermissionOverride is a school's choice that differs from a
// capability's default.
type RolePermissionOverride struct {
	SchoolID   string    `gorm:"column:school_id;primaryKey"`
	Role       Role      `gorm:"column:role;primaryKey"`
	Capability string    `gorm:"column:capability;primaryKey"`
	Enabled    bool      `gorm:"column:enabled"`
	UpdatedBy  *string   `gorm:"column:updated_by"`
	UpdatedAt  time.Time `gorm:"column:updated_at"`
}

// TableName pins the GORM table name.
func (RolePermissionOverride) TableName() string { return "role_permission_overrides" }
