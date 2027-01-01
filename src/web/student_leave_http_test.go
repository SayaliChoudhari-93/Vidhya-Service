package web

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// A student asks for leave; their class teacher (or the principal)
// approves it; those school days read LEAVE in the register, marking the
// roll later keeps LEAVE instead of ABSENT, and taking the approval back
// turns them into absences again. Only the class teacher of the student's
// division may review it among teachers; other schools and roles may not.
func TestStudentLeaveApprovedByClassTeacherShowsInRegister(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("SLV")
	other := e.seedSchool("SLV2")
	base := "/v1/schools/" + w.SchoolID

	day := func(off int) string { return istToday(off) }
	isSunday := func(d string) bool { t, _ := time.Parse("2006-01-02", d); return t.Weekday() == time.Sunday }
	d0 := day(-1)
	if isSunday(d0) {
		d0 = day(-2)
	}
	to := day(4)
	status := func(d string) string {
		var a model.Attendance
		at, _ := time.Parse("2006-01-02", d)
		if err := e.a.DB.Where("student_id = ? AND date = ? AND subject_id IS NULL", w.Student1, at).First(&a).Error; err != nil {
			return ""
		}
		return string(a.Status)
	}
	roll := func(d, st string) string {
		var out []map[string]interface{}
		e.must(201, "POST", base+"/attendance/bulk", w.Teacher1Tok, map[string]interface{}{
			"classId": w.Class1, "date": d, "entries": []map[string]string{{"studentId": w.Student1, "status": st}},
		}).json(&out)
		return out[0]["status"].(string)
	}

	// The class teacher marked the student absent before the leave came in.
	require.Equal(t, "ABSENT", roll(d0, "ABSENT"))

	// The student asks for leave.
	var lr map[string]interface{}
	e.must(201, "POST", base+"/leave-requests", w.Student1Tok, map[string]string{"fromDate": d0, "toDate": to, "reason": "Family wedding"}).json(&lr)
	id := lr["id"].(string)
	list := base + "/me/class-leave-requests"
	review := list + "/" + id + "/review"

	// Not the class teacher of the student's division: not listed, not found.
	require.Empty(t, e.must(200, "GET", list, w.Teacher2Tok, nil).list())
	e.must(404, "POST", review, w.Teacher2Tok, map[string]string{"status": "APPROVED"})
	// Other roles and another school may not.
	e.must(403, "GET", list, w.Student1Tok, nil)
	e.must(403, "GET", list, w.Parent1Tok, nil)
	e.must(403, "POST", review, w.Parent1Tok, map[string]string{"status": "APPROVED"})
	e.must(403, "POST", review, w.Student1Tok, map[string]string{"status": "APPROVED"})
	e.must(403, "GET", list, other.Teacher1Tok, nil)
	e.must(403, "POST", review, other.Teacher1Tok, map[string]string{"status": "APPROVED"})
	e.must(404, "POST", "/v1/schools/"+other.SchoolID+"/me/class-leave-requests/"+id+"/review", other.Teacher1Tok, map[string]string{"status": "APPROVED"})
	require.Equal(t, "ABSENT", status(d0), "nothing changed")

	// The class teacher sees it, with the student's name, and approves it.
	rows := e.must(200, "GET", list+"?status=PENDING", w.Teacher1Tok, nil).list()
	require.Len(t, rows, 1)
	require.NotEmpty(t, rows[0]["userName"])
	e.must(400, "POST", review, w.Teacher1Tok, map[string]string{"status": "MAYBE"})
	e.must(200, "POST", review, w.Teacher1Tok, map[string]string{"status": "APPROVED"})

	// Every school day of the leave reads LEAVE; Sundays have no mark.
	for i := -2; i <= 4; i++ {
		d := day(i)
		if d < d0 || d > to {
			continue
		}
		if isSunday(d) {
			require.Empty(t, status(d), d)
		} else {
			require.Equal(t, "LEAVE", status(d), d)
		}
	}
	// Marking the roll later keeps LEAVE for an absence, but a student who
	// came after all is marked present.
	require.Equal(t, "LEAVE", roll(d0, "ABSENT"))
	var sum map[string]interface{}
	e.must(200, "GET", base+"/students/"+w.Student1+"/attendance/summary?from="+d0+"&to="+d0, w.Teacher1Tok, nil).json(&sum)
	require.EqualValues(t, 1, sum["leaveDays"])
	require.Equal(t, "PRESENT", roll(d0, "PRESENT"))
	require.Equal(t, "LEAVE", roll(d0, "ABSENT"))
	// The student and parent see it approved.
	mine := e.must(200, "GET", base+"/me/leave-requests", w.Student1Tok, nil).list()
	require.Equal(t, "APPROVED", mine[0]["status"])

	// Taken back: past days are absences again, later ones are cleared.
	e.must(200, "POST", review, w.Teacher1Tok, map[string]string{"status": "REJECTED"})
	require.Equal(t, "ABSENT", status(d0))
	future := day(3)
	if !isSunday(future) {
		require.Empty(t, status(future))
	}
	require.EqualValues(t, 0, e.count(&model.Attendance{}, "student_id = ? AND status = ? AND date > ?", w.Student1, "LEAVE", func() time.Time { t, _ := time.Parse("2006-01-02", day(0)); return t }()))

	// The principal's approval marks the register the same way.
	e.must(200, "POST", base+"/leave-requests/"+id+"/review", w.PrincipalTok, map[string]string{"status": "APPROVED"})
	require.Equal(t, "LEAVE", status(d0))
	if !isSunday(future) {
		require.Equal(t, "LEAVE", status(future))
	}
}
