package web

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/services/sensitive"
)

func validAadhaar(first11 string) string { return first11 + string(sensitive.VerhoeffDigit(first11)) }

// Aadhaar, category and medical details: who records them, who sees which
// part, the reveal with a reason, and that nothing is stored in the clear.
func TestSensitiveProfileRolesAndMasking(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("SPR")
	other := e.seedSchool("SPR2")
	base := "/v1/schools/" + w.SchoolID
	path := base + "/students/" + w.Student1 + "/sensitive-profile"
	reveal := base + "/students/" + w.Student1 + "/aadhaar/reveal"
	// Teacher1 is class teacher of Student1's division; Teacher2 becomes a
	// subject teacher there.
	e.must(201, "POST", base+"/classes/"+w.Class1+"/subjects", w.PrincipalTok, map[string]string{"subjectId": w.Science, "teacherId": w.Teacher2})
	n := validAadhaar("23412341234")

	// The office records everything.
	got := e.must(200, "PUT", path, w.PrincipalTok, map[string]interface{}{
		"aadhaar": n[:4] + " " + n[4:8] + " " + n[8:], "category": "EWS", "rteQuota": true,
		"allergies": "Peanuts", "emergencyConditions": "Asthma, inhaler in bag", "medicalNotes": "Needs front-row seat (eyesight)",
	}).m()
	require.Equal(t, "XXXX-XXXX-"+n[8:], got["aadhaar"])

	view := func(tok string) map[string]interface{} {
		t.Helper()
		return e.must(200, "GET", path, tok, nil).m()
	}
	for name, tok := range map[string]string{"admin": e.admin, "principal": w.PrincipalTok, "student": w.Student1Tok, "parent": w.Parent1Tok} {
		v := view(tok)
		require.Equal(t, "XXXX-XXXX-"+n[8:], v["aadhaar"], name)
		require.Equal(t, "EWS", v["category"], name)
		require.Equal(t, true, v["rteQuota"], name)
		require.Equal(t, "Peanuts", v["allergies"], name)
		require.Equal(t, "Needs front-row seat (eyesight)", v["medicalNotes"], name)
	}
	ct := view(w.Teacher1Tok)
	require.Equal(t, "Peanuts", ct["allergies"])
	require.Equal(t, "Asthma, inhaler in bag", ct["emergencyConditions"])
	require.Equal(t, "Needs front-row seat (eyesight)", ct["medicalNotes"], "class teacher sees medical notes")
	require.Nil(t, ct["aadhaar"])
	require.Nil(t, ct["category"])
	require.Nil(t, ct["rteQuota"])
	require.ElementsMatch(t, []interface{}{"healthAlerts", "medicalNotes", "accommodations"}, ct["sections"])

	st := view(w.Teacher2Tok)
	require.Equal(t, "Peanuts", st["allergies"], "every teacher of the child sees allergies")
	require.Equal(t, "Asthma, inhaler in bag", st["emergencyConditions"])
	require.Nil(t, st["medicalNotes"], "subject teacher does not see medical notes")
	require.ElementsMatch(t, []interface{}{"healthAlerts", "accommodations"}, st["sections"])
	require.Nil(t, st["aadhaar"])
	require.Nil(t, st["category"])

	acc := view(w.AccountantTok)
	require.Equal(t, "EWS", acc["category"], "accountant sees the category (RTE fee waiver)")
	require.Equal(t, true, acc["rteQuota"])
	for _, f := range []string{"aadhaar", "allergies", "emergencyConditions", "medicalNotes"} {
		require.Nil(t, acc[f], f)
	}

	// The full response body never carries the full number on a GET.
	for _, tok := range []string{e.admin, w.PrincipalTok, w.Parent1Tok, w.Teacher1Tok, w.AccountantTok} {
		require.NotContains(t, e.must(200, "GET", path, tok, nil).Body.String(), n)
	}

	// Who may not read at all: another student, teachers of other divisions,
	// another school, STAFF.
	e.must(403, "GET", path, w.Student2Tok, nil)
	e.must(403, "GET", base+"/students/"+w.Student2+"/sensitive-profile", w.Teacher1Tok, nil)
	e.must(403, "GET", path, other.PrincipalTok, nil)
	e.must(403, "GET", path, other.AccountantTok, nil)
	staffID := e.staffUser(w, "Clerk")
	e.assign(w, staffID, e.customRole(w, "Front office", model.PermStudentsDirectory))
	e.must(403, "GET", path, e.tokenFor(staffID), nil)

	// Reveal: office only, with a reason.
	e.must(400, "POST", reveal, w.PrincipalTok, map[string]string{"reason": "board"})
	e.must(400, "POST", reveal, w.PrincipalTok, map[string]string{"reason": strings.Repeat("x", 301)})
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok, other.PrincipalTok} {
		e.must(403, "POST", reveal, tok, map[string]string{"reason": "Board registration form"})
	}
	full := e.must(200, "POST", reveal, w.PrincipalTok, map[string]string{"reason": "CBSE class X registration"}).m()
	require.Equal(t, n, full["aadhaar"])
	e.must(404, "POST", base+"/students/"+w.Student2+"/aadhaar/reveal", w.PrincipalTok, map[string]string{"reason": "CBSE class X registration"})

	// Nothing readable at rest.
	var raw map[string]interface{}
	require.NoError(t, e.a.DB.Table("student_sensitive_profiles").Where("student_user_id = ?", w.Student1).Take(&raw).Error)
	dump, _ := json.Marshal(raw)
	for _, plain := range []string{n, "Peanuts", "Asthma", "eyesight"} {
		require.NotContains(t, string(dump), plain)
	}
	// A short value can turn up by chance inside random base64 ciphertext;
	// as a whole JSON value (in quotes, never in base64) it must not.
	require.NotContains(t, string(dump), `"EWS"`)
}

