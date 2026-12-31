package web

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// Parent-teacher meetings end to end: the class teacher schedules a
// meeting with an agenda and slots; each parent gets an email and an
// in-app notification, sees only their own child's slot, accepts; the
// teacher sees the answers, reschedules (parents told again), records the
// outcome (parents told there are notes). Other divisions' teachers, other
// families and other schools see nothing.

// ptmWorld adds a second student of Class1 with their own parent, so we
// can prove one family never sees another's slot or notes.
type ptmWorld struct {
	*world
	Student3, Parent3, Parent3Tok string
}

func (e *testEnv) seedPTM(code string) ptmWorld {
	e.t.Helper()
	w := e.seedSchool(code)
	lc := strings.ToLower(code)
	base := "/v1/schools/" + w.SchoolID
	var s struct {
		UserID string `json:"userId"`
	}
	e.must(201, "POST", base+"/students", w.PrincipalTok, map[string]interface{}{
		"firstName": "Stu", "lastName": "Three" + nm(code), "email": "s3@" + lc + ".test", "phone": nextPhone(),
		"password": testPass, "admissionNumber": "ADM-3", "rollNumber": "3", "classId": w.Class1,
	}).json(&s)
	var p struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/parents", w.PrincipalTok, map[string]string{
		"firstName": "Par", "lastName": "Three" + nm(code), "email": "p3@" + lc + ".test", "phone": nextPhone(), "password": testPass,
	}).json(&p)
	e.must(201, "POST", base+"/parents/"+p.ID+"/children/"+s.UserID, w.PrincipalTok, nil)
	return ptmWorld{world: w, Student3: s.UserID, Parent3: p.ID, Parent3Tok: e.tokenFor(p.ID)}
}

func ptmBody(classID string, start time.Time) map[string]interface{} {
	return map[string]interface{}{
		"classId": classID, "title": "Term 1 PTM",
		"agenda":   []string{"Term 1 results", "Attendance", "Homework habits"},
		"mode":     "IN_PERSON",
		"location": "Room 12",
		"startsAt": start.Format(time.RFC3339), "endsAt": start.Add(2 * time.Hour).Format(time.RFC3339),
		"slotMinutes": 15,
	}
}

func invitesOf(m map[string]interface{}) []map[string]interface{} {
	raw := m["invites"].([]interface{})
	out := make([]map[string]interface{}, len(raw))
	for i, r := range raw {
		out[i] = r.(map[string]interface{})
	}
	return out
}

