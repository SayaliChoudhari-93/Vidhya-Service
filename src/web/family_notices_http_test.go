package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
)

// mails counts the emails queued to one address whose subject contains s.
func mails(e *testEnv, to, s string) int64 {
	return e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", to, "%"+s+"%")
}

func countKind(kinds []string, kind string) int {
	n := 0
	for _, k := range kinds {
		if k == kind {
			n++
		}
	}
	return n
}

// A child absent three school days in a row (the school's absenceAlertDays)
// gets the stronger message; a day of approved leave breaks the run.
func TestAbsentSeveralDaysInARowTellsParents(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("STK")
	base := "/v1/schools/" + w.SchoolID
	mark := func(student, date string) {
		e.must(201, "POST", base+"/attendance", w.Teacher1Tok, map[string]string{
			"studentId": student, "classId": w.Class1, "date": date, "status": "ABSENT"})
	}
	mark(w.Student1, istToday(-2))
	mark(w.Student1, istToday(-1))
	kinds := e.inboxKinds(base, w.Parent1Tok)
	require.Equal(t, 2, countKind(kinds, model.NotifyAbsent))
	require.Zero(t, countKind(kinds, model.NotifyAbsentStreak), "two days is below the threshold of 3")

	mark(w.Student1, istToday(0))
	kinds = e.inboxKinds(base, w.Parent1Tok)
	require.Equal(t, 1, countKind(kinds, model.NotifyAbsentStreak))
	require.EqualValues(t, 1, mails(e, "p1@stk.test", "3 school days in a row"))
	inbox := e.must(200, "GET", base+"/me/notifications", w.Parent1Tok, nil).m()["notifications"].([]interface{})
	found := false
	for _, n := range inbox {
		m := n.(map[string]interface{})
		if m["kind"] == model.NotifyAbsentStreak {
			found = true
			require.Contains(t, m["title"], "Stu has been absent 3 school days in a row")
			require.Contains(t, m["body"], "contact the school")
		}
	}
	require.True(t, found)

	// Student3: absent two days ago, on approved leave yesterday, absent
	// today. The leave day breaks the run: an ordinary absence notice only.
	lv := e.must(201, "POST", base+"/leave-requests", w.Parent3Tok, map[string]string{
		"userId": w.Student3, "userType": "STUDENT", "fromDate": istToday(-1), "toDate": istToday(-1), "reason": "doctor"}).m()["id"].(string)
	e.must(200, "POST", base+"/leave-requests/"+lv+"/review", w.PrincipalTok, map[string]string{"status": "APPROVED"})
	mark(w.Student3, istToday(-2))
	mark(w.Student3, istToday(-1))
	mark(w.Student3, istToday(0))
	kinds = e.inboxKinds(base, w.Parent3Tok)
	require.Zero(t, countKind(kinds, model.NotifyAbsentStreak))
	require.Equal(t, 2, countKind(kinds, model.NotifyAbsent))

	// The school can raise the threshold; then three days is not a streak.
	other := e.seedPTM("STL")
	ob := "/v1/schools/" + other.SchoolID
	e.must(200, "PUT", ob+"/settings", other.PrincipalTok, map[string]interface{}{"absenceAlertDays": 5})
	for _, d := range []int{-2, -1, 0} {
		e.must(201, "POST", ob+"/attendance", other.Teacher1Tok, map[string]string{
			"studentId": other.Student1, "classId": other.Class1, "date": istToday(d), "status": "ABSENT"})
	}
	require.Zero(t, countKind(e.inboxKinds(ob, other.Parent1Tok), model.NotifyAbsentStreak))
}

