package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// divisionWorld adds data to Class1 (Teacher1's division) that Teacher2,
// who is allocated only to Class2, must never reach.
type divisionWorld struct {
	*world
	Homework1, Result1, Payment1, Announcement1 string
}

func (e *testEnv) seedDivisionWorld(code string) divisionWorld {
	e.t.Helper()
	w := e.seedSchool(code)
	d := divisionWorld{world: w}
	base := "/v1/schools/" + w.SchoolID
	var x struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/homework", w.Teacher1Tok, map[string]string{
		"classId": w.Class1, "subjectId": w.Maths, "title": "Fractions", "dueDate": "2026-12-30"}).json(&x)
	d.Homework1 = x.ID
	e.must(201, "POST", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, map[string]interface{}{
		"studentId": w.Student1, "marksObtained": 40}).json(&x)
	d.Result1 = x.ID
	e.must(201, "POST", base+"/students/"+w.Student1+"/payments", w.AccountantTok, map[string]interface{}{
		"amount": 1000, "mode": "CASH"}).json(&x)
	d.Payment1 = x.ID
	e.must(201, "POST", base+"/announcements", w.PrincipalTok, map[string]interface{}{
		"title": "Class 1 picnic", "body": "Friday", "classId": w.Class1}).json(&x)
	d.Announcement1 = x.ID
	e.must(201, "POST", base+"/leave-requests", w.Parent1Tok, map[string]string{
		"userId": w.Student1, "fromDate": "2026-12-21", "toDate": "2026-12-22", "reason": "fever"})
	return d
}

// Every route a teacher can call, aimed at another division's data, is
// refused. A teacher is allocated to a division as its class teacher or as
// a subject teacher; nothing else gives access.
func TestTeacherSeesOnlyAllocatedDivisions(t *testing.T) {
	e := newTestEnv(t, nil)
	d := e.seedDivisionWorld("DIV")
	w := d.world
	base := "/v1/schools/" + w.SchoolID
	T2 := w.Teacher2Tok

	denied := []struct{ method, path string }{
		{"GET", "/students/" + w.Student1},
		{"GET", "/students/" + w.Student1 + "/attendance"},
		{"GET", "/students/" + w.Student1 + "/attendance/summary"},
		{"GET", "/students/" + w.Student1 + "/attendance/export.csv"},
		{"GET", "/students/" + w.Student1 + "/marksheet"},
		{"GET", "/students/" + w.Student1 + "/marksheet/pdf"},
		{"GET", "/students/" + w.Student1 + "/marksheet/report"},
		{"GET", "/students/" + w.Student1 + "/marks/export.csv"},
		{"GET", "/students/" + w.Student1 + "/fees"},
		{"GET", "/students/" + w.Student1 + "/payments"},
		{"GET", "/students/" + w.Student1 + "/consents"},
		{"GET", "/payments/" + d.Payment1 + "/receipt"},
		{"GET", "/payments/" + d.Payment1 + "/receipt.pdf"},
		{"GET", "/parents/" + w.Parent1 + "/children"},
		{"GET", "/classes/" + w.Class1 + "/attendance"},
		{"GET", "/classes/" + w.Class1 + "/exams"},
		{"GET", "/classes/" + w.Class1 + "/homework"},
		{"GET", "/classes/" + w.Class1 + "/timetable"},
		{"GET", "/classes/" + w.Class1 + "/subjects"},
		{"GET", "/exams/" + w.Exam1},
		{"GET", "/exams/" + w.Exam1 + "/results"},
		{"PUT", "/exams/" + w.Exam1},
		{"DELETE", "/exams/" + w.Exam1},
		{"POST", "/exams/" + w.Exam1 + "/results"},
		{"POST", "/exams/" + w.Exam1 + "/results/bulk"},
		{"PUT", "/exams/" + w.Exam1 + "/results/" + d.Result1},
		{"DELETE", "/exams/" + w.Exam1 + "/results/" + d.Result1},
		{"POST", "/attendance"},
		{"POST", "/attendance/bulk"},
		{"DELETE", "/attendance/" + w.Attendance1},
		{"POST", "/exams"},
		{"POST", "/homework"},
		{"PUT", "/homework/" + d.Homework1},
		{"DELETE", "/homework/" + d.Homework1},
		{"PUT", "/students/" + w.Student1 + "/remarks"},
	}
	bodies := map[string]interface{}{
		"POST /attendance":      map[string]string{"studentId": w.Student1, "classId": w.Class1, "date": "2026-07-02", "status": "PRESENT"},
		"POST /attendance/bulk": map[string]interface{}{"classId": w.Class1, "date": "2026-07-02", "records": []map[string]string{{"studentId": w.Student1, "status": "PRESENT"}}},
		"POST /exams": map[string]interface{}{"name": "X", "classId": w.Class1, "subjectId": w.Maths, "examType": "QUIZ",
			"examDate": "2026-07-10", "maxMarks": 10},
		"POST /homework": map[string]string{"classId": w.Class1, "subjectId": w.Maths, "title": "x", "dueDate": "2026-12-30"},
	}
	for _, c := range denied {
		key := c.method + " " + c.path
		var body interface{} = bodies[key]
		if body == nil && c.method != "GET" && c.method != "DELETE" {
			body = map[string]interface{}{"studentId": w.Student1, "marksObtained": 1, "name": "x", "title": "x",
				"remark": "x", "results": []map[string]interface{}{{"studentId": w.Student1, "marksObtained": 1}}}
		}
		r := e.req(c.method, base+c.path, T2, body)
		want := http.StatusForbidden
		if strings.HasPrefix(c.path, "/payments/") {
			want = http.StatusNotFound // receipts do not reveal that the payment exists
		}
		require.Equal(t, want, r.Code, "%s as Teacher2 -> %s", key, r.Body.String())
	}

	// Lists are filtered to the teacher's divisions.
	var students []struct {
		UserID string `json:"userId"`
	}
	e.must(200, "GET", base+"/students", T2, nil).json(&students)
	require.Len(t, students, 1)
	require.Equal(t, w.Student2, students[0].UserID)
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/students?classId="+w.Class1, T2, nil).Code)
	var found []map[string]interface{}
	e.must(200, "GET", base+"/students/search?q=Stu", T2, nil).json(&found)
	for _, f := range found {
		require.NotEqual(t, w.Student1, f["studentUserId"])
	}
	var anns []map[string]interface{}
	e.must(200, "GET", base+"/announcements", T2, nil).json(&anns)
	for _, a := range anns {
		require.NotEqual(t, d.Announcement1, a["id"], "another division's announcement")
	}
	var classes []struct {
		ID string `json:"id"`
	}
	e.must(200, "GET", base+"/classes", T2, nil).json(&classes)
	require.Len(t, classes, 1, "a teacher lists only their divisions")
	require.Equal(t, w.Class2, classes[0].ID)
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/classes/"+w.Class1, T2, nil).Code)

	// Teacher1 keeps full access to their own division.
	T1 := w.Teacher1Tok
	for _, p := range []string{"/students/" + w.Student1, "/students/" + w.Student1 + "/marksheet",
		"/students/" + w.Student1 + "/attendance", "/classes/" + w.Class1 + "/timetable",
		"/classes/" + w.Class1 + "/homework", "/exams/" + w.Exam1 + "/results", "/classes/" + w.Class1} {
		e.must(200, "GET", base+p, T1, nil)
	}
	e.must(200, "GET", base+"/students", T1, nil).json(&students)
	require.Len(t, students, 1)
	require.Equal(t, w.Student1, students[0].UserID)

	// The principal still sees every division.
	e.must(200, "GET", base+"/students", w.PrincipalTok, nil).json(&students)
	require.Len(t, students, 2)
}