func TestParentTeacherMeetingLifecycle(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("PTM")
	other := e.seedSchool("PTM2")
	base := "/v1/schools/" + w.SchoolID
	start := time.Now().Add(72 * time.Hour).Truncate(time.Minute)

	// Wrong role / wrong division / other school cannot schedule.
	e.must(403, "POST", base+"/meetings", w.Teacher2Tok, ptmBody(w.Class1, start)) // teaches Class2 only
	for _, tok := range []string{w.Parent1Tok, w.Student1Tok, w.AccountantTok} {
		e.must(403, "POST", base+"/meetings", tok, ptmBody(w.Class1, start))
	}
	e.must(403, "POST", base+"/meetings", other.PrincipalTok, ptmBody(w.Class1, start))
	e.must(404, "POST", "/v1/schools/"+other.SchoolID+"/meetings", other.PrincipalTok, ptmBody(w.Class1, start)) // our class, their school

	// Validation.
	bad := []func(map[string]interface{}){
		func(b map[string]interface{}) { b["title"] = "x" },
		func(b map[string]interface{}) { b["startsAt"] = time.Now().Add(-time.Hour).Format(time.RFC3339) },
		func(b map[string]interface{}) { b["endsAt"] = start.Add(-time.Minute).Format(time.RFC3339) },
		func(b map[string]interface{}) { b["endsAt"] = start.Add(13 * time.Hour).Format(time.RFC3339) },
		func(b map[string]interface{}) { b["startsAt"] = "next friday" },
		func(b map[string]interface{}) { b["mode"] = "CARRIER_PIGEON" },
		func(b map[string]interface{}) { b["mode"] = "ONLINE"; b["location"] = "http://meet.example.com/x" },
		func(b map[string]interface{}) { b["slotMinutes"] = 121 },
		func(b map[string]interface{}) { b["slotMinutes"] = 90 }, // 2 families x 90 min > 2 h
		func(b map[string]interface{}) { b["studentIds"] = []string{w.Student2} },
		func(b map[string]interface{}) { b["agenda"] = []string{strings.Repeat("x", 301)} },
	}
	for i, mut := range bad {
		b := ptmBody(w.Class1, start)
		mut(b)
		require.Equal(t, 400, e.req("POST", base+"/meetings", w.Teacher1Tok, b).Code, "case %d", i)
	}
	// A student of another school is "not found".
	b := ptmBody(w.Class1, start)
	b["studentIds"] = []string{other.Student1}
	e.must(404, "POST", base+"/meetings", w.Teacher1Tok, b)

	// The class teacher schedules it for the whole division.
	m := e.must(201, "POST", base+"/meetings", w.Teacher1Tok, ptmBody(w.Class1, start)).m()
	id := m["id"].(string)
	require.Equal(t, "SCHEDULED", m["status"])
	require.Equal(t, []interface{}{"Term 1 results", "Attendance", "Homework habits"}, m["agenda"])
	inv := invitesOf(m)
	require.Len(t, inv, 2)
	// Slots follow roll order: Student1 (roll 1) first, Student3 second.
	require.Equal(t, w.Student1, inv[0]["studentId"])
	require.Equal(t, w.Student3, inv[1]["studentId"])
	s1, _ := time.Parse(time.RFC3339, inv[1]["slotStart"].(string))
	require.True(t, s1.Equal(start.Add(15*time.Minute)))
	require.EqualValues(t, 2, m["counts"].(map[string]interface{})["pending"])

	// Each parent got one email and one in-app notification.
	require.EqualValues(t, 1, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "p1@ptm.test", "%Term 1 PTM%"))
	require.EqualValues(t, 1, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "p3@ptm.test", "%Term 1 PTM%"))
	inbox := e.must(200, "GET", base+"/me/notifications", w.Parent1Tok, nil).m()
	require.EqualValues(t, 1, inbox["unread"])
	n := inbox["notifications"].([]interface{})[0].(map[string]interface{})
	require.Equal(t, "MEETING_INVITE", n["kind"])
	require.Equal(t, "MEETING", n["linkType"])
	require.Equal(t, id, n["linkId"])
	require.Contains(t, n["body"], "Room 12")
	require.Contains(t, n["body"], "1. Term 1 results")
	require.Contains(t, n["body"], "Stu BPTM: your slot is")
	require.NotContains(t, n["body"], "Three", "a parent's notification never names another family's child")
	require.EqualValues(t, 1, e.must(200, "GET", base+"/me/notifications/unread-count", w.Parent3Tok, nil).m()["unread"])
	// Teachers, the other division's family and the other school got nothing.
	require.EqualValues(t, 0, e.must(200, "GET", base+"/me/notifications/unread-count", w.Teacher2Tok, nil).m()["unread"])

	// The parent sees the meeting with only their own child's slot.
	pv := e.must(200, "GET", base+"/meetings/"+id, w.Parent1Tok, nil).m()
	require.Len(t, invitesOf(pv), 1)
	require.Equal(t, w.Student1, invitesOf(pv)[0]["studentId"])
	require.Nil(t, pv["counts"], "families do not see how many others are coming")
	mine := e.must(200, "GET", base+"/me/meetings", w.Parent1Tok, nil).list()
	require.Len(t, mine, 1)
	require.Len(t, e.must(200, "GET", base+"/me/meetings", w.Student1Tok, nil).list(), 1)
	require.Len(t, e.must(200, "GET", base+"/me/meetings", w.Student2Tok, nil).list(), 0)
	require.Len(t, e.must(200, "GET", base+"/students/"+w.Student1+"/meetings", w.Parent1Tok, nil).list(), 1)
	// A student of another division, another school, a teacher of another division: nothing.
	e.must(404, "GET", base+"/meetings/"+id, w.Student2Tok, nil)
	e.must(403, "GET", base+"/meetings/"+id, w.Teacher2Tok, nil)
	e.must(403, "GET", base+"/meetings/"+id, other.PrincipalTok, nil)
	e.must(404, "GET", "/v1/schools/"+other.SchoolID+"/meetings/"+id, other.PrincipalTok, nil)
	e.must(403, "GET", base+"/students/"+w.Student3+"/meetings", w.Parent1Tok, nil)
	require.Len(t, e.must(200, "GET", base+"/meetings", w.Teacher2Tok, nil).list(), 0)
	require.Len(t, e.must(200, "GET", base+"/meetings", w.Teacher1Tok, nil).list(), 1)
	require.Len(t, e.must(200, "GET", base+"/meetings?classId="+w.Class1, w.PrincipalTok, nil).list(), 1)
	e.must(403, "GET", base+"/meetings?classId="+w.Class1, w.Teacher2Tok, nil)

	// Answers: only the parent of the invited child.
	resp := base + "/meetings/" + id + "/invites/"
	e.must(403, "POST", resp+w.Student3+"/response", w.Parent1Tok, map[string]string{"response": "ACCEPTED"})
	e.must(403, "POST", resp+w.Student1+"/response", w.Teacher1Tok, map[string]string{"response": "ACCEPTED"})
	e.must(400, "POST", resp+w.Student1+"/response", w.Parent1Tok, map[string]string{"response": "MAYBE"})
	r1 := e.must(200, "POST", resp+w.Student1+"/response", w.Parent1Tok, map[string]string{"response": "accepted", "note": "Both parents will come"}).m()
	require.Equal(t, "ACCEPTED", invitesOf(r1)[0]["response"])
	require.Len(t, invitesOf(r1), 1)
	e.must(200, "POST", resp+w.Student3+"/response", w.Parent3Tok, map[string]string{"response": "DECLINED", "note": "Travelling"})
	tv := e.must(200, "GET", base+"/meetings/"+id, w.Teacher1Tok, nil).m()
	c := tv["counts"].(map[string]interface{})
	require.EqualValues(t, 1, c["accepted"])
	require.EqualValues(t, 1, c["declined"])
	require.Equal(t, "Both parents will come", invitesOf(tv)[0]["parentNote"])

	// Reschedule: slots move and both families are told again.
	newStart := start.Add(24 * time.Hour)
	e.must(403, "PUT", base+"/meetings/"+id, w.Teacher2Tok, map[string]string{"startsAt": newStart.Format(time.RFC3339)})
	up := e.must(200, "PUT", base+"/meetings/"+id, w.Teacher1Tok, map[string]string{
		"startsAt": newStart.Format(time.RFC3339), "endsAt": newStart.Add(time.Hour).Format(time.RFC3339)}).m()
	s0, _ := time.Parse(time.RFC3339, invitesOf(up)[0]["slotStart"].(string))
	require.True(t, s0.Equal(newStart))
	require.EqualValues(t, 1, e.count(&model.UserNotification{}, "user_id = ? AND kind = ?", w.Parent1, model.NotifyMeetingUpdated))
	require.EqualValues(t, 1, e.count(&model.UserNotification{}, "user_id = ? AND kind = ?", w.Parent3, model.NotifyMeetingUpdated))
	// A title-only edit does not spam families.
	e.must(200, "PUT", base+"/meetings/"+id, w.Teacher1Tok, map[string]string{"title": "Term 1 parent-teacher meeting"})
	require.EqualValues(t, 1, e.count(&model.UserNotification{}, "user_id = ? AND kind = ?", w.Parent1, model.NotifyMeetingUpdated))

	// Outcome only once the meeting has started.
	outcome := map[string]interface{}{"outcomes": []map[string]interface{}{
		{"studentId": w.Student1, "attended": true, "summary": "Good progress in maths; practise reading daily."},
		{"studentId": w.Student3, "attended": false},
	}}
	require.Equal(t, "CONFLICT", e.req("PUT", base+"/meetings/"+id+"/outcome", w.Teacher1Tok, outcome).errCode())
	e.a.MeetingService.SetClock(func() time.Time { return newStart.Add(2 * time.Hour) })
	defer e.a.MeetingService.SetClock(time.Now)
	e.must(403, "PUT", base+"/meetings/"+id+"/outcome", w.Teacher2Tok, outcome)
	e.must(400, "PUT", base+"/meetings/"+id+"/outcome", w.Teacher1Tok, map[string]interface{}{"outcomes": []map[string]interface{}{
		{"studentId": w.Student2, "attended": true}}})
	done := e.must(200, "PUT", base+"/meetings/"+id+"/outcome", w.Teacher1Tok, outcome).m()
	require.Equal(t, "COMPLETED", done["status"])
	require.EqualValues(t, 1, done["counts"].(map[string]interface{})["attended"])
	// Only the family with notes is told; they read the notes, the other family does not see them.
	require.EqualValues(t, 1, e.count(&model.UserNotification{}, "user_id = ? AND kind = ?", w.Parent1, model.NotifyMeetingSummary))
	require.EqualValues(t, 0, e.count(&model.UserNotification{}, "user_id = ? AND kind = ?", w.Parent3, model.NotifyMeetingSummary))
	pv = e.must(200, "GET", base+"/meetings/"+id, w.Parent1Tok, nil).m()
	require.Contains(t, invitesOf(pv)[0]["summary"], "Good progress")
	p3 := e.must(200, "GET", base+"/meetings/"+id, w.Parent3Tok, nil).m()
	require.Len(t, invitesOf(p3), 1)
	require.Empty(t, invitesOf(p3)[0]["summary"])
	// A completed meeting can no longer be answered, edited or cancelled.
	require.Equal(t, "CONFLICT", e.req("POST", resp+w.Student1+"/response", w.Parent1Tok, map[string]string{"response": "DECLINED"}).errCode())
	require.Equal(t, "CONFLICT", e.req("PUT", base+"/meetings/"+id, w.Teacher1Tok, map[string]string{"title": "Changed again"}).errCode())
	require.Equal(t, "CONFLICT", e.req("POST", base+"/meetings/"+id+"/cancel", w.Teacher1Tok, map[string]string{"reason": "oops"}).errCode())
	// Past meetings: hidden from "my meetings" by default, shown with ?all=true.
	e.a.MeetingService.SetClock(time.Now)
	require.Len(t, e.must(200, "GET", base+"/me/meetings?all=true", w.Parent1Tok, nil).list(), 1)
}

