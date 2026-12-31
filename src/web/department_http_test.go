package web

import (
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// deptWorld is a seeded school with a third teacher expert in both
// subjects. From onboarding: Teacher1 teaches Maths in Class1, Teacher2
// teaches Science in Class2.
type deptWorld struct {
	*world
	Teacher3, Teacher3Tok string
}

func (e *testEnv) seedDepartments(code string) deptWorld {
	e.t.Helper()
	w := e.seedSchool(code)
	base := "/v1/schools/" + w.SchoolID
	t3 := e.must(201, "POST", base+"/teachers", w.PrincipalTok, map[string]string{
		"firstName": "Sunil", "lastName": "Three", "email": "t3@" + code + ".test", "phone": nextPhone(), "employeeNumber": "E3",
	}).m()["userId"].(string)
	e.must(200, "PUT", base+"/teachers/"+t3+"/expertise", w.PrincipalTok, map[string]interface{}{"subjectIds": []string{w.Maths, w.Science}})
	return deptWorld{world: w, Teacher3: t3, Teacher3Tok: e.tokenFor(t3)}
}

func subjectIDsOf(rows []map[string]interface{}) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r["subjectId"].(string))
	}
	return out
}

// Onboarding records the named subject teacher as an expert, and the
// expertise is shown wherever teachers are listed.
func TestExpertise_RecordedAtOnboardingAndShownOnTeachers(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("EXA")
	base := "/v1/schools/" + w.SchoolID

	require.Equal(t, []string{w.Maths}, subjectIDsOf(e.must(200, "GET", base+"/teachers/"+w.Teacher1+"/expertise", w.PrincipalTok, nil).list()))
	require.ElementsMatch(t, []string{w.Maths, w.Science}, subjectIDsOf(e.must(200, "GET", base+"/teachers/"+w.Teacher3+"/expertise", w.PrincipalTok, nil).list()))

	var teachers []struct {
		UserID    string `json:"userId"`
		Expertise []struct {
			SubjectID string `json:"subjectId"`
			Name      string `json:"name"`
		} `json:"expertise"`
	}
	e.must(200, "GET", base+"/teachers", w.PrincipalTok, nil).json(&teachers)
	got := map[string]int{}
	for _, tc := range teachers {
		got[tc.UserID] = len(tc.Expertise)
	}
	require.Equal(t, map[string]int{w.Teacher1: 1, w.Teacher2: 1, w.Teacher3: 2}, got)

	// The timetable picker: only the experts in Maths.
	e.must(200, "GET", base+"/teachers?subjectId="+w.Maths, w.PrincipalTok, nil).json(&teachers)
	ids := []string{}
	for _, tc := range teachers {
		ids = append(ids, tc.UserID)
	}
	require.ElementsMatch(t, []string{w.Teacher1, w.Teacher3}, ids)

	var one struct {
		Expertise []map[string]interface{} `json:"expertise"`
	}
	e.must(200, "GET", base+"/teachers/"+w.Teacher3, w.PrincipalTok, nil).json(&one)
	require.Len(t, one.Expertise, 2)
}

// Only an expert may be given a subject: in a division, a new timetable
// period or a changed one.
func TestExpertise_EnforcedOnDivisionsAndTimetable(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("EXB")
	base := "/v1/schools/" + w.SchoolID
	P := w.PrincipalTok

	// Division subject: Teacher2 knows Science only.
	r := e.must(400, "POST", base+"/classes/"+w.Class2+"/subjects", P, map[string]string{"subjectId": w.Maths, "teacherId": w.Teacher2})
	require.Contains(t, r.Body.String(), "not an expert")
	e.must(201, "POST", base+"/classes/"+w.Class2+"/subjects", P, map[string]string{"subjectId": w.Maths, "teacherId": w.Teacher3})

	// A subject with no teacher yet is fine.
	e.must(201, "POST", base+"/timetable", P, map[string]interface{}{"classId": w.Class1, "dayOfWeek": 2, "periodNumber": 1, "subjectId": w.Maths})

	// New timetable period.
	e.must(400, "POST", base+"/timetable", P, map[string]interface{}{
		"classId": w.Class1, "dayOfWeek": 1, "periodNumber": 1, "subjectId": w.Maths, "teacherId": w.Teacher2})
	slot := e.must(201, "POST", base+"/timetable", P, map[string]interface{}{
		"classId": w.Class1, "dayOfWeek": 1, "periodNumber": 1, "subjectId": w.Maths, "teacherId": w.Teacher1}).m()["id"].(string)

	// Changed period: a new teacher, or a new subject for the same teacher.
	e.must(400, "PUT", base+"/timetable/"+slot, P, map[string]string{"teacherId": w.Teacher2})
	e.must(400, "PUT", base+"/timetable/"+slot, P, map[string]string{"subjectId": w.Science})
	e.must(200, "PUT", base+"/timetable/"+slot, P, map[string]string{"teacherId": w.Teacher3})
	e.must(200, "PUT", base+"/timetable/"+slot, P, map[string]string{"subjectId": w.Science})
	e.must(200, "PUT", base+"/timetable/"+slot, P, map[string]string{"teacherId": ""})

	// Expertise can be added, then the assignment works.
	e.expert(w.world, w.Teacher2, w.Maths)
	e.must(200, "PUT", base+"/timetable/"+slot, P, map[string]string{"subjectId": w.Maths, "teacherId": w.Teacher2})
}

