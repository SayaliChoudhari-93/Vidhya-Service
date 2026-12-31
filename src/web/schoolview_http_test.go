package web

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestTimetableEditDeleteAndSchoolView: the office changes and removes a
// period and sees the whole school's week; never another school's periods.
func TestTimetableEditDeleteAndSchoolView(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("TTE")
	other := e.seedSchool("TTF")
	base := "/v1/schools/" + w.SchoolID

	var s1, s2 struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/timetable", w.PrincipalTok, map[string]interface{}{
		"classId": w.Class1, "subjectId": w.Maths, "teacherId": w.Teacher1, "dayOfWeek": 1, "periodNumber": 1, "startTime": "09:00", "endTime": "09:40"}).json(&s1)
	e.must(201, "POST", base+"/timetable", w.PrincipalTok, map[string]interface{}{
		"classId": w.Class2, "subjectId": w.Science, "teacherId": w.Teacher2, "dayOfWeek": 1, "periodNumber": 2}).json(&s2)
	e.must(201, "POST", base+"/timetable", w.PrincipalTok, map[string]interface{}{
		"classId": w.Class1, "subjectId": w.Science, "dayOfWeek": 1, "periodNumber": 2})

	// Moving onto a period the division already uses clashes.
	require.Equal(t, 409, e.req("PUT", base+"/timetable/"+s1.ID, w.PrincipalTok, map[string]int{"periodNumber": 2}).Code)
	require.Equal(t, 400, e.req("PUT", base+"/timetable/"+s1.ID, w.PrincipalTok, map[string]int{"dayOfWeek": 9}).Code)
	require.Equal(t, 400, e.req("PUT", base+"/timetable/"+s1.ID, w.PrincipalTok, map[string]string{"startTime": "10:00", "endTime": "09:00"}).Code)
	got := e.must(200, "PUT", base+"/timetable/"+s1.ID, w.PrincipalTok, map[string]interface{}{"periodNumber": 3, "teacherId": ""}).m()
	require.EqualValues(t, 3, got["periodNumber"])
	require.Nil(t, got["teacherId"])
	// Another school's subject or teacher cannot be put on the timetable.
	require.Equal(t, 404, e.req("PUT", base+"/timetable/"+s1.ID, w.PrincipalTok, map[string]string{"subjectId": other.Maths}).Code)

	week := e.must(200, "GET", base+"/timetable?dayOfWeek=1", w.PrincipalTok, nil).list()
	require.Len(t, week, 3)
	// By period, then division: period 2 of 10-A and 10-B, then period 3.
	require.Equal(t, "10-A", week[0]["className"])
	require.Equal(t, "10-B", week[1]["className"])
	require.Equal(t, "Science", week[1]["subjectName"])
	require.Equal(t, "Tea Two", week[1]["teacherName"])
	require.EqualValues(t, 3, week[2]["periodNumber"])
	require.Len(t, e.must(200, "GET", base+"/timetable?teacherId="+w.Teacher2, w.PrincipalTok, nil).list(), 1)
	require.Empty(t, e.must(200, "GET", base+"/timetable?dayOfWeek=3", w.PrincipalTok, nil).list())
	require.Equal(t, 400, e.req("GET", base+"/timetable?dayOfWeek=8", w.PrincipalTok, nil).Code)

	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.Equal(t, 403, e.req("GET", base+"/timetable", tok, nil).Code)
		require.Equal(t, 403, e.req("PUT", base+"/timetable/"+s1.ID, tok, map[string]int{"periodNumber": 5}).Code)
		require.Equal(t, 403, e.req("DELETE", base+"/timetable/"+s1.ID, tok, nil).Code)
	}
	ob := "/v1/schools/" + other.SchoolID
	require.Equal(t, 404, e.req("PUT", ob+"/timetable/"+s1.ID, other.PrincipalTok, map[string]int{"periodNumber": 5}).Code)
	require.Equal(t, 404, e.req("DELETE", ob+"/timetable/"+s1.ID, other.PrincipalTok, nil).Code)
	require.Empty(t, e.must(200, "GET", ob+"/timetable", other.PrincipalTok, nil).list())

	e.must(204, "DELETE", base+"/timetable/"+s1.ID, w.PrincipalTok, nil)
	require.Equal(t, 404, e.req("DELETE", base+"/timetable/"+s1.ID, w.PrincipalTok, nil).Code)
	require.Len(t, e.must(200, "GET", base+"/timetable", w.PrincipalTok, nil).list(), 2)
}

// TestSchoolExamCalendar: every division's exams, by date and division.
func TestSchoolExamCalendar(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("SEC")
	other := e.seedSchool("SED")
	base := "/v1/schools/" + w.SchoolID
	e.must(201, "POST", base+"/exams", w.PrincipalTok, map[string]interface{}{
		"name": "Unit 2", "classId": w.Class2, "subjectId": w.Science, "examType": "UNIT_TEST", "examDate": "2026-08-20", "maxMarks": 50})

	all := e.must(200, "GET", base+"/exams", w.PrincipalTok, nil).list()
	require.Len(t, all, 2)
	require.Equal(t, "10-A", all[0]["className"])
	require.Equal(t, "Mathematics", all[0]["subjectName"])
	aug := e.must(200, "GET", base+"/exams?from=2026-08-01&to=2026-08-31", w.PrincipalTok, nil).list()
	require.Len(t, aug, 1)
	require.Equal(t, "Unit 2", aug[0]["name"])
	require.Len(t, e.must(200, "GET", base+"/exams?to=2026-07-10", w.PrincipalTok, nil).list(), 1)
	require.Len(t, e.must(200, "GET", base+"/exams?classId="+w.Class1, w.PrincipalTok, nil).list(), 1)
	require.Equal(t, 400, e.req("GET", base+"/exams?from=10-08-2026", w.PrincipalTok, nil).Code)
	require.Equal(t, 400, e.req("GET", base+"/exams?from=2026-09-01&to=2026-08-01", w.PrincipalTok, nil).Code)

	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.Equal(t, 403, e.req("GET", base+"/exams", tok, nil).Code)
	}
	require.Equal(t, 403, e.req("GET", base+"/exams", other.PrincipalTok, nil).Code)
	require.Equal(t, 404, e.req("GET", base+"/exams?classId="+other.Class1, w.PrincipalTok, nil).Code)
}

