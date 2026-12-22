package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// The features behind docs/architecture/legal-compliance.md: privacy
// notice, grievance officer, consent by parents, data-rights requests,
// breach incidents, child-protection concerns, police verification, the
// admission register, the fee lock and the sealed audit log.

const noticeBody = "We collect your child's name, date of birth, contact details, attendance, marks and fees " +
	"to run the school. Aadhaar is optional. You may withdraw consent at any time in the app."

// publishNotice sets the grievance officer and publishes a notice.
func publishNotice(e *testEnv, w *world) int {
	e.t.Helper()
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "PUT", base+"/settings", w.PrincipalTok, map[string]string{
		"grievanceOfficerName": "Mrs. Rao", "grievanceOfficerEmail": "grievance@" + strings.ToLower(w.Code) + ".test", "grievanceOfficerPhone": "+91 98100 00000"})
	v := e.must(201, "POST", base+"/privacy-notices", w.PrincipalTok, map[string]interface{}{"texts": []map[string]string{
		{"language": "en", "title": "Privacy notice", "body": noticeBody},
		{"language": "hi", "title": "गोपनीयता सूचना", "body": "हम आपके बच्चे का नाम, जन्म तिथि, संपर्क विवरण, उपस्थिति, अंक और शुल्क विद्यालय चलाने के लिए रखते हैं। आधार वैकल्पिक है।"},
	}}).m()
	return int(v["version"].(float64))
}

func TestPrivacyNoticeAndGrievanceOfficer(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PNO")
	other := e.seedSchool("PNO2")
	base := "/v1/schools/" + w.SchoolID
	body := map[string]interface{}{"texts": []map[string]string{{"language": "en", "title": "Privacy notice", "body": noticeBody}}}

	// No grievance officer yet: the notice cannot say whom to contact.
	require.Equal(t, "CONFLICT", e.req("POST", base+"/privacy-notices", w.PrincipalTok, body).errCode())
	e.must(404, "GET", base+"/privacy-notice", w.Parent1Tok, nil)

	// Grievance officer validation.
	e.must(400, "PUT", base+"/settings", w.PrincipalTok, map[string]string{"grievanceOfficerEmail": "not-an-email"})
	e.must(400, "PUT", base+"/settings", w.PrincipalTok, map[string]string{"grievanceOfficerPhone": "call me"})
	e.must(400, "PUT", base+"/settings", w.PrincipalTok, map[string]string{"grievanceOfficerName": strings.Repeat("x", 101)})
	require.Equal(t, 1, publishNotice(e, w))

	// Validation of a notice.
	for _, bad := range []map[string]interface{}{
		{"texts": []map[string]string{}},
		{"texts": []map[string]string{{"language": "hi", "title": "सूचना", "body": noticeBody}}},           // no English
		{"texts": []map[string]string{{"language": "fr", "title": "Avis", "body": noticeBody}}},            // not an Indian language
		{"texts": []map[string]string{{"language": "en", "title": "Privacy notice", "body": "too short"}}}, // body
		{"texts": []map[string]string{{"language": "en", "title": "P", "body": noticeBody}}},
		{"texts": []map[string]string{{"language": "en", "title": "Notice", "body": noticeBody}, {"language": "en", "title": "Notice", "body": noticeBody}}},
	} {
		e.must(400, "POST", base+"/privacy-notices", w.PrincipalTok, bad)
	}

	// Everyone signed in reads the current notice with the grievance contact,
	// in Hindi when asked, in English otherwise.
	for _, tok := range []string{w.Parent1Tok, w.Student1Tok, w.Teacher1Tok, w.AccountantTok} {
		n := e.must(200, "GET", base+"/privacy-notice", tok, nil).m()
		require.Equal(t, "en", n["language"])
		require.EqualValues(t, 1, n["version"])
		require.Equal(t, "Mrs. Rao", n["grievanceOfficer"].(map[string]interface{})["name"])
	}
	hi := e.must(200, "GET", base+"/privacy-notice?language=hi", w.Parent1Tok, nil).m()
	require.Equal(t, "hi", hi["language"])
	require.ElementsMatch(t, []interface{}{"en", "hi"}, hi["languages"])
	require.Equal(t, "en", e.must(200, "GET", base+"/privacy-notice?language=ta", w.Parent1Tok, nil).m()["language"])

	// A new version; versions are listed for the office only.
	e.must(201, "POST", base+"/privacy-notices", w.PrincipalTok, body)
	require.EqualValues(t, 2, e.must(200, "GET", base+"/privacy-notice", w.Parent1Tok, nil).m()["version"])
	require.Len(t, e.must(200, "GET", base+"/privacy-notices", w.PrincipalTok, nil).list(), 2)

	// Wrong role, other school.
	for _, tok := range []string{w.Teacher1Tok, w.Parent1Tok, w.AccountantTok} {
		e.must(403, "POST", base+"/privacy-notices", tok, body)
		e.must(403, "GET", base+"/privacy-notices", tok, nil)
	}
	e.must(403, "POST", base+"/privacy-notices", other.PrincipalTok, body)
	e.must(403, "GET", base+"/privacy-notice", other.Parent1Tok, nil)
}