// A subject the teacher still teaches, or heads, cannot be taken off
// their expertise; an unused one can.
func TestExpertise_CannotRemoveATaughtOrHeadedSubject(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("EXC")
	base := "/v1/schools/" + w.SchoolID
	P := w.PrincipalTok

	r := e.must(409, "PUT", base+"/teachers/"+w.Teacher1+"/expertise", P, map[string]interface{}{"subjectIds": []string{}})
	require.Contains(t, r.Body.String(), "still teaches")

	e.must(200, "PUT", base+"/subjects/"+w.Science+"/hod", P, map[string]string{"teacherId": w.Teacher3})
	r = e.must(409, "PUT", base+"/teachers/"+w.Teacher3+"/expertise", P, map[string]interface{}{"subjectIds": []string{w.Maths}})
	require.Contains(t, r.Body.String(), "head of the Science department")

	// Maths is neither taught nor headed by Teacher3: removable.
	e.must(200, "PUT", base+"/teachers/"+w.Teacher3+"/expertise", P, map[string]interface{}{"subjectIds": []string{w.Science}})
	require.Equal(t, []string{w.Science}, subjectIDsOf(e.must(200, "GET", base+"/teachers/"+w.Teacher3+"/expertise", P, nil).list()))

	// Duplicates and blanks are ignored; more than 30 subjects is refused.
	e.must(200, "PUT", base+"/teachers/"+w.Teacher3+"/expertise", P, map[string]interface{}{"subjectIds": []string{w.Science, w.Science, " "}})
	require.Len(t, e.must(200, "GET", base+"/teachers/"+w.Teacher3+"/expertise", P, nil).list(), 1)
	require.EqualValues(t, 3, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", "TEACHER_EXPERTISE_SET", w.Teacher3), "the seed, the change, the dedupe; refused changes are not saved")
}

// Expertise and heads of department are set by ADMIN and PRINCIPAL only,
// for their own school's teachers and subjects only.
func TestExpertiseAndHOD_RolesAndOtherSchool(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("EXD")
	other := e.seedSchool("EXE")
	base := "/v1/schools/" + w.SchoolID
	body := map[string]interface{}{"subjectIds": []string{w.Maths}}

	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.True(t, forbiddenByRole(e.req("PUT", base+"/teachers/"+w.Teacher2+"/expertise", tok, body)))
		require.True(t, forbiddenByRole(e.req("GET", base+"/teachers/"+w.Teacher2+"/expertise", tok, nil)))
		require.True(t, forbiddenByRole(e.req("PUT", base+"/subjects/"+w.Maths+"/hod", tok, map[string]string{"teacherId": w.Teacher1})))
	}
	staff := e.staffUser(w.world, "Asha")
	e.assign(w.world, staff, e.customRole(w.world, "Teachers desk", model.PermTeachersDirectory, model.PermTeachersWorkload))
	stok := e.tokenFor(staff)
	require.True(t, forbiddenByRole(e.req("PUT", base+"/teachers/"+w.Teacher2+"/expertise", stok, body)))
	require.True(t, forbiddenByRole(e.req("PUT", base+"/subjects/"+w.Maths+"/hod", stok, map[string]string{"teacherId": w.Teacher1})))
	require.True(t, forbiddenByRole(e.req("GET", base+"/departments", stok, nil)))

	// Another school's principal: on this school's URLs, and smuggling
	// this school's IDs into their own school's URLs.
	oBase := "/v1/schools/" + other.SchoolID
	for _, c := range []struct{ method, path string }{
		{"GET", base + "/teachers/" + w.Teacher1 + "/expertise"},
		{"PUT", base + "/teachers/" + w.Teacher1 + "/expertise"},
		{"PUT", base + "/subjects/" + w.Maths + "/hod"},
		{"GET", oBase + "/teachers/" + w.Teacher1 + "/expertise"},
		{"PUT", oBase + "/teachers/" + w.Teacher1 + "/expertise"},
		{"PUT", oBase + "/subjects/" + w.Maths + "/hod"},
	} {
		r := e.req(c.method, c.path, other.PrincipalTok, map[string]interface{}{"subjectIds": []string{other.Maths}, "teacherId": other.Teacher1})
		require.Contains(t, []int{403, 404}, r.Code, c.method+" "+c.path+" "+r.Body.String())
	}
	// Their own teacher with this school's subject, or the reverse.
	r := e.req("PUT", oBase+"/teachers/"+other.Teacher1+"/expertise", other.PrincipalTok, body)
	require.Contains(t, []int{403, 404}, r.Code, r.Body.String())
	r = e.req("PUT", oBase+"/subjects/"+other.Maths+"/hod", other.PrincipalTok, map[string]string{"teacherId": w.Teacher1})
	require.Contains(t, []int{403, 404}, r.Code, r.Body.String())
	require.Equal(t, []string{w.Maths}, subjectIDsOf(e.must(200, "GET", base+"/teachers/"+w.Teacher1+"/expertise", w.PrincipalTok, nil).list()))

	// The platform admin may set them for any school.
	e.must(200, "PUT", base+"/teachers/"+w.Teacher2+"/expertise", e.admin, map[string]interface{}{"subjectIds": []string{w.Science, w.Maths}})
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", e.admin, map[string]string{"teacherId": w.Teacher2})
}