func TestMeetingCancelAndChosenStudents(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("PTC")
	base := "/v1/schools/" + w.SchoolID
	start := time.Now().Add(48 * time.Hour).Truncate(time.Minute)

	// The principal invites one family only, online.
	b := ptmBody(w.Class1, start)
	b["studentIds"] = []string{w.Student3}
	b["mode"] = "ONLINE"
	b["location"] = "https://meet.example.com/ptm-3"
	b["slotMinutes"] = 0
	m := e.must(201, "POST", base+"/meetings", w.PrincipalTok, b).m()
	id := m["id"].(string)
	require.Len(t, invitesOf(m), 1)
	require.Nil(t, invitesOf(m)[0]["slotStart"])
	require.EqualValues(t, 0, e.count(&model.UserNotification{}, "user_id = ?", w.Parent1), "an uninvited family is not told")
	n := e.must(200, "GET", base+"/me/notifications", w.Parent3Tok, nil).m()["notifications"].([]interface{})
	require.Contains(t, n[0].(map[string]interface{})["body"], "https://meet.example.com/ptm-3")
	e.must(404, "GET", base+"/meetings/"+id, w.Parent1Tok, nil)

	// Cancel needs a reason; the family is told why.
	e.must(400, "POST", base+"/meetings/"+id+"/cancel", w.PrincipalTok, map[string]string{"reason": ""})
	e.must(403, "POST", base+"/meetings/"+id+"/cancel", w.Parent3Tok, map[string]string{"reason": "cannot come"})
	c := e.must(200, "POST", base+"/meetings/"+id+"/cancel", w.PrincipalTok, map[string]string{"reason": "School closed for rain"}).m()
	require.Equal(t, "CANCELLED", c["status"])
	require.EqualValues(t, 1, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "p3@ptc.test", "%cancelled%"))
	e.must(409, "POST", base+"/meetings/"+id+"/invites/"+w.Student3+"/response", w.Parent3Tok, map[string]string{"response": "ACCEPTED"})
	require.Len(t, e.must(200, "GET", base+"/meetings?status=CANCELLED", w.PrincipalTok, nil).list(), 1)
	e.must(400, "GET", base+"/meetings?status=SOMETIME", w.PrincipalTok, nil)
}