// A parent may update medical details directly (no approval), but not
// Aadhaar or category; the student and teachers may not write at all.
func TestSensitiveProfileWhoWrites(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("SPW")
	other := e.seedSchool("SPW2")
	base := "/v1/schools/" + w.SchoolID
	path := base + "/students/" + w.Student1 + "/sensitive-profile"

	got := e.must(200, "PUT", path, w.Parent1Tok, map[string]string{"allergies": "Bee stings", "medicalNotes": "Type 1 diabetes"}).m()
	require.Equal(t, "Bee stings", got["allergies"])
	require.Equal(t, "Type 1 diabetes", got["medicalNotes"])
	require.Equal(t, "Bee stings", e.must(200, "GET", path, w.Teacher1Tok, nil).m()["allergies"], "teachers see it at once")

	require.Equal(t, "FORBIDDEN", e.req("PUT", path, w.Parent1Tok, map[string]string{"aadhaar": validAadhaar("23412341234")}).errCode())
	require.Equal(t, "FORBIDDEN", e.req("PUT", path, w.Parent1Tok, map[string]string{"category": "GENERAL"}).errCode())
	require.Equal(t, "FORBIDDEN", e.req("PUT", path, w.Parent1Tok, map[string]interface{}{"rteQuota": false}).errCode())
	for name, tok := range map[string]string{"student": w.Student1Tok, "class teacher": w.Teacher1Tok, "accountant": w.AccountantTok,
		"other principal": other.PrincipalTok, "other parent": other.Parent1Tok} {
		e.must(403, "PUT", path, tok, map[string]string{"allergies": "x"})
		_ = name
	}
	// A parent of another child of the school.
	e.must(403, "PUT", base+"/students/"+w.Student2+"/sensitive-profile", w.Parent1Tok, map[string]string{"allergies": "x"})

	// Disability accommodations (RPwD Act): the parent records them, every
	// teacher of the child sees them, the accountant does not.
	e.must(201, "POST", base+"/classes/"+w.Class1+"/subjects", w.PrincipalTok, map[string]string{"subjectId": w.Science, "teacherId": w.Teacher2})
	got = e.must(200, "PUT", path, w.Parent1Tok, map[string]string{"accommodations": "Extra 20 minutes in exams; a scribe"}).m()
	require.Equal(t, "Extra 20 minutes in exams; a scribe", got["accommodations"])
	for _, tok := range []string{w.Teacher1Tok, w.Teacher2Tok, w.PrincipalTok} {
		require.Equal(t, "Extra 20 minutes in exams; a scribe", e.must(200, "GET", path, tok, nil).m()["accommodations"], e.must(200, "GET", path, tok, nil).Body.String())
	}
	require.Nil(t, e.must(200, "GET", path, w.AccountantTok, nil).m()["accommodations"])
	e.must(400, "PUT", path, w.Parent1Tok, map[string]string{"accommodations": strings.Repeat("x", 1001)})
	var acc map[string]interface{}
	require.NoError(t, e.a.DB.Table("student_sensitive_profiles").Where("student_user_id = ?", w.Student1).Take(&acc).Error)
	dump, _ := json.Marshal(acc)
	require.NotContains(t, string(dump), "scribe", "accommodations are encrypted at rest")

	// A minority institution (Art. 30) records no RTE quota admission.
	e.must(200, "PUT", base+"/settings", w.PrincipalTok, map[string]bool{"minorityInstitution": true})
	e.must(400, "PUT", path, w.PrincipalTok, map[string]interface{}{"category": "EWS", "rteQuota": true})
	e.must(200, "PUT", path, w.PrincipalTok, map[string]interface{}{"category": "EWS"})
	e.must(200, "PUT", base+"/settings", w.PrincipalTok, map[string]bool{"minorityInstitution": false})
	e.must(200, "PUT", path, w.PrincipalTok, map[string]interface{}{"category": "EWS", "rteQuota": true})

	// Validation and duplicates.
	e.must(400, "PUT", path, w.PrincipalTok, map[string]string{"aadhaar": "1234 5678 9012"})
	e.must(400, "PUT", path, w.PrincipalTok, map[string]interface{}{"category": "GENERAL", "rteQuota": true})
	e.must(400, "PUT", path, w.PrincipalTok, map[string]string{})
	n := validAadhaar("98765432101")
	e.must(200, "PUT", path, w.PrincipalTok, map[string]string{"aadhaar": n})
	require.Equal(t, "CONFLICT", e.req("PUT", base+"/students/"+w.Student2+"/sensitive-profile", w.PrincipalTok, map[string]string{"aadhaar": n}).errCode())

	// Parent's later edit keeps what the office recorded.
	e.must(200, "PUT", path, w.Parent1Tok, map[string]string{"allergies": ""})
	v := e.must(200, "GET", path, w.PrincipalTok, nil).m()
	require.Nil(t, v["allergies"], "cleared")
	require.Equal(t, "Type 1 diabetes", v["medicalNotes"])
	require.Equal(t, "XXXX-XXXX-"+n[8:], v["aadhaar"])
}