// A subject teacher of a division is allocated to it as much as its class
// teacher, and loses access the moment the allocation is removed.
func TestSubjectTeacherAllocationGrantsAndRevokesAccess(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("ALLOC")
	base := "/v1/schools/" + w.SchoolID
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/students/"+w.Student1, w.Teacher2Tok, nil).Code)

	var cs struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/classes/"+w.Class1+"/subjects", w.PrincipalTok, map[string]string{
		"subjectId": w.Science, "teacherId": w.Teacher2}).json(&cs)
	e.must(200, "GET", base+"/students/"+w.Student1, w.Teacher2Tok, nil)
	e.must(200, "GET", base+"/classes/"+w.Class1+"/timetable", w.Teacher2Tok, nil)

	e.must(204, "DELETE", base+"/classes/"+w.Class1+"/subjects/"+cs.ID, w.PrincipalTok, nil)
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/students/"+w.Student1, w.Teacher2Tok, nil).Code)
}

// When a student moves division, a teacher of the old division loses
// access and a teacher of the new one gains it.
func TestDivisionAccessFollowsTheStudent(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("MOVE")
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "GET", base+"/students/"+w.Student1, w.Teacher1Tok, nil)
	e.must(201, "POST", base+"/promotions", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student1, "toClassId": w.Class2})
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/students/"+w.Student1, w.Teacher1Tok, nil).Code)
	e.must(200, "GET", base+"/students/"+w.Student1, w.Teacher2Tok, nil)
	require.True(t, strings.Contains(e.must(200, "GET", base+"/students", w.Teacher2Tok, nil).Body.String(), w.Student1))
}

// Division announcements reach only that division's students, parents and
// teachers; school-wide announcements reach everyone.
func TestAnnouncementsStayInTheirDivision(t *testing.T) {
	e := newTestEnv(t, nil)
	d := e.seedDivisionWorld("ANN")
	w := d.world
	base := "/v1/schools/" + w.SchoolID
	var x struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/announcements", w.PrincipalTok, map[string]interface{}{"title": "Holiday", "body": "Monday"}).json(&x)
	all := x.ID
	ids := func(tok string) []string {
		var rows []struct {
			ID string `json:"id"`
		}
		e.must(200, "GET", base+"/announcements", tok, nil).json(&rows)
		out := []string{}
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return out
	}
	for _, tok := range []string{w.Student1Tok, w.Parent1Tok, w.Teacher1Tok, w.PrincipalTok, w.AccountantTok} {
		require.ElementsMatch(t, []string{all, d.Announcement1}, ids(tok))
	}
	for _, tok := range []string{w.Student2Tok, w.Teacher2Tok} {
		require.Equal(t, []string{all}, ids(tok))
	}
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/announcements?classId="+w.Class1, w.Student2Tok, nil).Code)
}
