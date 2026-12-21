package web

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A court order bars Parent1 from Student1: the parent loses every view of
// the child, teachers stop being offered that contact but are told who is
// barred; lifting restores access.
func TestParentBlock(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PBL")
	other := e.seedSchool("PBL2")
	base := "/v1/schools/" + w.SchoolID
	child := base + "/students/" + w.Student1
	blocks := child + "/parent-blocks"
	body := map[string]string{"parentUserId": w.Parent1, "reason": "Family court order restraining contact", "orderReference": "Saket Family Court, case 114/2026"}

	e.must(200, "GET", child, w.Parent1Tok, nil)
	require.Len(t, e.must(200, "GET", base+"/me/children", w.Parent1Tok, nil).list(), 1)
	require.Len(t, e.must(200, "GET", child+"/parents", w.Teacher1Tok, nil).list(), 1)

	for _, tok := range []string{w.Teacher1Tok, w.Parent1Tok, w.AccountantTok, other.PrincipalTok} {
		e.must(403, "POST", blocks, tok, body)
	}
	e.must(400, "POST", blocks, w.PrincipalTok, map[string]string{"parentUserId": w.Parent1, "reason": "short"})
	e.must(404, "POST", blocks, w.PrincipalTok, map[string]string{"parentUserId": other.Parent1, "reason": "Family court order restraining contact"})
	blk := e.must(201, "POST", blocks, w.PrincipalTok, body).m()
	e.must(409, "POST", blocks, w.PrincipalTok, body)

	// The parent sees nothing of the child any more.
	e.must(403, "GET", child, w.Parent1Tok, nil)
	e.must(403, "GET", child+"/attendance", w.Parent1Tok, nil)
	e.must(403, "GET", child+"/sensitive-profile", w.Parent1Tok, nil)
	require.Empty(t, e.must(200, "GET", base+"/me/children", w.Parent1Tok, nil).list())
	// Teachers are not offered the contact, but are told who is barred, without the court details.
	require.Empty(t, e.must(200, "GET", child+"/parents", w.Teacher1Tok, nil).list())
	tv := e.must(200, "GET", blocks, w.Teacher1Tok, nil).list()
	require.Len(t, tv, 1)
	require.Equal(t, w.Parent1, tv[0]["parentUserId"])
	require.NotEmpty(t, tv[0]["parentFirstName"])
	require.Empty(t, tv[0]["reason"])
	require.Nil(t, tv[0]["orderReference"])
	e.must(403, "GET", blocks, w.Teacher2Tok, nil)
	e.must(403, "GET", blocks, w.Parent1Tok, nil)
	e.must(403, "GET", blocks, other.PrincipalTok, nil)
	pv := e.must(200, "GET", blocks, w.PrincipalTok, nil).list()
	require.Equal(t, "Saket Family Court, case 114/2026", pv[0]["orderReference"])

	// Lift.
	lift := blocks + "/" + blk["id"].(string) + "/lift"
	e.must(400, "POST", lift, w.PrincipalTok, map[string]string{"reason": "no"})
	e.must(403, "POST", lift, other.PrincipalTok, map[string]string{"reason": "Order set aside on appeal"})
	e.must(404, "POST", blocks+"/nope/lift", w.PrincipalTok, map[string]string{"reason": "Order set aside on appeal"})
	e.must(204, "POST", lift, w.PrincipalTok, map[string]string{"reason": "Order set aside on appeal"})
	e.must(404, "POST", lift, w.PrincipalTok, map[string]string{"reason": "Order set aside on appeal"})
	e.must(200, "GET", child, w.Parent1Tok, nil)
	require.Empty(t, e.must(200, "GET", blocks, w.Teacher1Tok, nil).list(), "teachers see active blocks only")
	require.Len(t, e.must(200, "GET", blocks, w.PrincipalTok, nil).list(), 1, "history kept for the office")
}

// Decision R: the office can list current students without a consent;
// nothing else is held back.
func TestStudentsWithoutConsent(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("CNS")
	other := e.seedSchool("CNS2")
	base := "/v1/schools/" + w.SchoolID
	ids := func(tok, q string) []string {
		t.Helper()
		var out []string
		for _, s := range e.must(200, "GET", base+"/consents/missing"+q, tok, nil).list() {
			out = append(out, s["userId"].(string))
		}
		return out
	}
	require.ElementsMatch(t, []string{w.Student1, w.Student2}, ids(w.PrincipalTok, ""))
	e.must(201, "POST", base+"/consents", w.PrincipalTok, map[string]interface{}{"studentUserId": w.Student1, "consentType": "DATA_PROCESSING", "granted": true})
	e.must(201, "POST", base+"/consents", w.PrincipalTok, map[string]interface{}{"studentUserId": w.Student2, "consentType": "DATA_PROCESSING", "granted": false})
	require.Equal(t, []string{w.Student2}, ids(w.PrincipalTok, ""), "a refusal is not a consent")
	require.ElementsMatch(t, []string{w.Student1, w.Student2}, ids(w.PrincipalTok, "?consentType=PHOTO"))
	// A student who left drops off the list.
	e.must(200, "POST", base+"/students/"+w.Student2+"/exit", w.PrincipalTok, map[string]string{"reason": "WITHDRAWN"})
	require.Empty(t, ids(w.PrincipalTok, ""))
	// Schoolwork carries on without consent.
	e.must(200, "GET", base+"/students/"+w.Student1+"/attendance", w.Parent1Tok, nil)

	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, other.PrincipalTok} {
		e.must(403, "GET", base+"/consents/missing", tok, nil)
	}
}