// Reads of recorded values and every reveal are in the audit log, with
// the reveal's reason; the values themselves never are.
func TestSensitiveProfileReadsAndRevealsAreAudited(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("SPA")
	base := "/v1/schools/" + w.SchoolID
	path := base + "/students/" + w.Student1 + "/sensitive-profile"
	n := validAadhaar("34567834567")
	e.must(200, "PUT", path, w.PrincipalTok, map[string]string{"aadhaar": n, "allergies": "Latex"})

	rows := func() []model.AuditLog {
		var out []model.AuditLog
		require.NoError(t, e.a.DB.Where("action = ? AND school_id = ? AND entity_id = ?", ActionSensitiveRead, w.SchoolID, w.Student1).
			Order("created_at").Find(&out).Error)
		return out
	}
	before := len(rows())
	e.must(200, "GET", path, w.Teacher1Tok, nil)
	after := rows()
	require.Len(t, after, before+1)
	last := after[len(after)-1]
	require.Equal(t, w.Teacher1, *last.ActorID)
	require.Contains(t, last.Details, `"allergies"`)
	require.NotContains(t, last.Details, "aadhaar", "the teacher did not receive Aadhaar")

	e.must(200, "POST", base+"/students/"+w.Student1+"/aadhaar/reveal", w.PrincipalTok, map[string]string{"reason": "Scholarship application"})
	all := rows()
	rev := all[len(all)-1]
	require.Equal(t, w.Principal, *rev.ActorID)
	require.Contains(t, rev.Details, `"aadhaarFull"`)
	require.Contains(t, rev.Details, "Scholarship application")

	// No audit row anywhere holds the number or the allergy text.
	var logs []model.AuditLog
	require.NoError(t, e.a.DB.Where("school_id = ?", w.SchoolID).Find(&logs).Error)
	for _, l := range logs {
		require.NotContains(t, l.Details, n)
		require.NotContains(t, l.Details, "Latex")
	}

	// A student with nothing recorded: reading writes no audit row.
	var cnt int64
	e.a.DB.Model(&model.AuditLog{}).Where("action = ? AND entity_id = ?", ActionSensitiveRead, w.Student2).Count(&cnt)
	e.must(200, "GET", base+"/students/"+w.Student2+"/sensitive-profile", w.PrincipalTok, nil)
	var cnt2 int64
	e.a.DB.Model(&model.AuditLog{}).Where("action = ? AND entity_id = ?", ActionSensitiveRead, w.Student2).Count(&cnt2)
	require.Equal(t, cnt, cnt2)
}

// Decision Q: teachers read address and blood group one student at a time,
// never as a class list; the office still gets them in lists.
func TestTeacherListsCarryNoAddresses(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("TLA")
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "PUT", base+"/students/"+w.Student1, w.PrincipalTok, map[string]interface{}{"address": "12 Rajpath", "bloodGroup": "B+"})

	one := e.must(200, "GET", base+"/students/"+w.Student1, w.Teacher1Tok, nil).m()
	require.Equal(t, "12 Rajpath", one["address"])
	require.Equal(t, "B+", one["bloodGroup"])

	find := func(tok string) map[string]interface{} {
		t.Helper()
		for _, s := range e.must(200, "GET", base+"/students?classId="+w.Class1, tok, nil).list() {
			if s["userId"] == w.Student1 {
				return s
			}
		}
		t.Fatalf("student not in list")
		return nil
	}
	tl := find(w.Teacher1Tok)
	require.Nil(t, tl["address"])
	require.Nil(t, tl["bloodGroup"])
	require.NotEmpty(t, tl["email"], "contact details stay")
	pl := find(w.PrincipalTok)
	require.Equal(t, "12 Rajpath", pl["address"])

	// Decision S: the accountant gets neither, in lists or one at a time.
	al := find(w.AccountantTok)
	require.Nil(t, al["address"])
	require.Nil(t, al["bloodGroup"])
	require.NotEmpty(t, al["email"])
	ao := e.must(200, "GET", base+"/students/"+w.Student1, w.AccountantTok, nil).m()
	require.Nil(t, ao["address"])
	require.Nil(t, ao["bloodGroup"])
}