func TestParentConsentSelfService(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PCS")
	other := e.seedSchool("PCS2")
	base := "/v1/schools/" + w.SchoolID
	give := base + "/students/" + w.Student1 + "/consents/parent"
	history := base + "/students/" + w.Student1 + "/consents/history"

	// No notice yet: nothing to consent to.
	require.Equal(t, "CONFLICT", e.req("POST", give, w.Parent1Tok, map[string]interface{}{"consentType": "PHOTO", "granted": true, "noticeVersion": 1}).errCode())
	v := publishNotice(e, w)

	// Wrong version, unknown type.
	require.Equal(t, "CONFLICT", e.req("POST", give, w.Parent1Tok, map[string]interface{}{"consentType": "PHOTO", "granted": true, "noticeVersion": v + 1}).errCode())
	e.must(400, "POST", give, w.Parent1Tok, map[string]interface{}{"consentType": "MARKETING", "granted": true, "noticeVersion": v})

	// Give, then withdraw as easily (DPDP s.6(4)).
	c := e.must(200, "POST", give, w.Parent1Tok, map[string]interface{}{"consentType": "photo", "granted": true, "noticeVersion": v}).m()
	require.Equal(t, "PHOTO", c["consentType"])
	require.Equal(t, model.ConsentMethodParentOnline, c["method"])
	require.Equal(t, "SCHOOL_ISSUED_ACCOUNT", c["verification"])
	require.EqualValues(t, v, c["noticeVersion"])
	e.must(200, "POST", give, w.Parent1Tok, map[string]interface{}{"consentType": "PHOTO", "granted": false, "noticeVersion": v})
	cur := e.must(200, "GET", base+"/students/"+w.Student1+"/consents", w.Parent1Tok, nil).list()
	require.Len(t, cur, 1, "one current record per type")
	require.Equal(t, false, cur[0]["granted"])
	h := e.must(200, "GET", history, w.Parent1Tok, nil).list()
	require.Len(t, h, 2, "both the grant and the withdrawal are kept")
	require.Equal(t, false, h[0]["granted"])
	require.Equal(t, "PARENT", h[0]["actorRole"])

	// The office records a paper consent with how the parent was verified.
	e.must(400, "POST", base+"/consents", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student1, "consentType": "PUBLICITY", "granted": true, "verification": "TRUST_ME"})
	e.must(400, "POST", base+"/consents", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student1, "consentType": "PUBLICITY", "granted": true, "noticeVersion": 99})
	oc := e.must(201, "POST", base+"/consents", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student1, "consentType": "PUBLICITY", "granted": true, "verification": "IN_PERSON_ID_CHECK"}).m()
	require.Equal(t, model.ConsentMethodOffice, oc["method"])
	require.EqualValues(t, v, oc["noticeVersion"], "defaults to the newest notice")
	require.Len(t, e.must(200, "GET", history, w.PrincipalTok, nil).list(), 3)

	// Only a linked parent gives consent in the app; others are refused.
	e.must(403, "POST", give, e.admin, map[string]interface{}{"consentType": "PHOTO", "granted": true, "noticeVersion": v})
	e.must(403, "POST", base+"/students/"+w.Student2+"/consents/parent", w.Parent1Tok, map[string]interface{}{"consentType": "PHOTO", "granted": true, "noticeVersion": v})
	e.must(403, "POST", give, other.Parent1Tok, map[string]interface{}{"consentType": "PHOTO", "granted": true, "noticeVersion": v})
	for _, tok := range []string{w.Teacher1Tok, w.Student1Tok, w.AccountantTok} {
		e.must(403, "POST", give, tok, map[string]interface{}{"consentType": "PHOTO", "granted": true, "noticeVersion": v})
		e.must(403, "GET", history, tok, nil)
	}
	e.must(403, "GET", history, other.PrincipalTok, nil)
	e.must(403, "GET", base+"/students/"+w.Student2+"/consents/history", w.Parent1Tok, nil)
}