// The head of a department must be an active teacher expert in it.
func TestHOD_AppointmentRules(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("HDA")
	base := "/v1/schools/" + w.SchoolID
	P := w.PrincipalTok

	r := e.must(400, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": w.Teacher2})
	require.Contains(t, r.Body.String(), "expert")
	// Not a teacher at all.
	for _, id := range []string{w.Principal, w.Student1, w.Parent1} {
		require.Contains(t, []int{400, 404}, e.req("PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": id}).Code)
	}

	var d struct {
		SubjectID string `json:"subjectId"`
		HOD       *struct {
			UserID string `json:"userId"`
		} `json:"hod"`
		Teachers []struct {
			UserID string `json:"userId"`
			IsHOD  bool   `json:"isHod"`
		} `json:"teachers"`
	}
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": w.Teacher1}).json(&d)
	require.Equal(t, w.Teacher1, d.HOD.UserID)
	require.Len(t, d.Teachers, 2)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", "HOD_APPOINTED", w.Maths))

	// Removing the head, then a teacher who left cannot be appointed.
	cleared := e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": ""}).m()
	require.Nil(t, cleared["hod"])
	e.must(204, "DELETE", base+"/teachers/"+w.Teacher3, P, nil)
	require.Contains(t, []int{400, 404}, e.req("PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": w.Teacher3}).Code)
	e.must(404, "PUT", base+"/subjects/no-such-subject/hod", P, map[string]string{"teacherId": ""})
}