// A parent under a court-order block is not invited, not emailed, and
// cannot answer for that child.
func TestMeetingRespectsCourtOrderBlocks(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("PTB")
	base := "/v1/schools/" + w.SchoolID
	e.must(201, "POST", base+"/students/"+w.Student3+"/parent-blocks", w.PrincipalTok, map[string]string{
		"parentUserId": w.Parent3, "reason": "Family court order", "orderReference": "FC/2026/123"})
	start := time.Now().Add(48 * time.Hour).Truncate(time.Minute)
	m := e.must(201, "POST", base+"/meetings", w.Teacher1Tok, ptmBody(w.Class1, start)).m()
	id := m["id"].(string)
	require.EqualValues(t, 0, e.count(&model.UserNotification{}, "user_id = ?", w.Parent3))
	require.EqualValues(t, 0, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "p3@ptb.test", "%PTM%"))
	e.must(403, "POST", base+"/meetings/"+id+"/invites/"+w.Student3+"/response", w.Parent3Tok, map[string]string{"response": "ACCEPTED"})
	e.must(404, "GET", base+"/meetings/"+id, w.Parent3Tok, nil)
}

// The inbox is personal: nobody can read or mark someone else's
// notifications, in their school or another.
func TestNotificationInboxIsPersonal(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("NIB")
	other := e.seedSchool("NIB2")
	base := "/v1/schools/" + w.SchoolID
	start := time.Now().Add(48 * time.Hour).Truncate(time.Minute)
	e.must(201, "POST", base+"/meetings", w.Teacher1Tok, ptmBody(w.Class1, start))

	inbox := e.must(200, "GET", base+"/me/notifications", w.Parent1Tok, nil).m()
	nid := inbox["notifications"].([]interface{})[0].(map[string]interface{})["id"].(string)
	// Someone else, same school or another: 404 (or 403 for another school's path).
	e.must(404, "POST", base+"/me/notifications/"+nid+"/read", w.Parent3Tok, nil)
	e.must(404, "POST", base+"/me/notifications/"+nid+"/read", w.Teacher1Tok, nil)
	e.must(403, "POST", base+"/me/notifications/"+nid+"/read", other.Parent1Tok, nil)
	e.must(404, "POST", "/v1/schools/"+other.SchoolID+"/me/notifications/"+nid+"/read", other.Parent1Tok, nil)
	require.EqualValues(t, 1, e.must(200, "GET", base+"/me/notifications/unread-count", w.Parent1Tok, nil).m()["unread"])
	// The owner marks it read.
	e.must(200, "POST", base+"/me/notifications/"+nid+"/read", w.Parent1Tok, nil)
	require.EqualValues(t, 0, e.must(200, "GET", base+"/me/notifications/unread-count", w.Parent1Tok, nil).m()["unread"])
	require.Len(t, e.must(200, "GET", base+"/me/notifications?unread=true", w.Parent1Tok, nil).m()["notifications"], 0)
	require.EqualValues(t, 1, e.must(200, "POST", base+"/me/notifications/read-all", w.Parent3Tok, nil).m()["marked"])
	// Every role has an inbox (empty here) and cannot see another school's.
	for _, tok := range []string{w.PrincipalTok, w.Teacher2Tok, w.Student1Tok, w.AccountantTok} {
		e.must(200, "GET", base+"/me/notifications", tok, nil)
	}
	e.must(403, "GET", base+"/me/notifications", other.PrincipalTok, nil)
}