func TestDataRightsRequests(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("DRR")
	other := e.seedSchool("DRR2")
	base := "/v1/schools/" + w.SchoolID
	clock := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)
	e.a.PrivacyService.SetClock(func() time.Time { return clock })

	// A parent asks for a copy of the child's data (no explanation needed)
	// and to correct a date of birth.
	acc := e.must(201, "POST", base+"/data-requests", w.Parent1Tok, map[string]string{"requestType": "ACCESS", "subjectUserId": w.Student1}).m()
	require.Equal(t, "OPEN", acc["status"])
	require.Equal(t, "2027-04-10", acc["dueOn"].(string)[:10], "90 days to answer")
	corr := e.must(201, "POST", base+"/data-requests", w.Parent1Tok, map[string]string{
		"requestType": "correction", "subjectUserId": w.Student1, "details": "Date of birth should be 2015-04-02"}).m()
	e.must(400, "POST", base+"/data-requests", w.Parent1Tok, map[string]string{"requestType": "CORRECTION", "subjectUserId": w.Student1, "details": "fix"})
	e.must(400, "POST", base+"/data-requests", w.Parent1Tok, map[string]string{"requestType": "COMPLAINT", "details": "Something is wrong here"})
	// Not their child; a teacher asking about a student; another school.
	e.must(403, "POST", base+"/data-requests", w.Parent1Tok, map[string]string{"requestType": "ACCESS", "subjectUserId": w.Student2})
	e.must(403, "POST", base+"/data-requests", w.Teacher1Tok, map[string]string{"requestType": "ACCESS", "subjectUserId": w.Student1})
	e.must(404, "POST", base+"/data-requests", w.Parent1Tok, map[string]string{"requestType": "ACCESS", "subjectUserId": other.Student1})
	e.must(403, "POST", base+"/data-requests", other.Parent1Tok, map[string]string{"requestType": "ACCESS"})
	// A teacher complains about their own data; a platform admin has none here.
	e.must(201, "POST", base+"/data-requests", w.Teacher1Tok, map[string]string{"requestType": "GRIEVANCE", "details": "My phone number is shown to parents"})
	e.must(403, "POST", base+"/data-requests", e.admin, map[string]string{"requestType": "ACCESS"})

	// The office's queue; everyone else sees only their own.
	require.Len(t, e.must(200, "GET", base+"/data-requests", w.PrincipalTok, nil).list(), 3)
	require.Len(t, e.must(200, "GET", base+"/me/data-requests", w.Parent1Tok, nil).list(), 2)
	require.Len(t, e.must(200, "GET", base+"/me/data-requests", w.Teacher1Tok, nil).list(), 1)
	e.must(200, "GET", base+"/data-requests/"+acc["id"].(string), w.Parent1Tok, nil)
	e.must(404, "GET", base+"/data-requests/"+acc["id"].(string), w.Teacher1Tok, nil)
	e.must(404, "GET", "/v1/schools/"+other.SchoolID+"/data-requests/"+acc["id"].(string), other.PrincipalTok, nil)
	for _, tok := range []string{w.Teacher1Tok, w.Parent1Tok, w.AccountantTok} {
		e.must(403, "GET", base+"/data-requests", tok, nil)
		e.must(403, "POST", base+"/data-requests/"+corr["id"].(string)+"/status", tok, map[string]string{"status": "IN_PROGRESS"})
	}

	// Late requests are flagged.
	clock = clock.AddDate(0, 0, 91)
	open := e.must(200, "GET", base+"/data-requests?open=true", w.PrincipalTok, nil).list()
	require.Len(t, open, 3)
	require.Equal(t, true, open[0]["overdue"])

	// Working on it, then closing it with an answer; a closed request stays closed.
	cid := corr["id"].(string)
	e.must(200, "POST", base+"/data-requests/"+cid+"/status", w.PrincipalTok, map[string]string{"status": "IN_PROGRESS"})
	e.must(400, "POST", base+"/data-requests/"+cid+"/status", w.PrincipalTok, map[string]string{"status": "RESOLVED"})
	e.must(400, "POST", base+"/data-requests/"+cid+"/status", w.PrincipalTok, map[string]string{"status": "OPEN"})
	done := e.must(200, "POST", base+"/data-requests/"+cid+"/status", w.PrincipalTok, map[string]string{
		"status": "RESOLVED", "resolution": "Corrected from the birth certificate"}).m()
	require.Equal(t, false, done["overdue"])
	require.NotNil(t, done["resolvedAt"])
	require.Equal(t, "CONFLICT", e.req("POST", base+"/data-requests/"+cid+"/status", w.PrincipalTok, map[string]string{"status": "REJECTED", "resolution": "Changed our mind"}).errCode())
	require.Len(t, e.must(200, "GET", base+"/data-requests?status=RESOLVED", w.PrincipalTok, nil).list(), 1)
	e.must(400, "GET", base+"/data-requests?status=LOST", w.PrincipalTok, nil)
}

