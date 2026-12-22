package web

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Attendance and marks must name a student who is in that class division
// now, whoever records them. Before this check a teacher of 10-A (or the
// principal) could record attendance for a 10-B student under 10-A.
func TestAttendanceAndMarksStayInTheStudentsDivision(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("INT")
	base := "/v1/schools/" + w.SchoolID

	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok} {
		// Student2 is in Class2, not Class1.
		r := e.req("POST", base+"/attendance", tok, map[string]string{
			"studentId": w.Student2, "classId": w.Class1, "date": "2026-07-03", "status": "PRESENT"})
		require.Equal(t, 400, r.Code, r.Body.String())
		require.Contains(t, r.Body.String(), "class division")

		r = e.req("POST", base+"/attendance/bulk", tok, map[string]interface{}{
			"classId": w.Class1, "date": "2026-07-03", "entries": []map[string]string{
				{"studentId": w.Student1, "status": "PRESENT"},
				{"studentId": w.Student2, "status": "ABSENT"}}})
		require.Equal(t, 400, r.Code, r.Body.String())

		r = e.req("POST", base+"/exams/"+w.Exam1+"/results", tok, map[string]interface{}{
			"studentId": w.Student2, "marksObtained": 30})
		require.Equal(t, 400, r.Code, r.Body.String())

		r = e.req("POST", base+"/exams/"+w.Exam1+"/results/bulk", tok, map[string]interface{}{
			"results": []map[string]interface{}{
				{"studentId": w.Student1, "marksObtained": 30},
				{"studentId": w.Student2, "marksObtained": 31}}})
		require.Equal(t, 400, r.Code, r.Body.String())
	}

	// The right division still works, and a repeated id is not a mismatch.
	e.must(201, "POST", base+"/attendance/bulk", w.Teacher1Tok, map[string]interface{}{
		"classId": w.Class1, "date": "2026-07-03", "entries": []map[string]string{
			{"studentId": w.Student1, "status": "PRESENT"}}})
	e.must(201, "POST", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, map[string]interface{}{
		"studentId": w.Student1, "marksObtained": 30})
}

func TestStudentFieldsAreValidatedBeforeTheDatabase(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("LEN")
	base := "/v1/schools/" + w.SchoolID
	long := strings.Repeat("x", 5000)

	newStudent := func(over map[string]interface{}) map[string]interface{} {
		m := map[string]interface{}{
			"firstName": "New", "lastName": "Kid", "email": "new@len.test", "phone": nextPhone(),
			"password": testPass, "admissionNumber": "ADM-NEW", "rollNumber": "9", "classId": w.Class1}
		for k, v := range over {
			m[k] = v
		}
		return m
	}
	for _, over := range []map[string]interface{}{
		{"firstName": long}, {"lastName": long}, {"address": long}, {"admissionNumber": long},
		{"rollNumber": long}, {"gender": long}, {"bloodGroup": long},
		{"dateOfBirth": "2999-01-01"}, {"dateOfBirth": "1800-01-01"},
	} {
		r := e.req("POST", base+"/students", w.PrincipalTok, newStudent(over))
		require.Equal(t, 400, r.Code, "%v: %s", over, r.Body.String())
	}
	e.must(201, "POST", base+"/students", w.PrincipalTok, newStudent(map[string]interface{}{"dateOfBirth": "2015-04-01"}))

	for _, body := range []map[string]interface{}{
		{"firstName": long}, {"firstName": "  "}, {"lastName": long}, {"address": long},
		{"phone": "not-a-phone"}, {"bloodGroup": long},
		{"dateOfBirth": "2999-01-01"}, {"dateOfBirth": "14-02-2013"},
	} {
		r := e.req("PUT", base+"/students/"+w.Student1, w.PrincipalTok, body)
		require.Equal(t, 400, r.Code, "%v: %s", body, r.Body.String())
	}
	e.must(200, "PUT", base+"/students/"+w.Student1, w.PrincipalTok, map[string]interface{}{"address": "12 MG Road"})
}

func TestLeaveDatesMustBeInOrder(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("LVD")
	base := "/v1/schools/" + w.SchoolID

	r := e.req("POST", base+"/leave-requests", w.Parent1Tok, map[string]string{
		"userId": w.Student1, "fromDate": "2026-12-22", "toDate": "2026-12-21", "reason": "fever"})
	require.Equal(t, 400, r.Code, r.Body.String())
	require.Contains(t, r.Body.String(), "toDate must not be before fromDate")

	r = e.req("POST", base+"/leave-requests", w.Parent1Tok, map[string]string{
		"userId": w.Student1, "fromDate": "2026-01-01", "toDate": "2027-06-01"})
	require.Equal(t, 400, r.Code, r.Body.String())

	r = e.req("POST", base+"/leave-requests", w.Parent1Tok, map[string]string{
		"userId": w.Student1, "fromDate": "2026-12-21", "toDate": "2026-12-21", "reason": strings.Repeat("r", 501)})
	require.Equal(t, 400, r.Code, r.Body.String())

	// A one-day leave (from == to) is fine.
	e.must(201, "POST", base+"/leave-requests", w.Parent1Tok, map[string]string{
		"userId": w.Student1, "fromDate": "2026-12-21", "toDate": "2026-12-21", "reason": "fever"})
}
