package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMeEndpoints(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("ME")
	other := e.seedSchool("ME2")
	base := "/v1/schools/" + w.SchoolID

	var classes []struct {
		ClassID        string `json:"classId"`
		IsClassTeacher bool   `json:"isClassTeacher"`
		Subjects       []struct {
			SubjectID string `json:"subjectId"`
		} `json:"subjects"`
	}
	e.must(200, "GET", base+"/me/classes", w.Teacher1Tok, nil).json(&classes)
	require.Len(t, classes, 1)
	require.Equal(t, w.Class1, classes[0].ClassID)
	require.True(t, classes[0].IsClassTeacher)
	require.Equal(t, w.Maths, classes[0].Subjects[0].SubjectID)
	for _, tok := range []string{w.Student1Tok, w.Parent1Tok, w.PrincipalTok, w.AccountantTok} {
		require.Equal(t, http.StatusForbidden, e.req("GET", base+"/me/classes", tok, nil).Code)
	}
	require.Equal(t, http.StatusForbidden, e.req("GET", "/v1/schools/"+other.SchoolID+"/me/classes", w.Teacher1Tok, nil).Code,
		"another school")

	e.must(201, "POST", base+"/timetable", w.PrincipalTok, map[string]interface{}{
		"classId": w.Class1, "dayOfWeek": 1, "periodNumber": 2, "subjectId": w.Maths, "teacherId": w.Teacher1})
	var slots []map[string]interface{}
	e.must(200, "GET", base+"/me/timetable", w.Teacher1Tok, nil).json(&slots)
	require.Len(t, slots, 1)
	require.Equal(t, "Mathematics", slots[0]["subjectName"])
	e.must(200, "GET", base+"/me/timetable", w.Teacher2Tok, nil).json(&slots)
	require.Empty(t, slots)

	var kids []map[string]interface{}
	e.must(200, "GET", base+"/me/children", w.Parent1Tok, nil).json(&kids)
	require.Len(t, kids, 1)
	require.Equal(t, w.Student1, kids[0]["studentUserId"])
	require.EqualValues(t, 12000, kids[0]["fees"].(map[string]interface{})["outstanding"])
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/me/children", w.Student1Tok, nil).Code)

	e.must(201, "POST", base+"/leave-requests", w.Parent1Tok, map[string]string{
		"userId": w.Student1, "fromDate": "2026-08-03", "toDate": "2026-08-04", "reason": "wedding"})
	e.must(201, "POST", base+"/leave-requests", w.Teacher2Tok, map[string]string{"fromDate": "2026-08-05", "toDate": "2026-08-05"})
	var leave []map[string]interface{}
	e.must(200, "GET", base+"/me/leave-requests", w.Parent1Tok, nil).json(&leave)
	require.Len(t, leave, 1)
	e.must(200, "GET", base+"/me/leave-requests", w.Student1Tok, nil).json(&leave)
	require.Len(t, leave, 1, "the student sees the leave filed for them")
	e.must(200, "GET", base+"/me/leave-requests", w.Student2Tok, nil).json(&leave)
	require.Empty(t, leave)
	e.must(200, "GET", base+"/me/leave-requests", w.Teacher2Tok, nil).json(&leave)
	require.Len(t, leave, 1)
}

func TestStudentSearch(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("SRCH")
	other := e.seedSchool("SRCH2")
	base := "/v1/schools/" + w.SchoolID
	var hits []map[string]interface{}
	e.must(200, "GET", base+"/students/search?q=stu", w.AccountantTok, nil).json(&hits)
	require.Len(t, hits, 2, "only this school's two students")
	e.must(200, "GET", base+"/students/search?q=stu", w.Teacher1Tok, nil).json(&hits)
	require.Len(t, hits, 1, "Teacher1 teaches Class1 only")
	require.Equal(t, w.Student1, hits[0]["studentUserId"])
	e.must(200, "GET", base+"/students/search?q=ADM-2", w.PrincipalTok, nil).json(&hits)
	require.Len(t, hits, 1)
	require.Equal(t, http.StatusBadRequest, e.req("GET", base+"/students/search?q=s", w.PrincipalTok, nil).Code)
	for _, tok := range []string{w.Student1Tok, w.Parent1Tok} {
		require.Equal(t, http.StatusForbidden, e.req("GET", base+"/students/search?q=stu", tok, nil).Code)
	}
	require.Equal(t, http.StatusForbidden, e.req("GET", "/v1/schools/"+other.SchoolID+"/students/search?q=stu", w.AccountantTok, nil).Code)
}