// The right of access: a parent downloads everything held about the child.
func TestFullDataExportForParent(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("EXP")
	other := e.seedSchool("EXP2")
	base := "/v1/schools/" + w.SchoolID
	n := validAadhaar("23412341234")
	e.must(200, "PUT", base+"/students/"+w.Student1+"/sensitive-profile", w.PrincipalTok, map[string]string{"aadhaar": n, "allergies": "Peanuts"})

	got := e.must(200, "GET", base+"/students/"+w.Student1+"/export", w.Parent1Tok, nil)
	require.NotContains(t, got.Body.String(), n, "Aadhaar stays masked")
	m := got.m()
	for _, k := range []string{"profile", "attendance", "marks", "fees", "consents", "consentHistory", "requests", "processors", "sensitiveProfile"} {
		require.Contains(t, m, k)
	}
	require.NotEmpty(t, m["attendance"])
	require.Len(t, m["processors"], 3)
	sp := m["sensitiveProfile"].(map[string]interface{})
	require.Equal(t, "XXXX-XXXX-"+n[8:], sp["aadhaar"])
	require.Equal(t, "Peanuts", sp["allergies"])

	e.must(200, "GET", base+"/students/"+w.Student1+"/export", w.PrincipalTok, nil)
	e.must(403, "GET", base+"/students/"+w.Student2+"/export", w.Parent1Tok, nil)
	for _, tok := range []string{w.Teacher1Tok, w.Student1Tok, w.AccountantTok, other.Parent1Tok, other.PrincipalTok} {
		e.must(403, "GET", base+"/students/"+w.Student1+"/export", tok, nil)
	}
}

