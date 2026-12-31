package web

import (
	"context"
	"fmt"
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
	// The principal and the platform admin read the box; they do not file.
	for _, tok := range []string{w.PrincipalTok, e.admin} {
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
	for _, tok := range []string{w.Teacher1Tok, w.Teacher2Tok, w.AccountantTok} {
		e.must(403, "GET", base+"/complaints", tok, nil)
		e.must(403, "GET", base+"/complaints/summary", tok, nil)
		e.must(404, "GET", base+"/complaints/"+sid, tok, nil)
		e.must(403, "POST", base+"/complaints/"+sid+"/status", tok, map[string]string{"status": "IN_PROGRESS"})
	}
	// The platform admin reads, but does not act.
	require.Len(t, e.must(200, "GET", base+"/complaints", e.admin, nil).list(), 2)
	e.must(200, "GET", base+"/complaints/summary", e.admin, nil)
	e.must(200, "GET", base+"/complaints/"+sid, e.admin, nil)
	e.must(403, "POST", base+"/complaints/"+sid+"/status", e.admin, map[string]string{"status": "IN_PROGRESS"})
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
	// The daily job counts days in India time, so the test does too
	// (with the UTC date it failed every evening after 18:30 UTC).
	day := time.Now().In(time.FixedZone("IST", 5*3600+1800))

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
	require.EqualValues(t, 1, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "principal@cbd.test", "%Complaint box · %pending%"))

	// The job sends to every active school, and still once a day.
	n, err := e.a.ComplaintService.SendDigests(ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, 0)
	require.EqualValues(t, 1, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "principal@cbd.test", "%Complaint box · %pending%"))
}

const staffComplaint = "During the staff meeting he shouted at me and threatened to spoil my appraisal if I raise the timetable issue again."

