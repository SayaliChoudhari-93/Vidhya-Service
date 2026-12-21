package web

import (
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// Date of birth is readable only by ADMIN, PRINCIPAL, the student and their
// parent. Teachers still get contact details.
func TestDateOfBirthOnlyForAdminPrincipalSelfAndParent(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("DOB")
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "PUT", base+"/students/"+w.Student1, w.PrincipalTok, map[string]interface{}{
		"dateOfBirth": "2013-02-14", "address": "12 Rajpath", "bloodGroup": "B+",
	})
	one := base + "/students/" + w.Student1

	sees := func(tok string) map[string]interface{} {
		t.Helper()
		return e.must(200, "GET", one, tok, nil).m()
	}
	for name, tok := range map[string]string{"admin": e.admin, "principal": w.PrincipalTok, "student": w.Student1Tok, "parent": w.Parent1Tok} {
		require.Equal(t, "2013-02-14", sees(tok)["dateOfBirth"].(string)[:10], name)
	}

	teacher := sees(w.Teacher1Tok)
	require.NotContains(t, teacher, "dateOfBirth")
	require.NotEmpty(t, teacher["email"], "teachers keep contact details")
	require.NotContains(t, sees(w.AccountantTok), "dateOfBirth")

	// Lists and the parent's children list follow the same rule.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok} {
		for _, s := range e.must(200, "GET", base+"/students?classId="+w.Class1, tok, nil).list() {
			require.NotContains(t, s, "dateOfBirth")
		}
	}
	found := false
	for _, s := range e.must(200, "GET", base+"/students?classId="+w.Class1, w.PrincipalTok, nil).list() {
		if s["userId"] == w.Student1 {
			found = s["dateOfBirth"] != nil
		}
	}
	require.True(t, found, "principal sees date of birth in the list")
	for _, c := range e.must(200, "GET", base+"/parents/"+w.Parent1+"/children", w.Teacher1Tok, nil).list() {
		require.NotContains(t, c, "dateOfBirth")
	}
	require.NotNil(t, e.must(200, "GET", base+"/parents/"+w.Parent1+"/children", w.Parent1Tok, nil).list()[0]["dateOfBirth"])

	// Even a STAFF role with the full student profile never sees it.
	role := e.customRole(w, "Counsellor", model.PermStudentsDirectory, model.PermStudentsProfile)
	staff := e.staffUser(w, "Coun")
	e.assign(w, staff, role, w.Class1)
	got := e.must(200, "GET", one, e.tokenFor(staff), nil).m()
	require.NotContains(t, got, "dateOfBirth")
	require.Equal(t, "12 Rajpath", got["address"])

	// The other student cannot read Student1 at all.
	e.must(403, "GET", one, w.Student2Tok, nil)
}

// list decodes a JSON array of objects.
func (r resp) list() []map[string]interface{} {
	var out []map[string]interface{}
	r.json(&out)
	return out
}

// Only ADMIN and PRINCIPAL can change a date of birth; a teacher cannot.
func TestOnlyStaffCorrectDateOfBirth(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("DOBW")
	one := "/v1/schools/" + w.SchoolID + "/students/" + w.Student1
	e.must(403, "PUT", one, w.Teacher1Tok, map[string]interface{}{"dateOfBirth": "2013-02-14"})
	e.must(403, "PUT", one, w.Student1Tok, map[string]interface{}{"dateOfBirth": "2013-02-14"})
	other := e.seedSchool("DOBX")
	e.must(403, "PUT", one, other.PrincipalTok, map[string]interface{}{"dateOfBirth": "2013-02-14"})
	e.must(200, "PUT", one, w.PrincipalTok, map[string]interface{}{"dateOfBirth": "2013-02-14"})
	e.must(200, "PUT", one, w.PrincipalTok, map[string]interface{}{"dateOfBirth": ""})
	require.NotContains(t, e.must(200, "GET", one, w.PrincipalTok, nil).m(), "dateOfBirth")
}