func TestSecurityIncidentAndFamilyNotice(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("INC")
	other := e.seedSchool("INC2")
	base := "/v1/schools/" + w.SchoolID
	detected := time.Now().UTC().Add(-8 * time.Hour).Truncate(time.Second)

	e.must(400, "POST", base+"/security-incidents", w.PrincipalTok, map[string]interface{}{"title": "Leak", "severity": "HUGE"})
	e.must(400, "POST", base+"/security-incidents", w.PrincipalTok, map[string]interface{}{"title": "Laptop lost", "severity": "HIGH", "detectedAt": time.Now().Add(48 * time.Hour)})
	inc := e.must(201, "POST", base+"/security-incidents", w.PrincipalTok, map[string]interface{}{
		"title": "Class list emailed to wrong parent group", "severity": "high", "dataCategories": "names, phone numbers", "detectedAt": detected}).m()
	id := inc["id"].(string)
	require.Equal(t, true, inc["certInOverdue"], "8 hours after detection, CERT-In (6 hours) is late")
	require.Equal(t, false, inc["boardOverdue"], "the Board report is due in 72 hours")
	require.Equal(t, detected.Add(72*time.Hour).Format(time.RFC3339), inc["boardDueBy"].(string)[:20])

	// Cannot close before both reports are recorded.
	require.Equal(t, "CONFLICT", e.req("PUT", base+"/security-incidents/"+id, w.PrincipalTok, map[string]string{"status": "CLOSED"}).errCode())
	e.must(400, "PUT", base+"/security-incidents/"+id, w.PrincipalTok, map[string]interface{}{"certInReportedAt": detected.Add(-time.Hour)})
	up := e.must(200, "PUT", base+"/security-incidents/"+id, w.PrincipalTok, map[string]interface{}{
		"status": "CONTAINED", "certInReportedAt": detected.Add(5 * time.Hour), "certInReference": "CERTIn-2026-123"}).m()
	require.Equal(t, false, up["certInOverdue"])

	// Families of the affected students are told once, by email.
	e.must(400, "POST", base+"/security-incidents/"+id+"/notify-families", w.PrincipalTok, map[string]interface{}{"studentIds": []string{w.Student1}, "message": "short"})
	msg := "On 20 December a class list with parents' phone numbers was emailed to the wrong group. We have asked them to delete it."
	e.must(404, "POST", base+"/security-incidents/"+id+"/notify-families", w.PrincipalTok, map[string]interface{}{"studentIds": []string{other.Student1}, "message": msg})
	e.must(404, "POST", base+"/security-incidents/"+id+"/notify-families", w.PrincipalTok, map[string]interface{}{"classIds": []string{other.Class1}, "message": msg})
	before := e.count(&model.NotificationOutbox{}, "subject LIKE ?", "%Important%")
	res := e.must(200, "POST", base+"/security-incidents/"+id+"/notify-families", w.PrincipalTok, map[string]interface{}{"studentIds": []string{w.Student1, w.Student2}, "message": msg}).m()
	require.EqualValues(t, 2, res["students"])
	require.EqualValues(t, 1, res["emailsQueued"], "Parent1 is linked to Student1 only")
	require.Equal(t, []interface{}{w.Student2}, res["withoutContact"])
	require.Equal(t, before+1, e.count(&model.NotificationOutbox{}, "subject LIKE ?", "%Important%"))
	again := e.must(200, "POST", base+"/security-incidents/"+id+"/notify-families", w.PrincipalTok, map[string]interface{}{"allStudents": true, "message": msg}).m()
	require.EqualValues(t, 2, again["alreadyNotified"])
	require.EqualValues(t, 0, again["emailsQueued"])
	got := e.must(200, "GET", base+"/security-incidents/"+id, w.PrincipalTok, nil).m()
	require.EqualValues(t, 2, got["studentsNotified"])
	require.NotNil(t, got["familiesNotifiedAt"])

	e.must(200, "PUT", base+"/security-incidents/"+id, w.PrincipalTok, map[string]interface{}{"boardReportedAt": time.Now().UTC(), "boardReference": "DPB/2026/77"})
	e.must(200, "PUT", base+"/security-incidents/"+id, w.PrincipalTok, map[string]string{"status": "CLOSED"})
	require.Equal(t, "CONFLICT", e.req("PUT", base+"/security-incidents/"+id, w.PrincipalTok, map[string]string{"description": "x"}).errCode())
	require.Len(t, e.must(200, "GET", base+"/security-incidents", w.PrincipalTok, nil).list(), 1)

	// Wrong role, other school.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok} {
		e.must(403, "GET", base+"/security-incidents", tok, nil)
		e.must(403, "POST", base+"/security-incidents", tok, map[string]string{"title": "Something happened", "severity": "LOW"})
	}
	e.must(403, "GET", base+"/security-incidents/"+id, other.PrincipalTok, nil)
	e.must(404, "GET", "/v1/schools/"+other.SchoolID+"/security-incidents/"+id, other.PrincipalTok, nil)
}

