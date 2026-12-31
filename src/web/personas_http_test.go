package web

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// Persona tests: each one walks through what a real person in that job
// needs to do in a day, and checks both sides. They can do their work
// ("happy"), and they cannot see anything their job does not need ("safe").
// docs/architecture/role-review.md explains each persona's permission set.
// Cross-school and cross-family isolation for every route is in
// data_leak_sweep_test.go.

func TestPersonaParentDay(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PPD")
	base := "/v1/schools/" + w.SchoolID
	P := w.Parent1Tok
	e.must(201, "POST", base+"/holidays", w.PrincipalTok, map[string]string{"name": "Diwali", "date": "2026-11-08"})
	e.must(201, "POST", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, map[string]interface{}{"studentId": w.Student1, "marksObtained": 44})

	// My children, their attendance, timetable, homework, fees, notices, calendar.
	for _, p := range []string{
		"/me/children", "/students/" + w.Student1, "/students/" + w.Student1 + "/attendance/summary",
		"/classes/" + w.Class1 + "/timetable", "/classes/" + w.Class1 + "/homework", "/students/" + w.Student1 + "/fees",
		"/announcements", "/holidays", "/me/meetings", "/me/notifications", "/privacy-notice",
	} {
		r := e.req("GET", base+p, P, nil)
		require.True(t, r.Code == http.StatusOK || (p == "/privacy-notice" && r.Code == http.StatusNotFound), "parent GET %s -> %d %s", p, r.Code, r.Body.String())
	}
	require.Len(t, e.must(200, "GET", base+"/holidays", P, nil).list(), 1)

	// Progress card: nothing until the principal publishes, then the marks.
	report := base + "/students/" + w.Student1 + "/marksheet/report"
	rc := e.must(200, "GET", report, P, nil).m()
	require.EqualValues(t, 0, rc["marksObtained"], "unpublished marks are hidden from families")
	e.must(200, "POST", base+"/exams/"+w.Exam1+"/publish", w.PrincipalTok, nil)
	rc = e.must(200, "GET", report, P, nil).m()
	require.EqualValues(t, 44, rc["marksObtained"])
	pdf := e.must(200, "GET", base+"/students/"+w.Student1+"/marksheet/pdf", P, nil)
	require.Equal(t, "application/pdf", pdf.Header().Get("Content-Type"))

	// Safe: no other child, no school lists, no staff screens.
	for _, p := range []string{
		"/students/" + w.Student2, "/students/" + w.Student2 + "/marksheet/report", "/students", "/classes",
		"/users", "/fees/outstanding", "/audit-logs", "/analytics/dashboard", "/meetings", "/teachers",
	} {
		r := e.req("GET", base+p, P, nil)
		require.Contains(t, []int{403, 404}, r.Code, "parent must not GET %s (got %d)", p, r.Code)
	}
}

func TestPersonaStudentDay(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PSD")
	base := "/v1/schools/" + w.SchoolID
	S := w.Student1Tok
	for _, p := range []string{
		"/students/" + w.Student1, "/students/" + w.Student1 + "/attendance", "/students/" + w.Student1 + "/marksheet",
		"/classes/" + w.Class1 + "/timetable", "/classes/" + w.Class1 + "/homework", "/classes/" + w.Class1 + "/exams",
		"/announcements", "/holidays", "/activities", "/me/meetings", "/me/notifications",
	} {
		e.must(200, "GET", base+p, S, nil)
	}
	year := e.yearOf(w)
	e.must(200, "GET", base+"/academic-years/"+year+"/terms", S, nil)
	for _, p := range []string{
		"/students/" + w.Student2, "/students", "/classes/" + w.Class2 + "/timetable", "/exams/" + w.Exam1 + "/results",
		"/students/" + w.Student1 + "/parents", "/fees/outstanding", "/meetings",
	} {
		r := e.req("GET", base+p, S, nil)
		require.Contains(t, []int{403, 404}, r.Code, "student must not GET %s (got %d)", p, r.Code)
	}
}

func TestPersonaTeacherDay(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PTD")
	base := "/v1/schools/" + w.SchoolID
	T := w.Teacher1Tok
	for _, p := range []string{
		"/me/classes", "/me/timetable", "/students?classId=" + w.Class1, "/classes/" + w.Class1 + "/attendance?date=2026-07-01",
		"/exams/" + w.Exam1 + "/results", "/holidays", "/meetings", "/me/notifications",
	} {
		e.must(200, "GET", base+p, T, nil)
	}
	e.must(201, "POST", base+"/attendance", T, map[string]string{"studentId": w.Student1, "classId": w.Class1, "date": "2026-07-02", "status": "PRESENT"})
	e.must(201, "POST", base+"/meetings", T, ptmBody(w.Class1, time.Now().Add(48*time.Hour).Truncate(time.Minute)))
	// Safe: not another division, no fees, no admin screens, no Aadhaar.
	for _, p := range []string{
		"/students/" + w.Student2, "/classes/" + w.Class2 + "/attendance?date=2026-07-01", "/fees/outstanding", "/payments",
		"/users", "/audit-logs", "/analytics/dashboard", "/custom-roles",
	} {
		r := e.req("GET", base+p, T, nil)
		require.Contains(t, []int{403, 404}, r.Code, "teacher must not GET %s (got %d)", p, r.Code)
	}
	e.must(403, "POST", base+"/students/"+w.Student1+"/aadhaar/reveal", T, nil)
	e.must(403, "POST", base+"/exams/"+w.Exam1+"/publish", T, nil)
}

