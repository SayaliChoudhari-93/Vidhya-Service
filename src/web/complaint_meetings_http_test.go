package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// A complaint is resolved by the person who filed it or by the principal;
// nobody else. Either way it is final.
func TestComplaint_ResolvedByFilerOrPrincipal(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("CRF")
	other := e.seedSchool("CRF2")
	base := "/v1/schools/" + w.SchoolID
	file := func(tok string, body map[string]interface{}) string {
		body["description"] = staffComplaint
		return e.must(201, "POST", base+"/complaints", tok, body).m()["id"].(string)
	}
	mine := file(w.Teacher1Tok, map[string]interface{}{"category": "HARASSMENT", "aboutUserId": w.Teacher2})
	resolve := func(id string) string { return base + "/me/complaints/" + id + "/resolve" }

	// Nobody but the filer: the person named, other teachers, the principal,
	// the admin, another school. They are told it does not exist.
	for _, tok := range []string{w.Teacher2Tok, w.AccountantTok, w.Student1Tok, w.Parent1Tok} {
		require.Equal(t, http.StatusNotFound, e.req("POST", resolve(mine), tok, map[string]string{}).Code)
	}
	for _, tok := range []string{w.PrincipalTok, e.admin} {
		require.True(t, forbiddenByRole(e.req("POST", resolve(mine), tok, map[string]string{})), "the principal resolves through the status route")
	}
	require.Contains(t, []int{403, 404}, e.req("POST", resolve(mine), other.Teacher1Tok, map[string]string{}).Code)
	require.Contains(t, []int{403, 404}, e.req("POST", "/v1/schools/"+other.SchoolID+"/me/complaints/"+mine+"/resolve", other.Teacher1Tok, map[string]string{}).Code)
	e.must(400, "POST", resolve(mine), w.Teacher1Tok, map[string]string{"note": strings.Repeat("x", 2001)})

	// The filer closes it, with a note; the principal is told, it is final.
	got := e.must(200, "POST", resolve(mine), w.Teacher1Tok, map[string]string{"note": "We talked it through and it has stopped."}).m()
	require.Equal(t, "RESOLVED", got["status"])
	require.Equal(t, true, got["resolvedByFiler"])
	require.Equal(t, "We talked it through and it has stopped.", got["filerNote"])
	require.Contains(t, e.inboxKinds(base, w.PrincipalTok), model.NotifyComplaintClosedByFiler)
	require.NotContains(t, e.inboxKinds(base, w.Teacher2Tok), model.NotifyComplaintClosedByFiler)
	seen := e.must(200, "GET", base+"/complaints/"+mine, w.PrincipalTok, nil).m()
	require.Equal(t, true, seen["resolvedByFiler"])
	require.Equal(t, "We talked it through and it has stopped.", seen["filerNote"])
	e.must(409, "POST", resolve(mine), w.Teacher1Tok, map[string]string{})
	e.must(409, "POST", base+"/complaints/"+mine+"/status", w.PrincipalTok, map[string]string{"status": "IN_PROGRESS"})
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ? AND actor_id = ?", ActionComplaintResolvedByFiler, mine, w.Teacher1))
	// The note is encrypted at rest.
	require.EqualValues(t, 0, e.count(&model.Complaint{}, "id = ? AND filer_note_enc LIKE ?", mine, "%talked%"))

	// A parent closes theirs without a note; the principal resolves another.
	par := file(w.Parent1Tok, map[string]interface{}{"category": "BULLYING", "studentId": w.Student1})
	require.Equal(t, "RESOLVED", e.must(200, "POST", resolve(par), w.Parent1Tok, map[string]string{}).m()["status"])
	st := file(w.Student1Tok, map[string]interface{}{"category": "BULLYING", "studentId": w.Student1})
	byP := e.must(200, "POST", base+"/complaints/"+st+"/status", w.PrincipalTok, map[string]string{"status": "RESOLVED", "note": "Spoken to both families; seats changed."}).m()
	require.Equal(t, false, byP["resolvedByFiler"])
	e.must(409, "POST", resolve(st), w.Student1Tok, map[string]string{})
}