func TestChildProtectionConcerns(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("CPC")
	other := e.seedSchool("CPC2")
	base := "/v1/schools/" + w.SchoolID
	text := "Student said an adult on the school bus touched her inappropriately on Monday."

	// Any member of staff raises one; the receipt carries no copy of the text.
	e.must(400, "POST", base+"/child-protection-concerns", w.Teacher2Tok, map[string]string{"studentId": w.Student1, "description": "too short"})
	e.must(404, "POST", base+"/child-protection-concerns", w.Teacher2Tok, map[string]string{"studentId": other.Student1, "description": text})
	rec := e.must(201, "POST", base+"/child-protection-concerns", w.Teacher2Tok, map[string]string{"studentId": w.Student1, "description": text})
	require.NotContains(t, rec.Body.String(), "bus")
	id := rec.m()["id"].(string)
	e.must(201, "POST", base+"/child-protection-concerns", w.AccountantTok, map[string]string{"studentId": w.Student2, "description": "Child seems frightened of being picked up by an uncle."})
	for _, tok := range []string{w.Parent1Tok, w.Student1Tok, other.PrincipalTok} {
		e.must(403, "POST", base+"/child-protection-concerns", tok, map[string]string{"studentId": w.Student1, "description": text})
	}

	// Only the principal (and the designated officer) read them.
	e.must(403, "GET", base+"/child-protection-concerns", w.Teacher2Tok, nil)
	e.must(403, "GET", base+"/child-protection-concerns/"+id, w.Teacher1Tok, nil)
	list := e.must(200, "GET", base+"/child-protection-concerns", w.PrincipalTok, nil).list()
	require.Len(t, list, 2)
	c := e.must(200, "GET", base+"/child-protection-concerns/"+id, w.PrincipalTok, nil).m()
	require.Equal(t, text, c["description"])
	require.Equal(t, "OPEN", c["status"])
	require.NotEmpty(t, c["studentName"])

	// Designating Teacher1 as officer lets them in; a parent cannot be one.
	e.must(400, "PUT", base+"/settings", w.PrincipalTok, map[string]string{"childProtectionOfficerId": w.Parent1})
	e.must(404, "PUT", base+"/settings", w.PrincipalTok, map[string]string{"childProtectionOfficerId": other.Teacher1})
	e.must(200, "PUT", base+"/settings", w.PrincipalTok, map[string]string{"childProtectionOfficerId": w.Teacher1})
	e.must(200, "GET", base+"/child-protection-concerns/"+id, w.Teacher1Tok, nil)
	e.must(403, "GET", base+"/child-protection-concerns/"+id, w.Teacher2Tok, nil)

	// Report to the police with a reference, then close with a note.
	e.must(400, "POST", base+"/child-protection-concerns/"+id+"/status", w.Teacher1Tok, map[string]string{"status": "REPORTED"})
	got := e.must(200, "POST", base+"/child-protection-concerns/"+id+"/status", w.Teacher1Tok, map[string]interface{}{
		"status": "REPORTED", "policeReportedAt": time.Now().UTC(), "policeReference": "SJPU Dwarka DD No. 14"}).m()
	require.Equal(t, "REPORTED", got["status"])
	require.Equal(t, "SJPU Dwarka DD No. 14", got["policeReference"])
	require.Equal(t, false, got["policeOverdue"])
	e.must(200, "POST", base+"/child-protection-concerns/"+id+"/status", w.PrincipalTok, map[string]string{"status": "CLOSED", "closureNote": "Police took over; driver removed from duty."})
	require.Equal(t, "CONFLICT", e.req("POST", base+"/child-protection-concerns/"+id+"/status", w.PrincipalTok, map[string]string{"status": "CLOSED", "closureNote": "Again and again"}).errCode())
	require.Len(t, e.must(200, "GET", base+"/child-protection-concerns?status=OPEN", w.PrincipalTok, nil).list(), 1)
	e.must(404, "GET", "/v1/schools/"+other.SchoolID+"/child-protection-concerns/"+id, other.PrincipalTok, nil)

	// Encrypted at rest; reads are audited.
	var raw map[string]interface{}
	require.NoError(t, e.a.DB.Table("child_protection_concerns").Where("id = ?", id).Take(&raw).Error)
	dump, _ := json.Marshal(raw)
	for _, plain := range []string{"bus", "Dwarka", "driver"} {
		require.NotContains(t, string(dump), plain)
	}
	require.NotZero(t, e.count(&model.AuditLog{}, "action = ? AND entity_type = ?", ActionSensitiveRead, "child_protection_concern"))
}