func TestPersonaPrincipalDay(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PPR")
	other := e.seedSchool("PPR2")
	base := "/v1/schools/" + w.SchoolID
	P := w.PrincipalTok
	for _, p := range []string{
		"/analytics/dashboard", "/students", "/classes", "/teachers", "/users", "/fees/outstanding", "/payments",
		"/leave-requests", "/audit-logs", "/alerts", "/meetings", "/departures", "/consents/missing",
		"/police-verifications/missing", "/admission-register", "/child-protection-concerns", "/data-requests",
	} {
		e.must(200, "GET", base+p, P, nil)
	}
	d := e.must(200, "GET", base+"/analytics/dashboard", P, nil).m()
	for _, k := range []string{"studentCount", "attendanceRate30d", "feesCollected30d", "feesCollectedTotal", "upcomingMeetings"} {
		require.Contains(t, d, k)
	}
	// The principal defines custom roles for their own school (the owner's
	// decision); never for another school.
	e.must(201, "POST", base+"/custom-roles", P, map[string]interface{}{"name": "Librarian", "permissions": []string{"students.directory"}})
	e.must(403, "POST", "/v1/schools/"+other.SchoolID+"/custom-roles", P, map[string]interface{}{"name": "Librarian", "permissions": []string{"students.directory"}})
	// Never another school.
	e.must(403, "GET", "/v1/schools/"+other.SchoolID+"/students", P, nil)
}

func TestPersonaAccountantDay(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PAD")
	base := "/v1/schools/" + w.SchoolID
	A := w.AccountantTok
	for _, p := range []string{"/fees/outstanding", "/payments", "/fee-items", "/students/" + w.Student1 + "/fees", "/students?classId=" + w.Class1} {
		e.must(200, "GET", base+p, A, nil)
	}
	e.must(201, "POST", base+"/students/"+w.Student1+"/payments", A, map[string]interface{}{"amount": 500, "mode": "CASH"})
	for _, p := range []string{
		"/students/" + w.Student1 + "/marksheet", "/students/" + w.Student1 + "/attendance", "/classes/" + w.Class1 + "/attendance?date=2026-07-01",
		"/audit-logs", "/analytics/dashboard", "/meetings",
	} {
		r := e.req("GET", base+p, A, nil)
		require.Contains(t, []int{403, 404}, r.Code, "accountant must not GET %s (got %d)", p, r.Code)
	}
	e.must(403, "POST", base+"/payments/x/reverse", A, map[string]string{"reason": "mistake"})
}

// A trustee (management committee) is a STAFF user with a "Trustee" custom
// role holding reports.read for all divisions: the school's totals, and
// nothing about any child.
func TestPersonaTrustee(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PTR")
	base := "/v1/schools/" + w.SchoolID
	role := e.customRole(w, "Trustee", model.PermReportsRead)
	trustee := e.staffUser(w, "Trust")
	e.assign(w, trustee, role)
	T := e.tokenFor(trustee)
	e.must(201, "POST", base+"/students/"+w.Student1+"/payments", w.AccountantTok, map[string]interface{}{"amount": 1500, "mode": "CASH"})

	d := e.must(200, "GET", base+"/analytics/dashboard", T, nil).m()
	require.EqualValues(t, 2, d["studentCount"])
	require.EqualValues(t, 1500, d["feesCollectedTotal"])
	e.must(200, "GET", base+"/holidays", T, nil)
	e.must(200, "GET", base+"/announcements", T, nil)
	for _, p := range []string{
		"/students", "/students/" + w.Student1, "/students/" + w.Student1 + "/fees", "/students/" + w.Student1 + "/marksheet",
		"/payments", "/fees/outstanding", "/users", "/audit-logs", "/classes/" + w.Class1 + "/attendance?date=2026-07-01", "/meetings",
	} {
		r := e.req("GET", base+p, T, nil)
		require.Contains(t, []int{403, 404}, r.Code, "trustee must not GET %s (got %d)", p, r.Code)
	}

	// A reports role limited to some divisions cannot see whole-school totals.
	partial := e.staffUser(w, "Part")
	e.assign(w, partial, role, w.Class1)
	e.must(403, "GET", base+"/analytics/dashboard", e.tokenFor(partial), nil)
}

// A librarian is a STAFF user with students.directory: enough to find a
// student to issue a book (name, admission and roll number, division),
// and nothing else: no contact details, date of birth, marks or fees.
func TestPersonaLibrarian(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PLB")
	base := "/v1/schools/" + w.SchoolID
	role := e.customRole(w, "Librarian", model.PermStudentsDirectory)
	lib := e.staffUser(w, "Libby")
	e.assign(w, lib, role)
	L := e.tokenFor(lib)

	found := e.must(200, "GET", base+"/students/search?q=Stu", L, nil).list()
	require.NotEmpty(t, found)
	s := e.must(200, "GET", base+"/students/"+w.Student1, L, nil).m()
	require.Equal(t, "ADM-1", s["admissionNumber"])
	for _, k := range []string{"email", "phone", "dateOfBirth", "address", "bloodGroup"} {
		require.Empty(t, s[k], "a librarian must not see %s", k)
	}
	for _, p := range []string{
		"/students/" + w.Student1 + "/marksheet", "/students/" + w.Student1 + "/fees", "/students/" + w.Student1 + "/attendance",
		"/students/" + w.Student1 + "/sensitive-profile", "/students/" + w.Student1 + "/parents", "/analytics/dashboard", "/meetings",
	} {
		r := e.req("GET", base+p, L, nil)
		require.Contains(t, []int{403, 404}, r.Code, "librarian must not GET %s (got %d)", p, r.Code)
	}
}