// After reading a complaint the principal sets up a meeting with the people
// concerned. Invitees are told when and where, never what the complaint
// says; the filer sees a meeting only if invited; the admin only reads.
func TestComplaint_PrincipalSetsUpAMeeting(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("CMT")
	other := e.seedSchool("CMT2")
	base := "/v1/schools/" + w.SchoolID
	id := e.must(201, "POST", base+"/complaints", w.Parent1Tok, map[string]interface{}{
		"category": "BULLYING", "description": complaintText, "studentId": w.Student1, "aboutUserId": w.Teacher2}).m()["id"].(string)
	meetings := base + "/complaints/" + id + "/meetings"
	at := time.Now().Add(48 * time.Hour).In(time.FixedZone("IST", 19800)).Truncate(time.Minute)
	body := func(people ...string) map[string]interface{} {
		return map[string]interface{}{"startsAt": at.Format(time.RFC3339), "location": "Principal's office", "note": "Please bring the class diary.", "people": people}
	}

	// Who may set one up: the principal (and trustees); not the admin, the
	// filer, the person named, other staff, or another school.
	require.Equal(t, http.StatusForbidden, e.req("POST", meetings, e.admin, body(w.Parent1)).Code)
	for _, tok := range []string{w.Parent1Tok, w.Teacher2Tok, w.Teacher1Tok, w.AccountantTok, w.Student1Tok} {
		require.True(t, forbiddenByRole(e.req("POST", meetings, tok, body(w.Parent1))))
	}
	require.Contains(t, []int{403, 404}, e.req("POST", meetings, other.PrincipalTok, body(w.Parent1)).Code)
	require.Contains(t, []int{403, 404}, e.req("POST", "/v1/schools/"+other.SchoolID+"/complaints/"+id+"/meetings", other.PrincipalTok, body(other.Parent1)).Code)

	// Bad input.
	past := body(w.Parent1)
	past["startsAt"] = time.Now().Add(-time.Hour).Format(time.RFC3339)
	e.must(400, "POST", meetings, w.PrincipalTok, past)
	far := body(w.Parent1)
	far["startsAt"] = time.Now().Add(200 * 24 * time.Hour).Format(time.RFC3339)
	e.must(400, "POST", meetings, w.PrincipalTok, far)
	long := body(w.Parent1)
	long["endsAt"] = at.Add(5 * time.Hour).Format(time.RFC3339)
	e.must(400, "POST", meetings, w.PrincipalTok, long)
	e.must(400, "POST", meetings, w.PrincipalTok, map[string]interface{}{"startsAt": "tomorrow", "location": "Office", "people": []string{w.Parent1}})
	e.must(400, "POST", meetings, w.PrincipalTok, body())
	e.must(400, "POST", meetings, w.PrincipalTok, body(w.Principal))
	e.must(400, "POST", meetings, w.PrincipalTok, body(other.Parent1))
	e.must(400, "POST", meetings, w.PrincipalTok, body("no-such-user"))

	// The principal meets the parent (the filer), the teacher it is about
	// and the class teacher.
	m := e.must(201, "POST", meetings, w.PrincipalTok, body(w.Parent1, w.Teacher2, w.Teacher1, w.Teacher2)).m()
	mid := m["id"].(string)
	require.Len(t, m["people"], 3, "duplicates count once")
	require.Equal(t, "SCHEDULED", m["status"])
	// The complaint moves on, and the filer is told.
	require.Equal(t, "IN_PROGRESS", e.must(200, "GET", base+"/complaints/"+id, w.PrincipalTok, nil).m()["status"])
	require.Contains(t, e.inboxKinds(base, w.Parent1Tok), model.NotifyComplaintUpdated)
	// Each invitee is told when and where; nothing about the complaint.
	for _, tok := range []string{w.Parent1Tok, w.Teacher2Tok, w.Teacher1Tok} {
		require.Contains(t, e.inboxKinds(base, tok), model.NotifyComplaintMeeting)
	}
	require.NotContains(t, e.inboxKinds(base, w.AccountantTok), model.NotifyComplaintMeeting)
	var invite model.UserNotification
	require.NoError(t, e.a.DB.Where("user_id = ? AND kind = ?", w.Teacher2, model.NotifyComplaintMeeting).First(&invite).Error)
	require.Empty(t, invite.LinkID, "the invitation links to nothing the person named could open")
	text := invite.Title + invite.Body
	require.Contains(t, text, "Principal's office")
	require.Contains(t, text, "IST")
	for _, leak := range []string{"bully", "BULLY", "complaint", "Complaint", "hits me", "Par"} {
		require.NotContains(t, text, leak)
	}
	var mail model.NotificationOutbox
	require.NoError(t, e.a.DB.Where("recipient = ? AND subject LIKE ?", "t2@cmt.test", "%Meeting with%").First(&mail).Error)
	require.Contains(t, mail.Subject, "Complaint box · ", "tagged, so it stays out of other people's email log")
	require.NotContains(t, mail.Body, "hits me")
	// The person named still cannot read the complaint.
	e.must(404, "GET", base+"/complaints/"+id, w.Teacher2Tok, nil)

	// Who sees the meeting on the complaint: the principal and admin with
	// the invitees; the filer (invited) without the list.
	full := e.must(200, "GET", base+"/complaints/"+id, w.PrincipalTok, nil).m()["meetings"].([]interface{})
	require.Len(t, full, 1)
	require.Len(t, full[0].(map[string]interface{})["people"], 3)
	require.Len(t, e.must(200, "GET", base+"/complaints/"+id, e.admin, nil).m()["meetings"], 1)
	filerView := e.must(200, "GET", base+"/complaints/"+id, w.Parent1Tok, nil).m()["meetings"].([]interface{})
	require.Len(t, filerView, 1)
	require.Nil(t, filerView[0].(map[string]interface{})["people"])

	// Invitee search: names and roles only, never the admin or the caller.
	found := e.must(200, "GET", base+"/complaints/invitees?q=Tea", w.PrincipalTok, nil).list()
	require.NotEmpty(t, found)
	for _, p := range found {
		require.NotContains(t, p, "email")
		require.NotEqual(t, w.Principal, p["userId"])
	}
	e.must(400, "GET", base+"/complaints/invitees?q=a", w.PrincipalTok, nil)
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/complaints/invitees?q=Tea", e.admin, nil).Code)
	for _, tok := range []string{w.Teacher1Tok, w.Parent1Tok} {
		require.True(t, forbiddenByRole(e.req("GET", base+"/complaints/invitees?q=Tea", tok, nil)))
	}

	// Cancelling: the principal; invitees are told; once only.
	cancel := meetings + "/" + mid + "/cancel"
	require.Equal(t, http.StatusForbidden, e.req("POST", cancel, e.admin, map[string]string{}).Code)
	require.True(t, forbiddenByRole(e.req("POST", cancel, w.Teacher1Tok, map[string]string{})))
	require.Contains(t, []int{403, 404}, e.req("POST", cancel, other.PrincipalTok, map[string]string{}).Code)
	c := e.must(200, "POST", cancel, w.PrincipalTok, map[string]string{"reason": "The principal is away that day."}).m()
	require.Equal(t, "CANCELLED", c["status"])
	require.Contains(t, e.inboxKinds(base, w.Teacher2Tok), model.NotifyComplaintMeetingCancelled)
	e.must(409, "POST", cancel, w.PrincipalTok, map[string]string{})
	// A meeting of another complaint cannot be cancelled through this one.
	id2 := e.must(201, "POST", base+"/complaints", w.Student1Tok, map[string]interface{}{"category": "BULLYING", "description": complaintText, "studentId": w.Student1}).m()["id"].(string)
	mid2 := e.must(201, "POST", base+"/complaints/"+id2+"/meetings", w.PrincipalTok, body(w.Student1)).m()["id"].(string)
	e.must(404, "POST", meetings+"/"+mid2+"/cancel", w.PrincipalTok, map[string]string{})

	// Audited against the complaint, for the principal and admin only.
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", ActionComplaintMeetingSet, id))
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", ActionComplaintMeetingCanceled, id))

	// Resolved: no more meetings.
	e.must(200, "POST", base+"/complaints/"+id+"/status", w.PrincipalTok, map[string]string{"status": "RESOLVED", "note": "Met everyone; it has stopped."})
	e.must(409, "POST", meetings, w.PrincipalTok, body(w.Parent1))
}