// Fees: a receipt notice on payment, a notice on reversal, a reminder 3
// days before the due date, and an overdue notice the day after; each
// reminder once. Only the child's own family.
func TestFeeNoticesToParents(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("FEN")
	other := e.seedSchool("FEN2")
	base := "/v1/schools/" + w.SchoolID

	// Payment: Parent1 is told, with the receipt number; Parent3 is not.
	pay := e.must(201, "POST", base+"/students/"+w.Student1+"/payments", w.AccountantTok,
		map[string]interface{}{"amount": 2000, "mode": "UPI", "reference": "UPI123"}).m()
	receipt := pay["receiptNo"].(string)
	require.Equal(t, []string{model.NotifyFeePaid}, e.inboxKinds(base, w.Parent1Tok))
	n := e.must(200, "GET", base+"/me/notifications", w.Parent1Tok, nil).m()["notifications"].([]interface{})[0].(map[string]interface{})
	require.Contains(t, n["title"], "Payment received for Stu: ₹2000.00")
	require.Contains(t, n["body"], receipt)
	require.Equal(t, "FEE_PAYMENT", n["linkType"])
	require.EqualValues(t, 1, mails(e, "p1@fen.test", "Payment received"))
	require.Empty(t, e.inboxKinds(base, w.Parent3Tok))

	// Wrong role cannot collect, so nothing is sent.
	require.Equal(t, 403, e.req("POST", base+"/students/"+w.Student1+"/payments", w.Parent1Tok, map[string]interface{}{"amount": 10}).Code)
	require.Equal(t, 403, e.req("POST", base+"/students/"+w.Student1+"/payments", other.AccountantTok, map[string]interface{}{"amount": 10}).Code)
	require.Len(t, e.inboxKinds(base, w.Parent1Tok), 1)

	// Reversal: told with the reason.
	e.must(200, "POST", base+"/payments/"+pay["id"].(string)+"/reverse", w.PrincipalTok, map[string]string{"reason": "UPI payment failed at the bank"})
	kinds := e.inboxKinds(base, w.Parent1Tok)
	require.Equal(t, model.NotifyFeeReversed, kinds[0])
	require.EqualValues(t, 1, mails(e, "p1@fen.test", "Payment reversed"))

	// Reminders. Instalments for Student3 due in 3 days and yesterday.
	today := daily.Today(time.Now())
	soon, late := today.AddDate(0, 0, 3).Format("2006-01-02"), today.AddDate(0, 0, -1).Format("2006-01-02")
	e.must(201, "POST", base+"/student-fees", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student3, "feeItemId": w.FeeItem, "amountDue": 1500, "dueDate": soon})
	e.must(201, "POST", base+"/student-fees", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student3, "feeItemId": w.FeeItem, "amountDue": 900, "dueDate": late})
	told, err := e.a.FeesService.SendSchoolReminders(context.Background(), w.SchoolID, today)
	require.NoError(t, err)
	require.Equal(t, 2, told)
	kinds = e.inboxKinds(base, w.Parent3Tok)
	require.ElementsMatch(t, []string{model.NotifyFeeDueSoon, model.NotifyFeeOverdue}, kinds)
	for _, x := range e.must(200, "GET", base+"/me/notifications", w.Parent3Tok, nil).m()["notifications"].([]interface{}) {
		m := x.(map[string]interface{})
		if m["kind"] == model.NotifyFeeDueSoon {
			require.Contains(t, m["title"], "₹1500.00")
			require.Contains(t, m["body"], "late fee")
		} else {
			require.Contains(t, m["title"], "overdue")
			require.Contains(t, m["body"], "already paid")
		}
	}
	require.EqualValues(t, 1, mails(e, "p3@fen.test", "due on"))
	require.EqualValues(t, 1, mails(e, "p3@fen.test", "overdue"))
	// Parent1's Student1 has no instalment due on those days.
	require.Zero(t, countKind(e.inboxKinds(base, w.Parent1Tok), model.NotifyFeeDueSoon))

	// Running again the same day (a restart) sends nothing more.
	told, err = e.a.FeesService.SendSchoolReminders(context.Background(), w.SchoolID, today)
	require.NoError(t, err)
	require.Zero(t, told)
	require.Len(t, e.inboxKinds(base, w.Parent3Tok), 2)
	// The other school's families are never told about this school's fees.
	require.Empty(t, e.inboxKinds("/v1/schools/"+other.SchoolID, other.Parent1Tok))
}

