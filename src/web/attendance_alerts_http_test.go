package web

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// istToday is today's date as the school sees it.
func istToday(days int) string {
	return time.Now().In(time.FixedZone("IST", 5*3600+1800)).AddDate(0, 0, days).Format("2006-01-02")
}

func (e *testEnv) inboxKinds(base, tok string) []string {
	e.t.Helper()
	out := []string{}
	for _, n := range e.must(200, "GET", base+"/me/notifications", tok, nil).m()["notifications"].([]interface{}) {
		out = append(out, n.(map[string]interface{})["kind"].(string))
	}
	return out
}

func absenceMails(e *testEnv, to string) int64 {
	return e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", to, "%absent%")
}

func TestAbsenceAlertsReachOnlyTheFamily(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("ABS")
	other := e.seedSchool("ABS2")
	base := "/v1/schools/" + w.SchoolID
	today := istToday(0)
	bulk := func(tok string, s1, s3 string) int {
		return e.req("POST", base+"/attendance/bulk", tok, map[string]interface{}{
			"classId": w.Class1, "date": today,
			"entries": []map[string]string{{"studentId": w.Student1, "status": s1}, {"studentId": w.Student3, "status": s3}},
		}).Code
	}

	// Wrong role and another school cannot mark, and so trigger nothing.
	require.Equal(t, 403, bulk(w.Parent1Tok, "ABSENT", "ABSENT"))
	require.Equal(t, 403, bulk(w.Teacher2Tok, "ABSENT", "ABSENT")) // teaches Class2 only
	require.Equal(t, 403, bulk(other.PrincipalTok, "ABSENT", "ABSENT"))
	require.EqualValues(t, 0, absenceMails(e, "p1@abs.test"))

	// The class teacher marks Student1 absent, Student3 present.
	require.Equal(t, 201, bulk(w.Teacher1Tok, "ABSENT", "PRESENT"))
	require.EqualValues(t, 1, absenceMails(e, "p1@abs.test"))
	require.EqualValues(t, 0, absenceMails(e, "p3@abs.test"))
	inbox := e.must(200, "GET", base+"/me/notifications", w.Parent1Tok, nil).m()
	require.EqualValues(t, 1, inbox["unread"])
	n := inbox["notifications"].([]interface{})[0].(map[string]interface{})
	require.Equal(t, model.NotifyAbsent, n["kind"])
	require.Equal(t, "STUDENT_ATTENDANCE", n["linkType"])
	require.Equal(t, w.Student1, n["linkId"])
	require.Contains(t, n["title"], "Stu was marked absent")
	require.NotContains(t, n["body"], "Three", "never names another family's child")
	require.Empty(t, e.inboxKinds(base, w.Parent3Tok))
	require.Empty(t, e.inboxKinds(base, w.Teacher1Tok))
	require.Empty(t, e.inboxKinds("/v1/schools/"+other.SchoolID, other.Parent1Tok))

	// Saving the same register again sends nothing more.
	require.Equal(t, 201, bulk(w.Teacher1Tok, "ABSENT", "PRESENT"))
	require.EqualValues(t, 1, absenceMails(e, "p1@abs.test"))
	require.Equal(t, []string{model.NotifyAbsent}, e.inboxKinds(base, w.Parent1Tok))

	// Correcting the mark sends a correction (single-mark route this time).
	e.must(201, "POST", base+"/attendance", w.Teacher1Tok, map[string]string{
		"studentId": w.Student1, "classId": w.Class1, "date": today, "status": "LATE"})
	require.Equal(t, []string{model.NotifyAbsenceCorrected, model.NotifyAbsent}, e.inboxKinds(base, w.Parent1Tok))
	require.EqualValues(t, 1, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "p1@abs.test", "%Correction%"))
	// Late to late: nothing new.
	e.must(201, "POST", base+"/attendance", w.Teacher1Tok, map[string]string{
		"studentId": w.Student1, "classId": w.Class1, "date": today, "status": "LATE"})
	require.Len(t, e.inboxKinds(base, w.Parent1Tok), 2)
}

func TestAbsenceAlertsSkipOldFuturePeriodAndLeave(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("ABL")
	base := "/v1/schools/" + w.SchoolID
	mark := func(student, date string, extra map[string]string) {
		body := map[string]string{"studentId": student, "classId": w.Class1, "date": date, "status": "ABSENT"}
		for k, v := range extra {
			body[k] = v
		}
		e.must(201, "POST", base+"/attendance", w.Teacher1Tok, body)
	}

	// Old and future dates: teachers are refused (3-day window); the
	// principal may fill in an old register, and that sends no alert.
	for _, d := range []string{istToday(-10), istToday(-4), istToday(1)} {
		require.Equal(t, 403, e.req("POST", base+"/attendance", w.Teacher1Tok, map[string]string{
			"studentId": w.Student1, "classId": w.Class1, "date": d, "status": "ABSENT"}).Code, d)
	}
	for _, d := range []string{istToday(-10), istToday(1)} {
		e.must(201, "POST", base+"/attendance", w.PrincipalTok, map[string]string{
			"studentId": w.Student1, "classId": w.Class1, "date": d, "status": "ABSENT"})
	}
	mark(w.Student1, istToday(0), map[string]string{"subjectId": w.Maths}) // one period only
	require.Empty(t, e.inboxKinds(base, w.Parent1Tok))
	require.EqualValues(t, 0, absenceMails(e, "p1@abl.test"))

	// Two days ago is still recent enough.
	mark(w.Student1, istToday(-2), nil)
	require.Equal(t, []string{model.NotifyAbsent}, e.inboxKinds(base, w.Parent1Tok))

	// Approved leave covering today: the family asked for it, no alert and
	// no correction afterwards.
	lv := e.must(201, "POST", base+"/leave-requests", w.Parent3Tok, map[string]string{
		"userId": w.Student3, "userType": "STUDENT", "fromDate": istToday(0), "toDate": istToday(1), "reason": "wedding"}).m()["id"].(string)
	e.must(200, "POST", base+"/leave-requests/"+lv+"/review", w.PrincipalTok, map[string]string{"status": "APPROVED"})
	mark(w.Student3, istToday(0), nil)
	e.must(201, "POST", base+"/attendance", w.Teacher1Tok, map[string]string{
		"studentId": w.Student3, "classId": w.Class1, "date": istToday(0), "status": "PRESENT"})
	require.Empty(t, e.inboxKinds(base, w.Parent3Tok))
	require.EqualValues(t, 0, absenceMails(e, "p3@abl.test"))
}

func TestAbsenceAlertsRespectCourtOrderBlocks(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("ABC")
	base := "/v1/schools/" + w.SchoolID
	e.must(201, "POST", base+"/students/"+w.Student3+"/parent-blocks", w.PrincipalTok, map[string]string{
		"parentUserId": w.Parent3, "reason": "Family court order", "orderReference": "FC/2026/9"})
	e.must(201, "POST", base+"/attendance", w.Teacher1Tok, map[string]string{
		"studentId": w.Student3, "classId": w.Class1, "date": istToday(0), "status": "ABSENT"})
	require.Empty(t, e.inboxKinds(base, w.Parent3Tok))
	require.EqualValues(t, 0, e.count(&model.NotificationOutbox{}, "recipient = ?", "p3@abc.test"))
}