// An HOD sees and acts on their own department's teachers only: their
// attendance and their leave. Never another department, never their own
// leave or attendance, never another school.
func TestHOD_DepartmentScope(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("HDB")
	other := e.seedDepartments("HDC")
	base := "/v1/schools/" + w.SchoolID
	P := w.PrincipalTok
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": w.Teacher1})
	e.must(200, "PUT", "/v1/schools/"+other.SchoolID+"/subjects/"+other.Maths+"/hod", other.PrincipalTok, map[string]string{"teacherId": other.Teacher1})
	maths, science := base+"/departments/"+w.Maths, base+"/departments/"+w.Science

	// Departments: the principal sees all; the HOD only theirs; any other
	// teacher none.
	all := e.must(200, "GET", base+"/departments", P, nil).list()
	require.Len(t, all, 2)
	mine := e.must(200, "GET", base+"/departments", w.Teacher1Tok, nil).list()
	require.Equal(t, []string{w.Maths}, subjectIDsOf(mine))
	require.Empty(t, e.must(200, "GET", base+"/departments", w.Teacher2Tok, nil).list())
	require.Empty(t, e.must(200, "GET", base+"/departments", w.Teacher3Tok, nil).list())
	for _, tok := range []string{w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.True(t, forbiddenByRole(e.req("GET", base+"/departments", tok, nil)))
	}

	// Attendance: mark a department teacher; not one outside it, not self.
	today := dateIn(0)
	e.must(201, "POST", maths+"/teacher-attendance", w.Teacher1Tok, map[string]string{"teacherUserId": w.Teacher3, "date": today, "status": "PRESENT"})
	r := e.must(403, "POST", maths+"/teacher-attendance", w.Teacher1Tok, map[string]string{"teacherUserId": w.Teacher2, "date": today, "status": "ABSENT"})
	require.Contains(t, r.Body.String(), "not in this department")
	r = e.must(403, "POST", maths+"/teacher-attendance", w.Teacher1Tok, map[string]string{"teacherUserId": w.Teacher1, "date": today, "status": "PRESENT"})
	require.Contains(t, r.Body.String(), "principal")
	e.must(403, "POST", science+"/teacher-attendance", w.Teacher1Tok, map[string]string{"teacherUserId": w.Teacher2, "date": today, "status": "PRESENT"})
	e.must(403, "POST", maths+"/teacher-attendance", w.Teacher3Tok, map[string]string{"teacherUserId": w.Teacher1, "date": today, "status": "PRESENT"})
	e.must(201, "POST", science+"/teacher-attendance", P, map[string]string{"teacherUserId": w.Teacher2, "date": today, "status": "LATE"})

	rows := e.must(200, "GET", maths+"/teacher-attendance", w.Teacher1Tok, nil).list()
	require.Len(t, rows, 1)
	require.Equal(t, w.Teacher3, rows[0]["teacherUserId"])
	e.must(403, "GET", science+"/teacher-attendance", w.Teacher1Tok, nil)
	e.must(403, "GET", maths+"/teacher-attendance", w.Teacher2Tok, nil)
	require.Len(t, e.must(200, "GET", science+"/teacher-attendance", P, nil).list(), 2, "Teacher2 and Teacher3 are Science teachers")
	e.must(400, "GET", maths+"/teacher-attendance?from=2026-13-01", w.Teacher1Tok, nil)
	e.must(400, "GET", maths+"/teacher-attendance?from=2026-05-02&to=2026-05-01", w.Teacher1Tok, nil)

	// Leave: the HOD reviews a department teacher's leave only.
	leave := func(tok string) string {
		return e.must(201, "POST", base+"/leave-requests", tok, map[string]string{"fromDate": dateIn(5), "toDate": dateIn(5)}).m()["id"].(string)
	}
	l3, l2, l1 := leave(w.Teacher3Tok), leave(w.Teacher2Tok), leave(w.Teacher1Tok)
	ids := []string{}
	for _, row := range e.must(200, "GET", maths+"/leave-requests", w.Teacher1Tok, nil).list() {
		ids = append(ids, row["id"].(string))
	}
	require.ElementsMatch(t, []string{l3, l1}, ids)
	require.Len(t, e.must(200, "GET", maths+"/leave-requests?status=APPROVED", w.Teacher1Tok, nil).list(), 0)
	e.must(403, "GET", science+"/leave-requests", w.Teacher1Tok, nil)

	approve := map[string]string{"status": "APPROVED"}
	e.must(403, "POST", maths+"/leave-requests/"+l2+"/review", w.Teacher1Tok, approve)
	e.must(403, "POST", maths+"/leave-requests/"+l1+"/review", w.Teacher1Tok, approve)
	e.must(403, "POST", science+"/leave-requests/"+l3+"/review", w.Teacher1Tok, approve)
	e.must(403, "POST", maths+"/leave-requests/"+l3+"/review", w.Teacher3Tok, approve)
	lr := e.must(200, "POST", maths+"/leave-requests/"+l3+"/review", w.Teacher1Tok, approve).m()
	require.Equal(t, "APPROVED", lr["status"])
	require.Equal(t, w.Teacher1, lr["reviewedBy"])
	e.must(200, "POST", base+"/leave-requests/"+l1+"/review", P, map[string]string{"status": "REJECTED"})
	require.Len(t, e.must(200, "GET", maths+"/leave-requests?status=APPROVED", w.Teacher1Tok, nil).list(), 1)

	// Another school: their HOD, their principal, and smuggled IDs.
	oLeave := e.must(201, "POST", "/v1/schools/"+other.SchoolID+"/leave-requests", other.Teacher3Tok,
		map[string]string{"fromDate": dateIn(5), "toDate": dateIn(5)}).m()["id"].(string)
	for _, tok := range []string{other.Teacher1Tok, other.PrincipalTok} {
		for _, c := range []struct{ method, path string }{
			{"GET", base + "/departments"},
			{"GET", maths + "/teacher-attendance"},
			{"POST", maths + "/teacher-attendance"},
			{"GET", maths + "/leave-requests"},
			{"POST", maths + "/leave-requests/" + l2 + "/review"},
		} {
			r := e.req(c.method, c.path, tok, map[string]string{"teacherUserId": w.Teacher3, "date": today, "status": "ABSENT"})
			require.Contains(t, []int{403, 404}, r.Code, c.method+" "+c.path)
		}
	}
	oMaths := "/v1/schools/" + other.SchoolID + "/departments/" + other.Maths
	// This school's leave or teacher through the other school's department.
	r = e.req("POST", oMaths+"/leave-requests/"+l2+"/review", other.Teacher1Tok, approve)
	require.Equal(t, 404, r.Code, r.Body.String())
	r = e.req("POST", oMaths+"/teacher-attendance", other.Teacher1Tok, map[string]string{"teacherUserId": w.Teacher3, "date": today, "status": "ABSENT"})
	require.Contains(t, []int{403, 404}, r.Code)
	// This school's HOD on the other school's department and leave.
	r = e.req("POST", maths+"/leave-requests/"+oLeave+"/review", w.Teacher1Tok, approve)
	require.Equal(t, 404, r.Code)
	r = e.req("GET", "/v1/schools/"+other.SchoolID+"/departments", w.Teacher1Tok, nil)
	require.Equal(t, 403, r.Code)
	// A subject of the other school in this school's URL.
	r = e.req("GET", base+"/departments/"+other.Maths+"/leave-requests", P, nil)
	require.Contains(t, []int{403, 404}, r.Code)
	require.Equal(t, "PENDING", e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/leave-requests", other.PrincipalTok, nil).list()[0]["status"])

	// When the head is replaced, the old head loses the department at once.
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": w.Teacher3})
	e.must(403, "GET", maths+"/leave-requests", w.Teacher1Tok, nil)
	e.must(200, "GET", maths+"/leave-requests", w.Teacher3Tok, nil)
}

// A head of department is optional: a school may have none, or heads for
// some subjects only. Wherever there is no head, the principal marks the
// teachers' attendance and approves their leave, and no teacher gains a
// department. The principal keeps those powers where there is a head too.
func TestHOD_Optional_PrincipalHandlesWithoutAHead(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("HDO")
	base := "/v1/schools/" + w.SchoolID
	P := w.PrincipalTok
	today := dateIn(0)
	leave := func(tok string) string {
		return e.must(201, "POST", base+"/leave-requests", tok, map[string]string{"fromDate": dateIn(6), "toDate": dateIn(6)}).m()["id"].(string)
	}

	// No head anywhere: every department reads "no head"; no teacher has a
	// department; the principal does it all.
	for _, d := range e.must(200, "GET", base+"/departments", P, nil).list() {
		require.Nil(t, d["hod"], d["subject"])
	}
	for _, tok := range []string{w.Teacher1Tok, w.Teacher2Tok, w.Teacher3Tok} {
		require.Empty(t, e.must(200, "GET", base+"/departments", tok, nil).list())
		e.must(403, "GET", base+"/departments/"+w.Maths+"/leave-requests", tok, nil)
		e.must(403, "POST", base+"/departments/"+w.Maths+"/teacher-attendance", tok, map[string]string{"teacherUserId": w.Teacher3, "date": today, "status": "PRESENT"})
	}
	for _, id := range []string{w.Teacher1, w.Teacher2, w.Teacher3} {
		e.must(201, "POST", base+"/teacher-attendance", P, map[string]string{"teacherUserId": id, "date": today, "status": "PRESENT"})
	}
	l2 := leave(w.Teacher2Tok)
	require.Equal(t, "APPROVED", e.must(200, "POST", base+"/leave-requests/"+l2+"/review", P, map[string]string{"status": "APPROVED"}).m()["status"])
	// A teacher cannot use the school-wide routes instead.
	l1 := leave(w.Teacher1Tok)
	for _, tok := range []string{w.Teacher1Tok, w.Teacher3Tok} {
		require.True(t, forbiddenByRole(e.req("POST", base+"/leave-requests/"+l1+"/review", tok, map[string]string{"status": "APPROVED"})))
		require.True(t, forbiddenByRole(e.req("POST", base+"/teacher-attendance", tok, map[string]string{"teacherUserId": w.Teacher2, "date": today, "status": "ABSENT"})))
	}

	// A head for Maths only: Science stays with the principal.
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": w.Teacher1})
	l2b, l3 := leave(w.Teacher2Tok), leave(w.Teacher3Tok)
	ids := []string{}
	for _, row := range e.must(200, "GET", base+"/departments/"+w.Maths+"/leave-requests", w.Teacher1Tok, nil).list() {
		ids = append(ids, row["id"].(string))
	}
	require.Contains(t, ids, l3, "Teacher3 teaches Maths")
	require.NotContains(t, ids, l2b, "Teacher2 teaches Science only, which has no head")
	e.must(403, "POST", base+"/departments/"+w.Science+"/leave-requests/"+l2b+"/review", w.Teacher1Tok, map[string]string{"status": "APPROVED"})
	e.must(403, "POST", base+"/departments/"+w.Maths+"/leave-requests/"+l2b+"/review", w.Teacher1Tok, map[string]string{"status": "APPROVED"})
	e.must(200, "POST", base+"/leave-requests/"+l2b+"/review", P, map[string]string{"status": "APPROVED"})
	// The principal may still decide a Maths teacher's leave themselves.
	e.must(200, "POST", base+"/leave-requests/"+l3+"/review", P, map[string]string{"status": "REJECTED"})
	// Whoever decided first, a decided request is not decided again.
	r := e.must(409, "POST", base+"/departments/"+w.Maths+"/leave-requests/"+l3+"/review", w.Teacher1Tok, map[string]string{"status": "APPROVED"})
	require.Contains(t, r.Body.String(), "only the principal")
	e.must(400, "POST", base+"/departments/"+w.Maths+"/leave-requests/"+l3+"/review", w.Teacher1Tok, map[string]string{"status": "MAYBE"})
	l3b := leave(w.Teacher3Tok)
	e.must(200, "POST", base+"/departments/"+w.Maths+"/leave-requests/"+l3b+"/review", w.Teacher1Tok, map[string]string{"status": "APPROVED"})
	e.must(409, "POST", base+"/departments/"+w.Maths+"/leave-requests/"+l3b+"/review", w.Teacher1Tok, map[string]string{"status": "REJECTED"})
	// The principal can still change it.
	require.Equal(t, "REJECTED", e.must(200, "POST", base+"/leave-requests/"+l3b+"/review", P, map[string]string{"status": "REJECTED"}).m()["status"])
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", "LEAVE_REVIEWED_BY_HOD", l3b))

	// Removing the head hands the department back to the principal.
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": ""})
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", "HOD_REMOVED", w.Maths))
	require.Empty(t, e.must(200, "GET", base+"/departments", w.Teacher1Tok, nil).list())
	e.must(403, "GET", base+"/departments/"+w.Maths+"/leave-requests", w.Teacher1Tok, nil)
	e.must(200, "GET", base+"/departments/"+w.Maths+"/leave-requests", P, nil)
	// Only the principal or admin appoints or removes a head.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.True(t, forbiddenByRole(e.req("PUT", base+"/subjects/"+w.Maths+"/hod", tok, map[string]string{"teacherId": ""})))
	}
}