// Holidays at short notice (next 30 days) reach every parent; far-off ones
// do not; moving and cancelling are told too.
func TestHolidayNoticesToParents(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("HOL")
	other := e.seedSchool("HOL2")
	base := "/v1/schools/" + w.SchoolID
	near, far := istToday(5), istToday(90)

	require.Equal(t, 403, e.req("POST", base+"/holidays", w.Parent1Tok, map[string]string{"name": "X", "date": near}).Code)
	require.Equal(t, 403, e.req("POST", base+"/holidays", other.PrincipalTok, map[string]string{"name": "X", "date": near}).Code)

	e.must(201, "POST", base+"/holidays", w.PrincipalTok, map[string]string{"name": "Annual day", "date": far})
	require.Empty(t, e.inboxKinds(base, w.Parent1Tok), "a holiday 90 days away is only in the calendar")

	h := e.must(201, "POST", base+"/holidays", w.PrincipalTok, map[string]string{"name": "Water supply repair", "date": near}).m()["id"].(string)
	for _, tok := range []string{w.Parent1Tok, w.Parent3Tok} {
		require.Equal(t, []string{model.NotifyHoliday}, e.inboxKinds(base, tok))
	}
	require.EqualValues(t, 1, mails(e, "p1@hol.test", "School closed"))
	require.Empty(t, e.inboxKinds("/v1/schools/"+other.SchoolID, other.Parent1Tok))

	// Renaming without moving tells nobody; moving does.
	e.must(200, "PUT", base+"/holidays/"+h, w.PrincipalTok, map[string]string{"name": "Water tank repair"})
	require.Len(t, e.inboxKinds(base, w.Parent1Tok), 1)
	e.must(200, "PUT", base+"/holidays/"+h, w.PrincipalTok, map[string]string{"date": istToday(6)})
	require.Equal(t, model.NotifyHolidayChanged, e.inboxKinds(base, w.Parent1Tok)[0])

	// Cancelling.
	e.must(204, "DELETE", base+"/holidays/"+h, w.PrincipalTok, nil)
	require.Equal(t, model.NotifyHolidayCancelled, e.inboxKinds(base, w.Parent1Tok)[0])
	require.EqualValues(t, 1, mails(e, "p1@hol.test", "School open"))
}

// Every announcement reaches its audience's parents in the app; email
// stays optional.
func TestAnnouncementsReachParentsInTheApp(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("ANN")
	base := "/v1/schools/" + w.SchoolID
	// Student2 (Class2) gets a parent too.
	p2 := e.must(201, "POST", base+"/parents", w.PrincipalTok, map[string]string{
		"firstName": "Par", "lastName": "Two", "email": "p2@ann.test", "phone": nextPhone(), "password": testPass}).m()["id"].(string)
	e.must(201, "POST", base+"/parents/"+p2+"/children/"+w.Student2, w.PrincipalTok, nil)
	p2Tok := e.tokenFor(p2)

	res := e.must(201, "POST", base+"/announcements", w.PrincipalTok, map[string]interface{}{
		"title": "Early closure on Friday", "body": "School closes at 11:30 on Friday for the staff meeting.", "classId": w.Class1}).m()
	require.EqualValues(t, 2, res["parentsNotified"])
	require.EqualValues(t, 0, res["emailsQueued"], "email is still the publisher's choice")
	require.Zero(t, e.count(&model.NotificationOutbox{}, "subject LIKE ?", "%Early closure%"))
	require.Equal(t, []string{model.NotifyAnnouncement}, e.inboxKinds(base, w.Parent1Tok))
	require.Equal(t, []string{model.NotifyAnnouncement}, e.inboxKinds(base, w.Parent3Tok))
	require.Empty(t, e.inboxKinds(base, p2Tok), "Class2's parent is not in Class1's audience")

	// A whole-school announcement reaches everyone.
	res = e.must(201, "POST", base+"/announcements", w.PrincipalTok, map[string]interface{}{
		"title": "Winter timings", "body": "From Monday school starts at 9:00."}).m()
	require.EqualValues(t, 3, res["parentsNotified"])
	require.Equal(t, []string{model.NotifyAnnouncement}, e.inboxKinds(base, p2Tok))

	// A parent barred by a court order is not reached through that child.
	e.must(201, "POST", base+"/students/"+w.Student3+"/parent-blocks", w.PrincipalTok, map[string]string{
		"parentUserId": w.Parent3, "reason": "Family court order", "orderReference": "FC/2026/11"})
	res = e.must(201, "POST", base+"/announcements", w.PrincipalTok, map[string]interface{}{
		"title": "Class 10A trip", "body": "Permission slips by Thursday.", "classId": w.Class1}).m()
	require.EqualValues(t, 1, res["parentsNotified"])
	require.Len(t, e.inboxKinds(base, w.Parent3Tok), 2)
}

