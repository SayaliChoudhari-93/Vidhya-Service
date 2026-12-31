package web

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// TestFeatureHappyPaths drives every business module end to end through the
// HTTP API as the people who use it day to day.
func TestFeatureHappyPaths(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("FEAT")
	b := e.seedSchool("OTHER")
	base := "/v1/schools/" + w.SchoolID
	P := w.PrincipalTok
	id := func(r resp) string { return r.m()["id"].(string) }

	t.Run("school profile", func(t *testing.T) {
		e.must(200, "GET", base, w.Student1Tok, nil)
		e.must(200, "PUT", base, P, map[string]string{"name": "Feature Public School", "address": "Dwarka, New Delhi"})
		require.Len(t, listOf(t, e.must(200, "GET", "/v1/schools", e.admin, nil)), 2)
		require.Equal(t, 403, e.req("GET", "/v1/schools", P, nil).Code)
	})

	t.Run("academic structure", func(t *testing.T) {
		c := id(e.must(201, "POST", base+"/classes", P, map[string]string{"name": "9", "section": "C", "academicYear": "2026-27"}))
		e.must(200, "PUT", base+"/classes/"+c, P, map[string]string{"name": "9", "section": "D", "academicYear": "2026-27"})
		s := id(e.must(201, "POST", base+"/subjects", P, map[string]string{"name": "Hindi", "code": "HIN"}))
		e.must(200, "PUT", base+"/subjects/"+s, P, map[string]string{"name": "Hindi", "code": "HN"})
		// Only an expert may be given the subject.
		e.must(400, "POST", base+"/classes/"+c+"/subjects", P, map[string]string{"subjectId": s, "teacherId": w.Teacher2})
		e.expert(w, w.Teacher2, s)
		cs := id(e.must(201, "POST", base+"/classes/"+c+"/subjects", P, map[string]string{"subjectId": s, "teacherId": w.Teacher2}))
		require.Len(t, listOf(t, e.must(200, "GET", base+"/classes/"+c+"/subjects", P, nil)), 1)
		e.must(204, "DELETE", base+"/classes/"+c+"/subjects/"+cs, P, nil)
		e.must(204, "DELETE", base+"/subjects/"+s, P, nil)
		e.must(204, "DELETE", base+"/classes/"+c, P, nil)
		e.must(200, "GET", base+"/classes", w.Teacher1Tok, nil)
		e.must(200, "GET", base+"/subjects", w.Teacher1Tok, nil)
		e.must(200, "GET", base+"/classes/"+w.Class1, w.Student1Tok, nil)
	})

	t.Run("people", func(t *testing.T) {
		require.Len(t, listOf(t, e.must(200, "GET", base+"/teachers", P, nil)), 2)
		e.must(200, "GET", base+"/teachers/"+w.Teacher1, P, nil)
		tid := e.must(201, "POST", base+"/teachers", P, map[string]string{
			"firstName": "New", "lastName": "Teacher", "email": "t3@feat.test", "phone": nextPhone(), "employeeNumber": "E3",
		}).m()["userId"].(string)
		require.Positive(t, e.count(&model.NotificationOutbox{}, "recipient = ?", "t3@feat.test"), "invite sent")
		e.must(204, "DELETE", base+"/teachers/"+tid, P, nil)

		e.must(200, "PUT", base+"/students/"+w.Student2, P, map[string]string{"rollNumber": "22"})
		require.Contains(t, []int{400, 404}, e.req("PUT", base+"/students/"+w.Student2, P, map[string]string{"classId": b.Class1}).Code,
			"cannot move a student into another school's class")
		require.Len(t, listOf(t, e.must(200, "GET", base+"/students", P, nil)), 2)
		require.Len(t, listOf(t, e.must(200, "GET", base+"/parents/"+w.Parent1+"/children", P, nil)), 1)
		e.must(200, "GET", base+"/users", P, nil)
	})

	t.Run("csv bulk import", func(t *testing.T) {
		csv := "firstName,lastName,email,phone,password,admissionNumber,roll,classId\n" +
			"Csv,One,c1@feat.test," + nextPhone() + "," + testPass + ",ADM-C1,31," + w.Class1 + "\n" +
			"Csv,Two,c2@feat.test," + nextPhone() + "," + testPass + ",ADM-C2,32," + b.Class1 + "\n"
		r := e.req("POST", base+"/students/bulk-import", P, csv, "Content-Type", "text/csv")
		require.Equal(t, 201, r.Code, r.Body.String())
		res := r.m()
		require.EqualValues(t, 1, res["imported"])
		require.EqualValues(t, 1, res["failed"], "row pointing at another school's class is refused")
	})

	t.Run("attendance", func(t *testing.T) {
		e.must(200, "GET", base+"/classes/"+w.Class1+"/attendance?date=2026-07-01", w.Teacher1Tok, nil)
		r := e.req("POST", base+"/attendance/bulk", w.Teacher1Tok, map[string]interface{}{"classId": w.Class1, "date": istToday(0),
			"entries": []map[string]string{{"studentId": w.Student1, "status": "ABSENT"}}})
		require.Contains(t, []int{200, 201}, r.Code, r.Body.String())
		e.must(200, "GET", base+"/students/"+w.Student1+"/attendance", w.Parent1Tok, nil)
		e.must(200, "GET", base+"/students/"+w.Student1+"/attendance/summary", w.Student1Tok, nil)
		csv := e.must(200, "GET", base+"/students/"+w.Student1+"/attendance/export.csv", w.Parent1Tok, nil)
		require.Contains(t, csv.Header().Get("Content-Type"), "csv")
		require.Equal(t, 403, e.req("DELETE", base+"/attendance/"+w.Attendance1, w.Teacher1Tok, nil).Code, "1 July is outside the teacher's 3-day window")
		e.must(204, "DELETE", base+"/attendance/"+w.Attendance1, w.PrincipalTok, nil)
	})

	t.Run("exams, marks and report cards", func(t *testing.T) {
		e.must(201, "POST", base+"/grading-bands", P, map[string]interface{}{"grade": "A1", "minPercentage": 91, "maxPercentage": 100, "sortOrder": 1})
		require.NotEmpty(t, listOf(t, e.must(200, "GET", base+"/grading-bands", w.Teacher1Tok, nil)))
		e.must(201, "POST", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, map[string]interface{}{"studentId": w.Student1, "marksObtained": 47})
		r := e.req("POST", base+"/exams/"+w.Exam1+"/results/bulk", w.Teacher1Tok, map[string]interface{}{
			"results": []map[string]interface{}{{"studentId": w.Student1, "marksObtained": 48}}})
		require.Contains(t, []int{200, 201}, r.Code, r.Body.String())
		e.must(200, "GET", base+"/exams/"+w.Exam1, w.Teacher1Tok, nil)
		e.must(200, "GET", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, nil)
		e.must(200, "GET", base+"/classes/"+w.Class1+"/exams", w.Student1Tok, nil)
		e.must(200, "GET", base+"/students/"+w.Student1+"/marksheet", w.Parent1Tok, nil)
		e.must(200, "GET", base+"/students/"+w.Student1+"/marksheet/report", w.Student1Tok, nil)
		pdf := e.must(200, "GET", base+"/students/"+w.Student1+"/marksheet/pdf", w.Parent1Tok, nil)
		require.True(t, strings.HasPrefix(pdf.Body.String(), "%PDF"))
		e.must(200, "GET", base+"/students/"+w.Student1+"/marks/export.csv", w.Student1Tok, nil)
		ex := id(e.must(201, "POST", base+"/exams", w.Teacher1Tok, map[string]interface{}{
			"name": "Quiz", "classId": w.Class1, "subjectId": w.Maths, "examType": "UNIT_TEST", "examDate": "2026-08-01", "maxMarks": 10}))
		e.must(204, "DELETE", base+"/exams/"+ex, w.Teacher1Tok, nil)
	})

	t.Run("calendar", func(t *testing.T) {
		y := id(e.must(201, "POST", base+"/academic-years", P, map[string]interface{}{"name": "2027-28", "startDate": "2027-04-01", "endDate": "2028-03-31"}))
		e.must(201, "POST", base+"/academic-years/"+y+"/terms", P, map[string]string{"name": "Term 1", "startDate": "2027-04-01", "endDate": "2027-09-30"})
		e.must(200, "GET", base+"/academic-years/"+y+"/terms", w.Teacher1Tok, nil)
		e.must(200, "GET", base+"/academic-years", w.Teacher1Tok, nil)
		e.must(201, "POST", base+"/holidays", P, map[string]string{"date": "2026-10-20", "name": "Diwali"})
		e.must(200, "GET", base+"/holidays", w.Teacher1Tok, nil)
	})

	t.Run("daily operations", func(t *testing.T) {
		r := e.req("POST", base+"/timetable", P, map[string]interface{}{"classId": w.Class1, "dayOfWeek": 1, "periodNumber": 1, "subjectId": w.Maths, "teacherId": w.Teacher1})
		require.Contains(t, []int{200, 201}, r.Code, r.Body.String())
		// Bad slots are refused by the service on every database, not only
		// by Postgres's CHECK constraint (found by the Postman run).
		for name, bad := range map[string]map[string]interface{}{
			"day 7":         {"dayOfWeek": 7, "periodNumber": 1},
			"day -1":        {"dayOfWeek": -1, "periodNumber": 1},
			"period 0":      {"dayOfWeek": 1, "periodNumber": 0},
			"bad time":      {"dayOfWeek": 1, "periodNumber": 2, "startTime": "9am"},
			"ends at start": {"dayOfWeek": 1, "periodNumber": 2, "startTime": "09:00", "endTime": "09:00"},
		} {
			bad["classId"], bad["subjectId"] = w.Class1, w.Maths
			require.Equal(t, 400, e.req("POST", base+"/timetable", P, bad).Code, name)
		}
		e.must(200, "GET", base+"/classes/"+w.Class1+"/timetable", w.Student1Tok, nil)
		e.must(201, "POST", base+"/homework", w.Teacher1Tok, map[string]string{"classId": w.Class1, "subjectId": w.Maths, "title": "Ex 1.1", "dueDate": "2026-07-15"})
		require.Equal(t, 403, e.req("POST", base+"/homework", w.Teacher1Tok, map[string]string{"classId": w.Class2, "subjectId": w.Science, "title": "X", "dueDate": "2026-07-15"}).Code)
		require.NotEmpty(t, listOf(t, e.must(200, "GET", base+"/classes/"+w.Class1+"/homework", w.Parent1Tok, nil)))

		lv := id(e.must(201, "POST", base+"/leave-requests", w.Parent1Tok, map[string]string{"userId": w.Student1, "fromDate": "2026-09-01", "toDate": "2026-09-02", "reason": "fever"}))
		e.must(200, "GET", base+"/leave-requests", P, nil)
		e.must(200, "POST", base+"/leave-requests/"+lv+"/review", P, map[string]string{"status": "APPROVED"})

		e.must(201, "POST", base+"/announcements", P, map[string]string{"title": "Holiday", "body": "School closed on Friday"})
		require.NotEmpty(t, listOf(t, e.must(200, "GET", base+"/announcements", w.Student1Tok, nil)))
		r = e.req("POST", base+"/teacher-attendance", P, map[string]string{"teacherUserId": w.Teacher1, "date": "2026-07-01", "status": "PRESENT"})
		require.Contains(t, []int{200, 201}, r.Code, r.Body.String())
		e.must(200, "GET", base+"/teacher-attendance", P, nil) // month-to-date default
		ta := base + "/teacher-attendance"
		require.Len(t, listOf(t, e.must(200, "GET", ta+"?from=2026-07-01&to=2026-07-01", P, nil)), 1, "to is inclusive")
		require.Len(t, listOf(t, e.must(200, "GET", ta+"?from=2026-06-01&to=2026-06-30", P, nil)), 0)
		require.Len(t, listOf(t, e.must(200, "GET", ta+"?from=2026-07-02&to=2026-07-31", P, nil)), 0)
		require.Equal(t, 400, e.req("GET", ta+"?from=1-7-2026", P, nil).Code)
		require.Equal(t, 400, e.req("GET", ta+"?from=2026-07-02&to=2026-07-01", P, nil).Code)
		e.must(201, "POST", base+"/promotions", P, map[string]interface{}{"studentUserId": w.Student2, "fromClassId": w.Class2, "toClassId": w.Class1})
		e.must(200, "GET", base+"/promotions", P, nil)
	})

	t.Run("fees", func(t *testing.T) {
		require.NotEmpty(t, listOf(t, e.must(200, "GET", base+"/fee-items", P, nil)))
		r := e.req("POST", base+"/student-fees/"+w.StudentFee+"/payments", P, map[string]interface{}{"amount": 5000, "method": "UPI"})
		require.Contains(t, []int{200, 201}, r.Code, r.Body.String())
		require.NotEmpty(t, listOf(t, e.must(200, "GET", base+"/students/"+w.Student1+"/fees", w.Parent1Tok, nil)))
	})

	t.Run("compliance (DPDP)", func(t *testing.T) {
		r := e.req("POST", base+"/consents", P, map[string]interface{}{"studentUserId": w.Student1, "consentType": "PHOTO", "granted": true})
		require.Contains(t, []int{200, 201}, r.Code, r.Body.String())
		e.must(200, "GET", base+"/students/"+w.Student1+"/consents", w.Parent1Tok, nil)
		e.must(200, "GET", base+"/students/"+w.Student1+"/export", P, nil)
		e.must(200, "PUT", base+"/retention-policy", P, map[string]int{"attendanceYears": 5, "examResultsYears": 10, "auditLogYears": 7})
		e.must(200, "GET", base+"/retention-policy", P, nil)
	})

	t.Run("analytics and audit", func(t *testing.T) {
		e.must(200, "GET", base+"/analytics/dashboard", P, nil)
		require.NotEmpty(t, listOf(t, e.must(200, "GET", base+"/audit-logs", P, nil)))
		require.Equal(t, 403, e.req("GET", base+"/audit-logs", w.Teacher1Tok, nil).Code)
	})

	t.Run("self service", func(t *testing.T) {
		e.must(200, "GET", "/v1/auth/me", w.Student1Tok, nil)
		e.must(200, "GET", "/v1/auth/mfa/status", w.Student1Tok, nil)
		e.must(204, "POST", "/v1/auth/password/change", w.Student1Tok, map[string]string{"currentPassword": testPass, "newPassword": "Changed#Pass2026"})
		require.Equal(t, 401, e.req("GET", "/v1/auth/me", w.Student1Tok, nil).Code, "password change revokes old sessions")
	})

	t.Run("admin can delete a school", func(t *testing.T) {
		require.Equal(t, 403, e.req("DELETE", "/v1/schools/"+b.SchoolID, b.PrincipalTok, nil).Code)
		e.must(204, "DELETE", "/v1/schools/"+b.SchoolID, e.admin, nil)
	})
}
