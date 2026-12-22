package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

const complaintText = "A senior student hits me in the corridor after the lunch break and says he will hurt me more if I tell anyone."

func fileBody(student, category string, aboutPrincipal bool) map[string]interface{} {
	return map[string]interface{}{"studentId": student, "category": category, "description": complaintText, "aboutPrincipal": aboutPrincipal}
}

// trustee makes a STAFF user holding complaints.handle for all divisions.
func (e *testEnv) trustee(w *world, first string, classIDs ...string) (string, string) {
	e.t.Helper()
	role := e.customRole(w, "Trustee "+first, model.PermComplaintsHandle)
	id := e.staffUser(w, first)
	e.assign(w, id, role, classIDs...)
	return id, e.tokenFor(id)
}

func TestComplaintBoxIsConfidential(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("CBX")
	other := e.seedSchool("CBX2")
	base := "/v1/schools/" + w.SchoolID

	// Validation.
	e.must(400, "POST", base+"/complaints", w.Student1Tok, map[string]interface{}{"category": "GOSSIP", "description": complaintText})
	e.must(400, "POST", base+"/complaints", w.Student1Tok, map[string]interface{}{"category": "BULLYING", "description": "he hit me"})
	// A student files only about themself; a parent only for a linked child.
	e.must(403, "POST", base+"/complaints", w.Student1Tok, fileBody(w.Student3, "BULLYING", false))
	e.must(403, "POST", base+"/complaints", w.Parent1Tok, fileBody(w.Student3, "BULLYING", false))
	e.must(404, "POST", base+"/complaints", w.Parent1Tok, fileBody(other.Student1, "BULLYING", false))
	e.must(400, "POST", base+"/complaints", w.Parent1Tok, map[string]interface{}{"category": "BULLYING", "description": complaintText})
	// Staff do not file here (they raise child-protection concerns).
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.PrincipalTok, e.admin} {
		e.must(403, "POST", base+"/complaints", tok, fileBody(w.Student1, "BULLYING", false))
	}

	// The student files; studentId may be left out.
	rec := e.must(201, "POST", base+"/complaints", w.Student1Tok, map[string]interface{}{"category": "physical_abuse", "description": complaintText}).m()
	sid := rec["id"].(string)
	require.Equal(t, "OPEN", rec["status"])
	require.Equal(t, "PHYSICAL_ABUSE", rec["category"])
	require.Contains(t, rec["help"], "1098")
	require.Empty(t, rec["notice"])
	// The parent files for their child.
	pid := e.must(201, "POST", base+"/complaints", w.Parent1Tok, fileBody(w.Student1, "SEXUAL_ABUSE", false)).m()["id"].(string)

	// Encrypted at rest.
	var stored model.Complaint
	require.NoError(t, e.a.DB.Where("id = ?", sid).Take(&stored).Error)
	require.NotContains(t, stored.DescriptionEnc, "corridor")

	// The principal is told, without the account or the child's name.
	inbox := e.must(200, "GET", base+"/me/notifications", w.PrincipalTok, nil).m()["notifications"].([]interface{})
	require.Len(t, inbox, 2)
	var mails []model.NotificationOutbox
	require.NoError(t, e.a.DB.Where("recipient = ? AND subject LIKE ?", "principal@cbx.test", "%complaint%").Find(&mails).Error)
	require.Len(t, mails, 2)
	for _, m := range mails {
		require.NotContains(t, m.Body, "corridor")
		require.NotContains(t, m.Body, "Stu")
	}
	require.EqualValues(t, 1, e.count(&model.NotificationOutbox{}, "recipient = ? AND body LIKE ?", "principal@cbx.test", "%POCSO%"))

	// Who can read: the principal; the filer their own; nobody else.
	list := e.must(200, "GET", base+"/complaints", w.PrincipalTok, nil).list()
	require.Len(t, list, 2)
	c := e.must(200, "GET", base+"/complaints/"+pid, w.PrincipalTok, nil).m()
	require.Equal(t, complaintText, c["description"])
	require.Equal(t, true, c["mandatoryReport"])
	require.EqualValues(t, 2, e.count(&model.AuditLog{}, "action = ? AND entity_type = ?", ActionSensitiveRead, "complaint"))
	e.must(200, "GET", base+"/complaints/"+sid, w.Student1Tok, nil)
	e.must(404, "GET", base+"/complaints/"+pid, w.Student1Tok, nil) // filed by the parent
	e.must(404, "GET", base+"/complaints/"+sid, w.Parent3Tok, nil)
	for _, tok := range []string{w.Teacher1Tok, w.Teacher2Tok, w.AccountantTok, e.admin} {
		e.must(403, "GET", base+"/complaints", tok, nil)
		e.must(403, "GET", base+"/complaints/summary", tok, nil)
		e.must(403, "GET", base+"/complaints/"+sid, tok, nil)
		e.must(403, "POST", base+"/complaints/"+sid+"/status", tok, map[string]string{"status": "IN_PROGRESS"})
	}
	// Another school sees nothing of ours.
	e.must(403, "GET", base+"/complaints", other.PrincipalTok, nil)
	e.must(404, "GET", "/v1/schools/"+other.SchoolID+"/complaints/"+sid, other.PrincipalTok, nil)
	require.Empty(t, e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/complaints", other.PrincipalTok, nil).list())
	// A STAFF user with some other permission cannot.
	librarian := e.staffUser(w.world, "Lib")
	e.assign(w.world, librarian, e.customRole(w.world, "Librarian", model.PermStudentsDirectory))
	e.must(403, "GET", base+"/complaints", e.tokenFor(librarian), nil)

	// My complaints: each filer sees only theirs.
	mine := e.must(200, "GET", base+"/me/complaints", w.Parent1Tok, nil).list()
	require.Len(t, mine, 1)
	require.Equal(t, pid, mine[0]["id"])

	// Summary.
	sum := e.must(200, "GET", base+"/complaints/summary", w.PrincipalTok, nil).m()
	require.EqualValues(t, 2, sum["total"])
	require.EqualValues(t, 2, sum["pending"])
	require.EqualValues(t, 0, sum["resolved"])

	// The principal takes it up and resolves it; the filer is told.
	e.must(400, "POST", base+"/complaints/"+sid+"/status", w.PrincipalTok, map[string]string{"status": "CLOSED"})
	e.must(200, "POST", base+"/complaints/"+sid+"/status", w.PrincipalTok, map[string]string{"status": "IN_PROGRESS"})
	e.must(409, "POST", base+"/complaints/"+sid+"/status", w.PrincipalTok, map[string]string{"status": "IN_PROGRESS"})
	e.must(400, "POST", base+"/complaints/"+sid+"/status", w.PrincipalTok, map[string]string{"status": "RESOLVED"})
	done := e.must(200, "POST", base+"/complaints/"+sid+"/status", w.PrincipalTok, map[string]string{
		"status": "RESOLVED", "note": "We spoke to both families; the senior student is moved to another bus and watched at lunch."}).m()
	require.Equal(t, "RESOLVED", done["status"])
	e.must(409, "POST", base+"/complaints/"+sid+"/status", w.PrincipalTok, map[string]string{"status": "RESOLVED", "note": "again, once more"})
	// The filer cannot change it, but reads the outcome.
	e.must(403, "POST", base+"/complaints/"+sid+"/status", w.Student1Tok, map[string]string{"status": "IN_PROGRESS"})
	got := e.must(200, "GET", base+"/complaints/"+sid, w.Student1Tok, nil).m()
	require.Contains(t, got["outcomeNote"], "another bus")
	kinds := e.inboxKinds(base, w.Student1Tok)
	require.Equal(t, []string{model.NotifyComplaintUpdated, model.NotifyComplaintUpdated}, kinds)
	sum = e.must(200, "GET", base+"/complaints/summary", w.PrincipalTok, nil).m()
	require.EqualValues(t, 1, sum["resolved"])
	require.EqualValues(t, 1, sum["pending"])
}