// Anyone at the school files: a teacher about another teacher, a student
// or a parent; an accountant; a STAFF member. Only the filer, the
// principal, trustees and the platform admin read it; never the person it
// is about, other teachers, or another school.
func TestComplaintBox_AnyoneFilesAboutAnyone(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("CBA")
	other := e.seedSchool("CBA2")
	base := "/v1/schools/" + w.SchoolID
	file := func(tok string, body map[string]interface{}) map[string]interface{} {
		body["description"] = staffComplaint
		return e.must(201, "POST", base+"/complaints", tok, body).m()
	}

	// Teacher1 about Teacher2: no child involved.
	t1 := file(w.Teacher1Tok, map[string]interface{}{"category": "harassment", "aboutUserId": w.Teacher2})
	require.Equal(t, "HARASSMENT", t1["category"])
	require.Equal(t, w.Teacher2, t1["aboutUserId"])
	require.Equal(t, "TEACHER", t1["aboutRole"])
	require.Equal(t, "TEACHER", t1["filerRole"])
	require.Nil(t, t1["studentId"])
	require.Equal(t, false, t1["mandatoryReport"])
	// A teacher about a student and about a parent; an accountant about a
	// parent; a STAFF member with no one named.
	t2 := file(w.Teacher2Tok, map[string]interface{}{"category": "MISCONDUCT", "studentId": w.Student3})
	t3 := file(w.Teacher1Tok, map[string]interface{}{"category": "MISCONDUCT", "aboutUserId": w.Parent1})
	acc := file(w.AccountantTok, map[string]interface{}{"category": "HARASSMENT", "aboutUserId": w.Parent1})
	staffID := e.staffUser(w.world, "Bus")
	e.assign(w.world, staffID, e.customRole(w.world, "Bus attendant", model.PermStudentsDirectory))
	staffTok := e.tokenFor(staffID)
	st := file(staffTok, map[string]interface{}{"category": "OTHER"})
	// A parent names the teacher their child's complaint is about.
	par := file(w.Parent1Tok, map[string]interface{}{"category": "BULLYING", "studentId": w.Student1, "aboutUserId": w.Teacher1})

	// Validation: not about yourself, not about the platform admin or a
	// person of another school, a real student, a known category.
	e.must(400, "POST", base+"/complaints", w.Teacher1Tok, map[string]interface{}{"category": "OTHER", "description": staffComplaint, "aboutUserId": w.Teacher1})
	for _, id := range []string{other.Teacher1, other.Parent1, "no-such-user"} {
		e.must(404, "POST", base+"/complaints", w.Teacher1Tok, map[string]interface{}{"category": "OTHER", "description": staffComplaint, "aboutUserId": id})
	}
	e.must(404, "POST", base+"/complaints", w.Teacher1Tok, map[string]interface{}{"category": "OTHER", "description": staffComplaint, "studentId": other.Student1})
	e.must(400, "POST", base+"/complaints", w.Teacher1Tok, map[string]interface{}{"category": "GOSSIP", "description": staffComplaint})
	// A family still names their child.
	e.must(400, "POST", base+"/complaints", w.Parent1Tok, map[string]interface{}{"category": "BULLYING", "description": staffComplaint, "aboutUserId": w.Teacher1})

	// The principal is told and reads all six; the platform admin too.
	all := e.must(200, "GET", base+"/complaints", w.PrincipalTok, nil).list()
	require.Len(t, all, 6)
	require.Len(t, e.must(200, "GET", base+"/complaints", e.admin, nil).list(), 6)
	require.EqualValues(t, 6, e.must(200, "GET", base+"/complaints/summary", w.PrincipalTok, nil).m()["total"])
	for _, id := range []interface{}{t1["id"], t2["id"], t3["id"], acc["id"], st["id"], par["id"]} {
		e.must(200, "GET", base+"/complaints/"+id.(string), w.PrincipalTok, nil)
		e.must(200, "GET", base+"/complaints/"+id.(string), e.admin, nil)
	}

	// Each filer sees only their own.
	mine := func(tok string) []string {
		out := []string{}
		for _, c := range e.must(200, "GET", base+"/me/complaints", tok, nil).list() {
			out = append(out, c["id"].(string))
		}
		return out
	}
	require.ElementsMatch(t, []string{t1["id"].(string), t3["id"].(string)}, mine(w.Teacher1Tok))
	require.ElementsMatch(t, []string{t2["id"].(string)}, mine(w.Teacher2Tok))
	require.ElementsMatch(t, []string{acc["id"].(string)}, mine(w.AccountantTok))
	require.ElementsMatch(t, []string{st["id"].(string)}, mine(staffTok))
	e.must(200, "GET", base+"/complaints/"+t1["id"].(string), w.Teacher1Tok, nil)
	e.must(200, "GET", base+"/complaints/"+acc["id"].(string), w.AccountantTok, nil)

	// Nobody else: not the person it is about, not other teachers or the
	// accountant, not the student or parent concerned, not the box's
	// lists, not another school.
	e.must(404, "GET", base+"/complaints/"+t1["id"].(string), w.Teacher2Tok, nil)  // about Teacher2
	e.must(404, "GET", base+"/complaints/"+par["id"].(string), w.Teacher1Tok, nil) // about Teacher1
	e.must(404, "GET", base+"/complaints/"+t2["id"].(string), w.Teacher1Tok, nil)
	e.must(404, "GET", base+"/complaints/"+t3["id"].(string), w.AccountantTok, nil)
	e.must(404, "GET", base+"/complaints/"+t3["id"].(string), w.Parent1Tok, nil) // about Parent1
	e.must(404, "GET", base+"/complaints/"+t2["id"].(string), w.Parent3Tok, nil) // about their child
	e.must(404, "GET", base+"/complaints/"+t2["id"].(string), w.Student1Tok, nil)
	for _, tok := range []string{w.Teacher1Tok, w.Teacher2Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok, staffTok} {
		e.must(403, "GET", base+"/complaints", tok, nil)
		e.must(403, "GET", base+"/complaints/summary", tok, nil)
		e.must(403, "POST", base+"/complaints/"+t1["id"].(string)+"/status", tok, map[string]string{"status": "IN_PROGRESS"})
	}
	for _, tok := range []string{other.PrincipalTok, other.Teacher1Tok} {
		require.Contains(t, []int{403, 404}, e.req("GET", base+"/complaints/"+t1["id"].(string), tok, nil).Code)
		require.Contains(t, []int{403, 404}, e.req("POST", base+"/complaints", tok, map[string]interface{}{"category": "OTHER", "description": staffComplaint}).Code)
	}
	require.Empty(t, e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/complaints", other.PrincipalTok, nil).list())
	require.Empty(t, e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/me/complaints", other.Teacher1Tok, nil).list())

	// The principal acts; the admin reads only; the filer is told.
	e.must(403, "POST", base+"/complaints/"+t1["id"].(string)+"/status", e.admin, map[string]string{"status": "IN_PROGRESS"})
	e.must(200, "POST", base+"/complaints/"+t1["id"].(string)+"/status", w.PrincipalTok, map[string]string{"status": "RESOLVED", "note": "Both teachers met the principal; the timetable issue is reassigned."})
	require.Equal(t, []string{model.NotifyComplaintUpdated}, e.inboxKinds(base, w.Teacher1Tok))
	require.Empty(t, e.inboxKinds(base, w.Teacher2Tok), "the person it is about is not told")
}

// A complaint naming the principal is a complaint about the principal:
// hidden from them, read by trustees and the platform admin.
func TestComplaintBox_NamingThePrincipalHidesItFromThem(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("CBN")
	base := "/v1/schools/" + w.SchoolID
	_, tTok := e.trustee(w.world, "Meera")
	rec := e.must(201, "POST", base+"/complaints", w.Teacher1Tok, map[string]interface{}{
		"category": "HARASSMENT", "description": staffComplaint, "aboutUserId": w.Principal}).m()
	id := rec["id"].(string)
	require.Equal(t, true, rec["aboutPrincipal"])
	require.Empty(t, e.must(200, "GET", base+"/complaints", w.PrincipalTok, nil).list())
	require.EqualValues(t, 0, e.must(200, "GET", base+"/complaints/summary", w.PrincipalTok, nil).m()["total"])
	e.must(404, "GET", base+"/complaints/"+id, w.PrincipalTok, nil)
	require.Empty(t, e.inboxKinds(base, w.PrincipalTok))
	require.Len(t, e.must(200, "GET", base+"/complaints", tTok, nil).list(), 1)
	require.Len(t, e.must(200, "GET", base+"/complaints", e.admin, nil).list(), 1)
	e.must(200, "GET", base+"/complaints/"+id, e.admin, nil)
	e.must(200, "POST", base+"/complaints/"+id+"/status", tTok, map[string]string{"status": "IN_PROGRESS"})

	// No back door through the logs. The principal's audit log has no row
	// about it (filed, read in a list or alone, handled), while an ordinary
	// complaint's rows are there; the admin sees every row. The principal's
	// email log has none of the complaint mail sent to trustees.
	open := e.must(201, "POST", base+"/complaints", w.Student1Tok, map[string]interface{}{
		"category": "BULLYING", "description": complaintText, "studentId": w.Student1}).m()["id"].(string)
	e.must(200, "GET", base+"/complaints", tTok, nil)
	mentions := func(tok, cid string) int {
		n := 0
		for _, r := range e.must(200, "GET", base+"/audit-logs?limit=500", tok, nil).list() {
			if r["entityId"] == cid || strings.Contains(fmt.Sprint(r["details"]), cid) {
				n++
			}
		}
		return n
	}
	require.Zero(t, mentions(w.PrincipalTok, id), "the principal must not learn of a complaint about them from the audit log")
	require.NotZero(t, mentions(w.PrincipalTok, open))
	require.GreaterOrEqual(t, mentions(e.admin, id), 4, "filed, list read, single read, status change")
	for _, m := range e.must(200, "GET", base+"/notifications?limit=500", w.PrincipalTok, nil).list() {
		require.NotContains(t, m["subject"], "about the principal")
	}
	adminSubjects := ""
	for _, m := range e.must(200, "GET", base+"/notifications?limit=500", e.admin, nil).list() {
		adminSubjects += fmt.Sprint(m["subject"]) + "|"
	}
	require.Contains(t, adminSubjects, "Complaint box · New complaint about the principal")
	// Nobody but the principal and the admin reads the audit log at all.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Student1Tok, w.Parent1Tok, tTok} {
		require.True(t, forbiddenByRole(e.req("GET", base+"/audit-logs", tok, nil)))
	}
}

// Filers find whom a complaint is about by name: names and roles only.
// Families choose among the school's staff; staff among everyone. Never
// the platform admin, the caller or another school.
func TestComplaintBox_PeopleSearch(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedPTM("CBS")
	other := e.seedSchool("CBS2")
	base := "/v1/schools/" + w.SchoolID
	roles := func(rows []map[string]interface{}) map[string]bool {
		out := map[string]bool{}
		for _, r := range rows {
			out[r["role"].(string)] = true
			require.NotContains(t, r, "email")
			require.NotContains(t, r, "phone")
		}
		return out
	}
	ids := func(rows []map[string]interface{}) []string {
		out := []string{}
		for _, r := range rows {
			out = append(out, r["userId"].(string))
		}
		return out
	}
	// "Tea" matches both teachers; "o" is too short.
	got := e.must(200, "GET", base+"/complaints/people?q=tea", w.Teacher1Tok, nil).list()
	require.Equal(t, []string{w.Teacher2}, ids(got), "never the caller")
	require.ElementsMatch(t, []string{w.Teacher1, w.Teacher2}, ids(e.must(200, "GET", base+"/complaints/people?q=TEA", w.Parent1Tok, nil).list()))
	e.must(400, "GET", base+"/complaints/people?q=o", w.Teacher1Tok, nil)
	e.must(400, "GET", base+"/complaints/people", w.Teacher1Tok, nil)
	e.must(400, "GET", base+"/complaints/people?q="+strings.Repeat("a", 61), w.Teacher1Tok, nil)

	// The seeded students and parents are named "Stu" and "Par".
	require.True(t, roles(e.must(200, "GET", base+"/complaints/people?q=stu", w.Teacher1Tok, nil).list())["STUDENT"])
	require.Empty(t, e.must(200, "GET", base+"/complaints/people?q=stu", w.Parent1Tok, nil).list(), "families choose among staff only")
	require.Empty(t, e.must(200, "GET", base+"/complaints/people?q=stu", w.Student1Tok, nil).list())
	require.True(t, roles(e.must(200, "GET", base+"/complaints/people?q=pri", w.Student1Tok, nil).list())["PRINCIPAL"])
	// Another school's people never appear; % and _ are literal.
	for _, q := range []string{"school", "%25", "_"} {
		for _, r := range e.must(200, "GET", base+"/complaints/people?q="+q+"x", w.Teacher1Tok, nil).list() {
			require.NotEqual(t, other.Teacher1, r["userId"])
		}
	}
	require.NotContains(t, ids(e.must(200, "GET", base+"/complaints/people?q=tea", w.AccountantTok, nil).list()), other.Teacher1)
	// The principal and the admin read the box instead; another school is refused.
	for _, tok := range []string{w.PrincipalTok, e.admin, other.Teacher1Tok} {
		require.True(t, forbiddenByRole(e.req("GET", base+"/complaints/people?q=tea", tok, nil)) || e.req("GET", base+"/complaints/people?q=tea", tok, nil).Code == 403)
	}
}