// A family concern is a two-way thread: only the child's parents, the
// class teacher, the teacher who raised it and the principal see it.
func TestFamilyConcernThread(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("FAM")
	other := e.seedSchool("FAM2")
	base := "/v1/schools/" + w.SchoolID
	raise := func(tok, student string, body map[string]string) resp {
		return e.req("POST", base+"/students/"+student+"/family-concerns", tok, body)
	}
	good := map[string]string{"topic": "wellbeing", "subject": "Anxious about the maths test", "message": "Stu cried before school today, worried about the maths test."}

	// Who may raise about Student1 (Class1, class teacher Teacher1).
	require.Equal(t, 403, raise(w.Parent3Tok, w.Student1, good).Code, "not their child")
	require.Equal(t, 403, raise(w.Teacher2Tok, w.Student1, good).Code, "does not teach Class1")
	require.Equal(t, 403, raise(w.Student1Tok, w.Student1, good).Code, "students use the complaint box")
	require.Equal(t, 403, raise(w.AccountantTok, w.Student1, good).Code)
	require.Equal(t, 403, raise(other.PrincipalTok, w.Student1, good).Code)
	require.Equal(t, 400, raise(w.Parent1Tok, w.Student1, map[string]string{"topic": "MONEY", "subject": "abc", "message": "hello"}).Code)
	require.Equal(t, 400, raise(w.Parent1Tok, w.Student1, map[string]string{"subject": "ab", "message": "hello"}).Code)
	require.Equal(t, 400, raise(w.Parent1Tok, w.Student1, map[string]string{"subject": "abc", "message": strings.Repeat("x", 4001)}).Code)

	// The parent raises: the class teacher and the principal are told.
	c := raise(w.Parent1Tok, w.Student1, good)
	require.Equal(t, 201, c.Code, c.Body.String())
	id := c.m()["id"].(string)
	require.Equal(t, "WELLBEING", c.m()["topic"])
	require.Equal(t, []string{model.NotifyFamilyConcern}, e.inboxKinds(base, w.Teacher1Tok))
	require.Equal(t, []string{model.NotifyFamilyConcern}, e.inboxKinds(base, w.PrincipalTok))
	require.Empty(t, e.inboxKinds(base, w.Teacher2Tok))
	require.Empty(t, e.inboxKinds(base, w.Parent1Tok), "the actor is not told about their own message")
	require.EqualValues(t, 1, mails(e, "t1@fam.test", "raised a concern about Stu"))
	require.Zero(t, e.count(&model.NotificationOutbox{}, "body LIKE ?", "%cried%"), "emails never carry the message")
	// Stored encrypted.
	var m model.FamilyConcernMessage
	require.NoError(t, e.a.DB.Where("concern_id = ?", id).Take(&m).Error)
	require.NotContains(t, m.BodyEnc, "cried")

	// Who may read it.
	for _, tok := range []string{w.Parent1Tok, w.Teacher1Tok, w.PrincipalTok, e.admin} {
		got := e.must(200, "GET", base+"/family-concerns/"+id, tok, nil).m()
		require.Contains(t, got["messages"].([]interface{})[0].(map[string]interface{})["body"], "cried")
		require.Equal(t, "Stu", got["childFirstName"])
	}
	for _, tok := range []string{w.Parent3Tok, w.Teacher2Tok} {
		require.Equal(t, 404, e.req("GET", base+"/family-concerns/"+id, tok, nil).Code)
		require.Equal(t, 404, e.req("POST", base+"/family-concerns/"+id+"/messages", tok, map[string]string{"message": "hi there"}).Code)
	}
	require.Equal(t, 403, e.req("GET", base+"/family-concerns/"+id, w.Student1Tok, nil).Code)
	require.Equal(t, 403, e.req("GET", base+"/family-concerns/"+id, w.AccountantTok, nil).Code)
	require.Equal(t, 403, e.req("GET", base+"/family-concerns/"+id, other.PrincipalTok, nil).Code)
	require.Equal(t, 404, e.req("GET", "/v1/schools/"+other.SchoolID+"/family-concerns/"+id, other.PrincipalTok, nil).Code)
	require.EqualValues(t, 4, e.count(&model.AuditLog{}, "action = ? AND entity_type = ? AND entity_id = ?", ActionSensitiveRead, "family_concern", id), "each read is audited")

	// Lists are scoped.
	listLen := func(tok, q string) int { return len(e.must(200, "GET", base+"/family-concerns"+q, tok, nil).list()) }
	require.Equal(t, 1, listLen(w.Parent1Tok, ""))
	require.Equal(t, 1, listLen(w.Teacher1Tok, "?status=OPEN"))
	require.Equal(t, 1, listLen(w.PrincipalTok, "?studentId="+w.Student1))
	require.Equal(t, 0, listLen(w.Parent3Tok, ""))
	require.Equal(t, 0, listLen(w.Teacher2Tok, ""))
	require.Equal(t, 400, e.req("GET", base+"/family-concerns?status=MAYBE", w.PrincipalTok, nil).Code)

	// The class teacher replies: the parent is told (and the principal).
	e.must(201, "POST", base+"/family-concerns/"+id+"/messages", w.Teacher1Tok, map[string]string{"message": "Thank you. I will sit with Stu before the test."})
	require.Equal(t, []string{model.NotifyFamilyConcernReply}, e.inboxKinds(base, w.Parent1Tok))
	require.Equal(t, model.NotifyFamilyConcernReply, e.inboxKinds(base, w.PrincipalTok)[0])
	require.Len(t, e.inboxKinds(base, w.Teacher1Tok), 1)

	// The parent closes it; replies after that are refused.
	closed := e.must(200, "POST", base+"/family-concerns/"+id+"/close", w.Parent1Tok, map[string]string{"message": "The test went fine, thank you."}).m()
	require.Equal(t, model.FamilyConcernClosed, closed["status"])
	require.Len(t, closed["messages"], 3)
	require.Equal(t, 409, e.req("POST", base+"/family-concerns/"+id+"/messages", w.Teacher1Tok, map[string]string{"message": "one more"}).Code)
	require.Equal(t, 409, e.req("POST", base+"/family-concerns/"+id+"/close", w.Teacher1Tok, nil).Code)

	// A subject teacher who teaches the child raises one: the parents and
	// the class teacher are told, and the raiser sees replies.
	c = raise(w.Teacher1Tok, w.Student3, map[string]string{"topic": "ACADEMIC", "subject": "Homework missing", "message": "Three homeworks are missing this week."})
	require.Equal(t, 201, c.Code)
	id3 := c.m()["id"].(string)
	require.Equal(t, []string{model.NotifyFamilyConcern}, e.inboxKinds(base, w.Parent3Tok))
	n := e.must(200, "GET", base+"/me/notifications", w.Parent3Tok, nil).m()["notifications"].([]interface{})[0].(map[string]interface{})
	require.Contains(t, n["title"], "The school would like to talk with you about Stu")
	e.must(201, "POST", base+"/family-concerns/"+id3+"/messages", w.Parent3Tok, map[string]string{"message": "We will check every evening."})
	require.Equal(t, model.NotifyFamilyConcernReply, e.inboxKinds(base, w.Teacher1Tok)[0])

	// A court-ordered block removes the parent from the thread.
	e.must(201, "POST", base+"/students/"+w.Student3+"/parent-blocks", w.PrincipalTok, map[string]string{
		"parentUserId": w.Parent3, "reason": "Family court order", "orderReference": "FC/2026/12"})
	require.Equal(t, 404, e.req("GET", base+"/family-concerns/"+id3, w.Parent3Tok, nil).Code)
	require.Equal(t, 0, listLen(w.Parent3Tok, ""))
	require.Equal(t, 403, raise(w.Parent3Tok, w.Student3, good).Code)
}