func TestPoliceVerificationAndAdmissionRegister(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PVR")
	other := e.seedSchool("PVR2")
	base := "/v1/schools/" + w.SchoolID
	missing := func() []string {
		var ids []string
		for _, r := range e.must(200, "GET", base+"/police-verifications/missing", w.PrincipalTok, nil).list() {
			ids = append(ids, r["userId"].(string))
		}
		return ids
	}
	require.Contains(t, missing(), w.Teacher1)
	require.Contains(t, missing(), w.Accountant)
	require.NotContains(t, missing(), w.Parent1, "parents are not staff")

	pv := base + "/users/" + w.Teacher1 + "/police-verification"
	e.must(400, "PUT", pv, w.PrincipalTok, map[string]string{"verifiedOn": "2099-01-01", "reference": "PS Dwarka 1"})
	e.must(400, "PUT", pv, w.PrincipalTok, map[string]string{"verifiedOn": "2026-02-30", "reference": "PS Dwarka 1"})
	e.must(400, "PUT", pv, w.PrincipalTok, map[string]string{"verifiedOn": "2026-02-01"})
	e.must(200, "PUT", pv, w.PrincipalTok, map[string]string{"verifiedOn": "2026-02-01", "reference": "PS Dwarka 1/2026"})
	require.NotContains(t, missing(), w.Teacher1)
	old := e.must(200, "GET", base+"/police-verifications/missing?olderThanYears=1", w.PrincipalTok, nil).list()
	require.NotEmpty(t, old)
	e.must(400, "GET", base+"/police-verifications/missing?olderThanYears=x", w.PrincipalTok, nil)
	e.must(400, "PUT", base+"/users/"+w.Student1+"/police-verification", w.PrincipalTok, map[string]string{"verifiedOn": "2026-02-01", "reference": "PS 1"})
	e.must(404, "PUT", base+"/users/"+other.Teacher1+"/police-verification", w.PrincipalTok, map[string]string{"verifiedOn": "2026-02-01", "reference": "PS 1"})
	e.must(403, "PUT", pv, w.Teacher2Tok, map[string]string{"verifiedOn": "2026-02-01", "reference": "PS 1"})
	e.must(403, "GET", base+"/police-verifications/missing", other.PrincipalTok, nil)
	// Clearing it puts the teacher back on the list.
	e.must(200, "PUT", pv, w.PrincipalTok, map[string]string{"verifiedOn": ""})
	require.Contains(t, missing(), w.Teacher1)

	// The register lists every admission, with the DOB proof; reading it is audited.
	e.must(200, "PUT", base+"/students/"+w.Student1, w.PrincipalTok, map[string]string{"dateOfBirth": "2015-04-02", "dobProof": "birth_certificate"})
	e.must(400, "PUT", base+"/students/"+w.Student1, w.PrincipalTok, map[string]string{"dobProof": "PASSPORT"})
	reg := e.must(200, "GET", base+"/admission-register", w.PrincipalTok, nil).list()
	require.Len(t, reg, 2)
	found := false
	for _, r := range reg {
		if r["userId"] == w.Student1 {
			found = true
			require.Equal(t, "BIRTH_CERTIFICATE", r["dobProof"])
		}
	}
	require.True(t, found)
	require.Empty(t, e.must(200, "GET", base+"/admission-register?to=2000-01-01", w.PrincipalTok, nil).list())
	e.must(400, "GET", base+"/admission-register?from=yesterday", w.PrincipalTok, nil)
	require.NotZero(t, e.count(&model.AuditLog{}, "action = ? AND route LIKE ?", ActionSensitiveRead, "%admission-register"))
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, other.PrincipalTok} {
		e.must(403, "GET", base+"/admission-register", tok, nil)
	}

	// The proof goes wherever the date of birth goes: a subject teacher
	// sees neither.
	e.must(201, "POST", base+"/classes/"+w.Class1+"/subjects", w.PrincipalTok, map[string]string{"subjectId": w.Science, "teacherId": w.Teacher2})
	st := e.must(200, "GET", base+"/students/"+w.Student1, w.Teacher2Tok, nil).m()
	require.Nil(t, st["dateOfBirth"])
	require.Nil(t, st["dobProof"])
	require.Equal(t, "BIRTH_CERTIFICATE", e.must(200, "GET", base+"/students/"+w.Student1, w.Teacher1Tok, nil).m()["dobProof"])
}