// The org chart follows the school's structure: principal, vice
// principals, departments with their heads and expert teachers (a teacher
// expert in two subjects is in both), accountants and staff.
func TestOrgChart_Departments(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("HDD")
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", w.PrincipalTok, map[string]string{"teacherId": w.Teacher1})
	e.must(200, "PUT", base+"/teachers/"+w.Teacher2, w.PrincipalTok, map[string]string{"designation": model.DesignationVicePrincipal})

	var ch struct {
		VicePrincipals []struct {
			UserID string `json:"userId"`
		} `json:"vicePrincipals"`
		Teachers []struct {
			UserID      string   `json:"userId"`
			Designation string   `json:"designation"`
			Expertise   []string `json:"expertise"`
		} `json:"teachers"`
		Departments []struct {
			SubjectID string `json:"subjectId"`
			HOD       *struct {
				UserID string `json:"userId"`
			} `json:"hod"`
			Teachers []struct {
				UserID string `json:"userId"`
			} `json:"teachers"`
		} `json:"departments"`
		Totals struct {
			HODs int `json:"hods"`
		} `json:"totals"`
	}
	e.must(200, "GET", base+"/org-chart", w.PrincipalTok, nil).json(&ch)
	require.Len(t, ch.VicePrincipals, 1)
	require.Equal(t, 1, ch.Totals.HODs)
	byID := map[string][]string{}
	for _, d := range ch.Departments {
		for _, tc := range d.Teachers {
			byID[d.SubjectID] = append(byID[d.SubjectID], tc.UserID)
		}
		if d.SubjectID == w.Maths {
			require.Equal(t, w.Teacher1, d.HOD.UserID)
		} else {
			require.Nil(t, d.HOD)
		}
	}
	require.ElementsMatch(t, []string{w.Teacher3}, byID[w.Maths], "the head is shown as the head, not again below")
	require.ElementsMatch(t, []string{w.Teacher2, w.Teacher3}, byID[w.Science])
	for _, tc := range ch.Teachers {
		if tc.UserID == w.Teacher1 {
			require.Equal(t, "HOD Mathematics", tc.Designation)
		}
		if tc.UserID == w.Teacher3 {
			require.ElementsMatch(t, []string{"Mathematics", "Science"}, tc.Expertise)
		}
	}

	// STAFF with the staff directory only: no teachers, no departments.
	staff := e.staffUser(w.world, "Ravi")
	e.assign(w.world, staff, e.customRole(w.world, "Front desk", model.PermStaffDirectory))
	var lean map[string]interface{}
	e.must(200, "GET", base+"/org-chart", e.tokenFor(staff), nil).json(&lean)
	require.Nil(t, lean["teachers"])
	require.Nil(t, lean["departments"])

	// Teachers, vice principals and HODs do not see the org chart.
	for _, tok := range []string{w.Teacher1Tok, w.Teacher2Tok, w.Teacher3Tok} {
		require.True(t, forbiddenByRole(e.req("GET", base+"/org-chart", tok, nil)))
	}
}