func TestComplaintAboutThePrincipalGoesToTrusteesOnly(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("CBP")
	base := "/v1/schools/" + w.SchoolID

	// No trustee yet: the complaint is kept and the filer is told who else to call.
	rec := e.must(201, "POST", base+"/complaints", w.Parent1Tok, fileBody(w.Student1, "MENTAL_ABUSE", true)).m()
	first := rec["id"].(string)
	require.Contains(t, rec["notice"], "Childline")
	// The principal never sees it: not in the list, the count, a notice or by ID.
	require.Empty(t, e.must(200, "GET", base+"/complaints", w.PrincipalTok, nil).list())
	require.EqualValues(t, 0, e.must(200, "GET", base+"/complaints/summary", w.PrincipalTok, nil).m()["total"])
	require.Empty(t, e.inboxKinds(base, w.PrincipalTok))
	e.must(404, "GET", base+"/complaints/"+first, w.PrincipalTok, nil)
	e.must(404, "POST", base+"/complaints/"+first+"/status", w.PrincipalTok, map[string]string{"status": "IN_PROGRESS"})

	// A trustee for only some divisions is not enough.
	_, partialTok := e.trustee(w.world, "Partial", w.Class1)
	e.must(403, "GET", base+"/complaints", partialTok, nil)

	// A school-wide trustee sees everything, is told, and can act.
	tid, tTok := e.trustee(w.world, "Asha")
	second := e.must(201, "POST", base+"/complaints", w.Student1Tok, map[string]interface{}{"category": "MENTAL_ABUSE", "description": complaintText, "aboutPrincipal": true}).m()
	require.Empty(t, second["notice"])
	require.Equal(t, []string{model.NotifyComplaintFiled}, e.inboxKinds(base, tTok))
	require.Empty(t, e.inboxKinds(base, w.PrincipalTok))
	e.must(201, "POST", base+"/complaints", w.Parent3Tok, fileBody(w.Student3, "BULLYING", false))
	require.Len(t, e.must(200, "GET", base+"/complaints", tTok, nil).list(), 3)
	require.Len(t, e.must(200, "GET", base+"/complaints", w.PrincipalTok, nil).list(), 1)
	require.EqualValues(t, 3, e.must(200, "GET", base+"/complaints/summary", tTok, nil).m()["total"])
	e.must(200, "POST", base+"/complaints/"+first+"/status", tTok, map[string]string{"status": "RESOLVED", "note": "The management committee has met the family."})
	require.NotEmpty(t, tid)
}