func TestFeeApprovalLocksTheYear(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("FAL")
	other := e.seedSchool("FAL2")
	base := "/v1/schools/" + w.SchoolID
	year := e.yearOf(w)
	ap := base + "/fees/approvals/" + year
	plan := map[string]interface{}{"academicYearId": year, "feeItemId": w.FeeItem, "amount": 1500, "frequency": "MONTHLY", "classIds": []string{w.Class1}}
	pol := map[string]interface{}{"dueDay": 5, "lateFeeType": "NONE", "partialPaymentAllowed": true, "paymentModes": []string{"CASH", "UPI"}, "receiptPrefix": "FAL/"}

	e.must(404, "GET", ap, w.AccountantTok, nil)
	var p1 model.FeePlan
	e.must(201, "POST", base+"/fee-plans", w.PrincipalTok, plan).json(&p1)

	e.must(400, "POST", ap, w.PrincipalTok, map[string]string{"approvedOn": "2099-01-01", "approvedBy": "Fee committee"})
	e.must(400, "POST", ap, w.PrincipalTok, map[string]string{"approvedOn": "2026-03-15", "approvedBy": "x"})
	e.must(403, "POST", ap, w.AccountantTok, map[string]string{"approvedOn": "2026-03-15", "approvedBy": "School Level Fee Regulation Committee"})
	got := e.must(200, "POST", ap, w.PrincipalTok, map[string]string{
		"approvedOn": "2026-03-15", "approvedBy": "School Level Fee Regulation Committee", "reference": "SLFRC/2026/1"}).m()
	require.Equal(t, true, got["locked"])
	require.Equal(t, "CONFLICT", e.req("POST", ap, w.PrincipalTok, map[string]string{"approvedOn": "2026-03-15", "approvedBy": "Committee again"}).errCode())
	require.Equal(t, true, e.must(200, "GET", ap, w.AccountantTok, nil).m()["locked"])

	// Locked: no new plan, no deleted plan, no policy change.
	require.Equal(t, "CONFLICT", e.req("POST", base+"/fee-plans", w.PrincipalTok, map[string]interface{}{
		"academicYearId": year, "feeItemId": w.FeeItem, "amount": 2000, "frequency": "MONTHLY", "classIds": []string{w.Class2}}).errCode())
	require.Equal(t, "CONFLICT", e.req("DELETE", base+"/fee-plans/"+p1.ID, w.PrincipalTok, nil).errCode())
	require.Equal(t, "CONFLICT", e.req("PUT", base+"/fee-policy?academicYearId="+year, w.PrincipalTok, pol).errCode())
	require.Equal(t, "CONFLICT", e.req("POST", base+"/fee-items", w.PrincipalTok, map[string]interface{}{"academicYearId": year, "name": "Smart class fee", "amount": 500}).errCode())
	// Billing from the approved plan goes on.
	e.must(200, "POST", base+"/fee-plans/"+p1.ID+"/generate", w.PrincipalTok, nil)

	// Only the platform admin unlocks, with a reason.
	e.must(403, "POST", ap+"/unlock", w.PrincipalTok, map[string]string{"reason": "Committee approved a revision"})
	e.must(400, "POST", ap+"/unlock", e.admin, map[string]string{"reason": "because"})
	un := e.must(200, "POST", ap+"/unlock", e.admin, map[string]string{"reason": "Committee approved a revision on 1 June"}).m()
	require.Equal(t, false, un["locked"])
	require.Equal(t, "CONFLICT", e.req("POST", ap+"/unlock", e.admin, map[string]string{"reason": "Committee approved a revision on 1 June"}).errCode())
	e.must(200, "PUT", base+"/fee-policy?academicYearId="+year, w.PrincipalTok, pol)

	// Other school.
	e.must(404, "POST", "/v1/schools/"+other.SchoolID+"/fees/approvals/"+year, other.PrincipalTok, map[string]string{"approvedOn": "2026-03-15", "approvedBy": "Fee committee"})
	e.must(403, "GET", ap, other.PrincipalTok, nil)
}

func TestAuditLogSealsDetectTampering(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("ASL")
	base := "/v1/schools/" + w.SchoolID
	ctx := context.Background()

	// Seal everything written so far, as the hourly job does the next day.
	res, err := e.a.AuditRecorder.Seal(ctx, time.Now().Add(48*time.Hour))
	require.NoError(t, err)
	require.NotZero(t, res.DaysSealed)
	v := e.must(200, "GET", base+"/audit-logs/verify", w.PrincipalTok, nil).m()
	require.Equal(t, true, v["ok"], v)
	require.NotZero(t, v["rowsChecked"])
	require.NotEmpty(t, v["chainHead"])
	// Sealing again adds nothing.
	again, err := e.a.AuditRecorder.Seal(ctx, time.Now().Add(48*time.Hour))
	require.NoError(t, err)
	require.Zero(t, again.DaysSealed)

	// Someone edits a row in the database.
	var row model.AuditLog
	require.NoError(t, e.a.DB.Where("school_id = ?", w.SchoolID).Order("created_at").First(&row).Error)
	require.NoError(t, e.a.DB.Model(&model.AuditLog{}).Where("id = ?", row.ID).Update("action", "NOTHING_TO_SEE").Error)
	v = e.must(200, "GET", base+"/audit-logs/verify", w.PrincipalTok, nil).m()
	require.Equal(t, false, v["ok"])
	require.Contains(t, v["problems"].([]interface{})[0].(map[string]interface{})["reason"], "changed")

	// ... or deletes it.
	require.NoError(t, e.a.DB.Where("id = ?", row.ID).Delete(&model.AuditLog{}).Error)
	v = e.must(200, "GET", base+"/audit-logs/verify", w.PrincipalTok, nil).m()
	require.Contains(t, v["problems"].([]interface{})[0].(map[string]interface{})["reason"], "deleted")

	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok} {
		e.must(403, "GET", base+"/audit-logs/verify", tok, nil)
	}
}