// A vice principal is a title: they have a teacher's access, nothing more.
func TestVicePrincipal_HasTeacherAccessOnly(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("HDE")
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "PUT", base+"/teachers/"+w.Teacher2, w.PrincipalTok, map[string]string{"designation": model.DesignationVicePrincipal})
	tok := e.tokenFor(w.Teacher2)
	for _, c := range []struct{ method, path string }{
		{"POST", base + "/custom-roles"},
		{"GET", base + "/org-chart"},
		{"GET", base + "/analytics/insights"},
		{"PUT", base + "/subjects/" + w.Maths + "/hod"},
		{"PUT", base + "/teachers/" + w.Teacher1 + "/expertise"},
		{"GET", base + "/leave-requests"},
		{"POST", base + "/teachers"},
	} {
		require.True(t, forbiddenByRole(e.req(c.method, c.path, tok, map[string]string{})), c.method+" "+c.path)
	}
	require.Empty(t, e.must(200, "GET", base+"/departments", tok, nil).list())
	e.must(403, "GET", base+"/departments/"+w.Science+"/leave-requests", tok, nil)
}

// Marking a teacher again for the same day replaces the status (a
// correction, or the HOD after the principal); it never duplicates or fails.
func TestTeacherAttendance_RemarkReplaces(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("HDF")
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", w.PrincipalTok, map[string]string{"teacherId": w.Teacher1})
	day := dateIn(0)
	first := e.must(201, "POST", base+"/teacher-attendance", w.PrincipalTok, map[string]string{"teacherUserId": w.Teacher3, "date": day, "status": "ABSENT"}).m()
	again := e.must(201, "POST", base+"/departments/"+w.Maths+"/teacher-attendance", w.Teacher1Tok, map[string]string{"teacherUserId": w.Teacher3, "date": day, "status": "PRESENT"}).m()
	require.Equal(t, first["id"], again["id"])
	require.Equal(t, "PRESENT", again["status"])
	require.Equal(t, w.Teacher1, again["markedBy"])
	require.EqualValues(t, 1, e.count(&model.TeacherAttendance{}, "teacher_user_id = ?", w.Teacher3))
}