func TestComplaintBlockedParentCannotFile(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("CBB")
	base := "/v1/schools/" + w.SchoolID
	e.must(201, "POST", base+"/students/"+w.Student3+"/parent-blocks", w.PrincipalTok, map[string]string{
		"parentUserId": w.Parent3, "reason": "Family court order", "orderReference": "FC/2026/77"})
	r := e.must(403, "POST", base+"/complaints", w.Parent3Tok, fileBody(w.Student3, "BULLYING", false))
	require.True(t, strings.Contains(r.Body.String(), "1098"))
}

func TestComplaintDailySummary(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("CBD")
	base := "/v1/schools/" + w.SchoolID
	_, tTok := e.trustee(w.world, "Ravi")
	e.must(201, "POST", base+"/complaints", w.Student1Tok, map[string]interface{}{"category": "BULLYING", "description": complaintText})
	e.must(201, "POST", base+"/complaints", w.Parent1Tok, fileBody(w.Student1, "PHYSICAL_ABUSE", true))
	ctx := context.Background()
	day := time.Now()

	sent, err := e.a.ComplaintService.SendDigest(ctx, w.SchoolID, day)
	require.NoError(t, err)
	require.True(t, sent)
	again, err := e.a.ComplaintService.SendDigest(ctx, w.SchoolID, day)
	require.NoError(t, err)
	require.False(t, again, "one summary per school per day")

	find := func(tok string) map[string]interface{} {
		for _, n := range e.must(200, "GET", base+"/me/notifications", tok, nil).m()["notifications"].([]interface{}) {
			if n.(map[string]interface{})["kind"] == model.NotifyComplaintDigest {
				return n.(map[string]interface{})
			}
		}
		t.Fatalf("no daily summary")
		return nil
	}
	p := find(w.PrincipalTok)
	require.Contains(t, p["body"], "Total complaints: 1")
	require.Contains(t, p["body"], "Pending: 1")
	require.Contains(t, p["body"], "Resolved: 0")
	require.NotContains(t, p["body"], "corridor")
	tr := find(tTok)
	require.Contains(t, tr["body"], "Total complaints: 2", "trustees count complaints about the principal too")
	require.EqualValues(t, 1, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "principal@cbd.test", "%Complaint box,%"))

	// The job sends to every active school, and still once a day.
	n, err := e.a.ComplaintService.SendDigests(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, 0)
	require.EqualValues(t, 1, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "principal@cbd.test", "%Complaint box,%"))
}