// A complaint about the principal: a trustee sets up the meeting, and the
// principal's audit log and email log still say nothing about it, even for
// the meeting rows.
func TestComplaint_MeetingAboutThePrincipalStaysHidden(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("CMP")
	base := "/v1/schools/" + w.SchoolID
	_, tTok := e.trustee(w.world, "Meera")
	id := e.must(201, "POST", base+"/complaints", w.Teacher1Tok, map[string]interface{}{
		"category": "HARASSMENT", "description": staffComplaint, "aboutUserId": w.Principal}).m()["id"].(string)
	at := time.Now().Add(72 * time.Hour).Format(time.RFC3339)
	meetings := base + "/complaints/" + id + "/meetings"
	e.must(404, "POST", meetings, w.PrincipalTok, map[string]interface{}{"startsAt": at, "location": "Office", "people": []string{w.Teacher1}})
	mid := e.must(201, "POST", meetings, tTok, map[string]interface{}{"startsAt": at, "location": "Trust office, Lajpat Nagar", "people": []string{w.Teacher1}}).m()["id"].(string)
	require.Contains(t, e.must(200, "GET", base+"/me/notifications", w.Teacher1Tok, nil).Body.String(), "school management")
	e.must(404, "POST", meetings+"/"+mid+"/cancel", w.PrincipalTok, map[string]string{})
	e.must(200, "POST", meetings+"/"+mid+"/cancel", tTok, map[string]string{})

	for _, r := range e.must(200, "GET", base+"/audit-logs?limit=500", w.PrincipalTok, nil).list() {
		require.NotEqual(t, id, r["entityId"])
		require.NotContains(t, fmt.Sprint(r["details"]), id, "row %v", r["action"])
		require.NotEqual(t, mid, r["entityId"])
	}
	n := 0
	for _, r := range e.must(200, "GET", base+"/audit-logs?limit=500", e.admin, nil).list() {
		if r["entityId"] == id || r["entityId"] == mid {
			n++
		}
	}
	require.GreaterOrEqual(t, n, 4, "the admin sees the meeting rows")
	for _, m := range e.must(200, "GET", base+"/notifications?limit=500", w.PrincipalTok, nil).list() {
		require.NotContains(t, fmt.Sprint(m["subject"]), "Meeting")
	}
}