// Removing (or replacing) a head of department takes away the department
// only. The old head stays a normal teacher: their classes, attendance,
// marks, homework and their own leave work exactly as before, and they are
// back under the department like any other teacher.
func TestHOD_RemovedHeadKeepsNormalTeacherAccess(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedDepartments("HDR")
	base := "/v1/schools/" + w.SchoolID
	P := w.PrincipalTok
	today := istToday(0)

	teacherWorks := func(when string) {
		t.Helper()
		classes := e.must(200, "GET", base+"/me/classes", w.Teacher1Tok, nil).list()
		require.NotEmpty(t, classes, when)
		e.must(200, "GET", base+"/classes/"+w.Class1+"/attendance?date="+today, w.Teacher1Tok, nil)
		e.must(201, "POST", base+"/attendance", w.Teacher1Tok, map[string]string{
			"studentId": w.Student1, "classId": w.Class1, "date": today, "status": "PRESENT"})
		e.must(201, "POST", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, map[string]interface{}{"studentId": w.Student1, "marksObtained": 40})
		e.must(200, "GET", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, nil)
		e.must(200, "GET", base+"/me/leave-requests", w.Teacher1Tok, nil)
		// Still only their own division: never Class2, which Teacher2 teaches.
		require.Contains(t, []int{403, 404}, e.req("GET", base+"/classes/"+w.Class2+"/attendance?date="+today, w.Teacher1Tok, nil).Code, when)
	}

	teacherWorks("before being head")
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": w.Teacher1})
	teacherWorks("while head")
	pending := e.must(201, "POST", base+"/leave-requests", w.Teacher1Tok, map[string]string{"fromDate": dateIn(7), "toDate": dateIn(7)}).m()["id"].(string)

	// Removed: the department goes, nothing else.
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": ""})
	teacherWorks("after removal")
	require.Empty(t, e.must(200, "GET", base+"/departments", w.Teacher1Tok, nil).list())
	e.must(403, "GET", base+"/departments/"+w.Maths+"/leave-requests", w.Teacher1Tok, nil)
	e.must(403, "POST", base+"/departments/"+w.Maths+"/teacher-attendance", w.Teacher1Tok, map[string]string{"teacherUserId": w.Teacher3, "date": today, "status": "PRESENT"})
	// Their own leave, asked for while head, is still theirs and still
	// waits for whoever now decides it.
	mine := e.must(200, "GET", base+"/me/leave-requests", w.Teacher1Tok, nil).list()
	require.Equal(t, pending, mine[0]["id"])
	require.Equal(t, "PENDING", mine[0]["status"])
	e.must(201, "POST", base+"/leave-requests", w.Teacher1Tok, map[string]string{"fromDate": dateIn(9), "toDate": dateIn(9)})
	// Still a teacher, still a Maths expert, still on the department list.
	for _, tr := range e.must(200, "GET", base+"/departments", P, nil).list() {
		if tr["subjectId"] != w.Maths {
			continue
		}
		require.Nil(t, tr["hod"])
		found := false
		for _, x := range tr["teachers"].([]interface{}) {
			found = found || x.(map[string]interface{})["userId"] == w.Teacher1
		}
		require.True(t, found, "the old head is listed as a Maths teacher")
	}
	// The new head (Teacher3) now decides the old head's leave.
	e.must(200, "PUT", base+"/subjects/"+w.Maths+"/hod", P, map[string]string{"teacherId": w.Teacher3})
	e.must(200, "POST", base+"/departments/"+w.Maths+"/leave-requests/"+pending+"/review", w.Teacher3Tok, map[string]string{"status": "APPROVED"})
	teacherWorks("under the new head")
	// The account itself is untouched: same role, still signs in.
	var u model.User
	require.NoError(t, e.a.DB.Where("id = ?", w.Teacher1).First(&u).Error)
	require.Equal(t, model.RoleTeacher, u.Role)
	require.True(t, u.IsActive)
}