// TestMonthlyAttendanceRegister: a division's month, one row per student;
// a teacher sees only divisions they teach.
func TestMonthlyAttendanceRegister(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("MAR")
	other := e.seedSchool("MAS")
	base := "/v1/schools/" + w.SchoolID
	// The seed marked Student1 PRESENT on 2026-07-01.
	// Old dates: only the principal may fill them in.
	e.must(201, "POST", base+"/attendance", w.PrincipalTok, map[string]string{
		"studentId": w.Student1, "classId": w.Class1, "date": "2026-07-02", "status": "ABSENT"})
	e.must(201, "POST", base+"/attendance", w.PrincipalTok, map[string]string{
		"studentId": w.Student1, "classId": w.Class1, "date": "2026-07-03", "status": "LATE"})

	reg := e.must(200, "GET", base+"/classes/"+w.Class1+"/attendance-register?month=2026-07", w.Teacher1Tok, nil).m()
	require.EqualValues(t, 31, reg["daysInMonth"])
	require.Equal(t, []interface{}{1.0, 2.0, 3.0}, reg["markedDays"])
	rows := reg["students"].([]interface{})
	require.Len(t, rows, 1)
	row := rows[0].(map[string]interface{})
	require.Equal(t, w.Student1, row["studentId"])
	require.Equal(t, "Stu BMAR", row["name"])
	require.EqualValues(t, 1, row["present"])
	require.EqualValues(t, 1, row["absent"])
	require.EqualValues(t, 1, row["late"])
	require.Equal(t, "ABSENT", row["days"].(map[string]interface{})["2"])

	empty := e.must(200, "GET", base+"/classes/"+w.Class1+"/attendance-register?month=2026-08", w.PrincipalTok, nil).m()
	require.Empty(t, empty["markedDays"])
	require.EqualValues(t, 31, empty["daysInMonth"])
	require.Equal(t, 400, e.req("GET", base+"/classes/"+w.Class1+"/attendance-register", w.PrincipalTok, nil).Code)
	require.Equal(t, 400, e.req("GET", base+"/classes/"+w.Class1+"/attendance-register?month=July", w.PrincipalTok, nil).Code)

	// Teacher1 does not teach Class2; parents, students, accountants never.
	require.Equal(t, 403, e.req("GET", base+"/classes/"+w.Class2+"/attendance-register?month=2026-07", w.Teacher1Tok, nil).Code)
	for _, tok := range []string{w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.Equal(t, 403, e.req("GET", base+"/classes/"+w.Class1+"/attendance-register?month=2026-07", tok, nil).Code)
	}
	require.Equal(t, 404, e.req("GET", base+"/classes/"+other.Class1+"/attendance-register?month=2026-07", w.PrincipalTok, nil).Code)
	require.Equal(t, 403, e.req("GET", base+"/classes/"+w.Class1+"/attendance-register?month=2026-07", other.PrincipalTok, nil).Code)
}

// TestSchoolTrends: attendance and collections by month, office only.
func TestSchoolTrends(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("STR")
	other := e.seedSchool("STS")
	base := "/v1/schools/" + w.SchoolID
	today := time.Now().UTC().Format("2006-01-02")
	e.must(201, "POST", base+"/attendance", w.Teacher1Tok, map[string]string{
		"studentId": w.Student1, "classId": w.Class1, "date": today, "status": "ABSENT"})
	e.must(201, "POST", base+"/students/"+w.Student1+"/payments", w.AccountantTok, map[string]interface{}{"amount": 1000, "mode": "CASH"})

	rows := e.must(200, "GET", base+"/analytics/trends?months=3", w.PrincipalTok, nil).list()
	require.Len(t, rows, 3)
	last := rows[2]
	require.Equal(t, today[:7], last["month"])
	require.EqualValues(t, 0, last["attendancePercent"])
	require.EqualValues(t, 1, last["attendanceMarks"])
	require.EqualValues(t, 1000, last["feesCollected"])
	require.EqualValues(t, 1, last["payments"])
	require.Len(t, e.must(200, "GET", base+"/analytics/trends", w.PrincipalTok, nil).list(), 6)
	require.Equal(t, 400, e.req("GET", base+"/analytics/trends?months=13", w.PrincipalTok, nil).Code)
	require.Equal(t, 400, e.req("GET", base+"/analytics/trends?months=x", w.PrincipalTok, nil).Code)

	// The other school's figures are its own.
	theirs := e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/analytics/trends?months=1", other.PrincipalTok, nil).list()
	require.EqualValues(t, 0, theirs[0]["payments"])
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok, other.PrincipalTok} {
		require.Equal(t, 403, e.req("GET", base+"/analytics/trends", tok, nil).Code)
	}
}
