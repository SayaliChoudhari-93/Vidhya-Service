package web

import (
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// Date of birth is readable only by ADMIN, PRINCIPAL, the student's class
// teacher, the student and their parent. Subject teachers still get contact
// details, address and blood group, but not the date of birth.
func TestDateOfBirthOnlyForAdminPrincipalClassTeacherSelfAndParent(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("DOB")
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "PUT", base+"/students/"+w.Student1, w.PrincipalTok, map[string]interface{}{
		"dateOfBirth": "2013-02-14", "address": "12 Rajpath", "bloodGroup": "B+",
	})
	one := base + "/students/" + w.Student1
	// Teacher1 is class teacher of 10-A (Student1); Teacher2 teaches Science there.
	e.must(201, "POST", base+"/classes/"+w.Class1+"/subjects", w.PrincipalTok, map[string]string{"subjectId": w.Science, "teacherId": w.Teacher2})

	sees := func(tok string) map[string]interface{} {
		t.Helper()
		return e.must(200, "GET", one, tok, nil).m()
	}
	for name, tok := range map[string]string{"admin": e.admin, "principal": w.PrincipalTok, "class teacher": w.Teacher1Tok,
		"student": w.Student1Tok, "parent": w.Parent1Tok} {
		require.Equal(t, "2013-02-14", sees(tok)["dateOfBirth"].(string)[:10], name)
	}

	teacher := sees(w.Teacher2Tok)
	require.NotContains(t, teacher, "dateOfBirth", "a subject teacher does not see it")
	require.NotEmpty(t, teacher["email"], "teachers keep contact details")
	require.Equal(t, "12 Rajpath", teacher["address"], "every teacher of the student sees the address")
	require.Equal(t, "B+", teacher["bloodGroup"])
	require.NotContains(t, sees(w.AccountantTok), "dateOfBirth")

	// Lists and the parent's children list follow the same rule.
	for _, tok := range []string{w.Teacher2Tok, w.AccountantTok} {
		for _, s := range e.must(200, "GET", base+"/students?classId="+w.Class1, tok, nil).list() {
			require.NotContains(t, s, "dateOfBirth")
		}
	}
	for name, tok := range map[string]string{"principal": w.PrincipalTok, "class teacher": w.Teacher1Tok} {
		found := false
		for _, s := range e.must(200, "GET", base+"/students?classId="+w.Class1, tok, nil).list() {
			if s["userId"] == w.Student1 {
				found = s["dateOfBirth"] != nil
			}
		}
		require.True(t, found, "%s sees date of birth in the list", name)
	}
	for _, c := range e.must(200, "GET", base+"/parents/"+w.Parent1+"/children", w.Teacher2Tok, nil).list() {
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

// Parents' phone and email: teachers of the student, and the accountant only
// for students with fees due (also in the outstanding-fees report).
func TestParentContacts(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PCT")
	other := e.seedSchool("PCT2")
	base := "/v1/schools/" + w.SchoolID
	p1 := base + "/students/" + w.Student1 + "/parents"
	p2 := base + "/students/" + w.Student2 + "/parents"

	for name, tok := range map[string]string{"admin": e.admin, "principal": w.PrincipalTok, "class teacher": w.Teacher1Tok, "accountant (dues)": w.AccountantTok} {
		got := e.must(200, "GET", p1, tok, nil).list()
		require.Len(t, got, 1, name)
		require.Equal(t, w.Parent1, got[0]["userId"], name)
		require.NotEmpty(t, got[0]["phone"], name)
		require.NotEmpty(t, got[0]["email"], name)
	}
	require.Empty(t, e.must(200, "GET", p2, w.PrincipalTok, nil).list(), "Student2 has no parent linked")

	// Teachers only for students they teach; never students, parents or another school.
	e.must(403, "GET", p1, w.Teacher2Tok, nil)
	e.must(403, "GET", p1, w.Student1Tok, nil)
	e.must(403, "GET", p1, w.Parent1Tok, nil)
	e.must(403, "GET", p1, other.PrincipalTok, nil)
	e.must(403, "GET", p1, other.AccountantTok, nil)

	// Student2 owes nothing: the accountant may not see the parents.
	e.must(403, "GET", p2, w.AccountantTok, nil)

	// The outstanding report carries parent contacts for students with dues.
	rep := e.must(200, "GET", base+"/fees/outstanding", w.AccountantTok, nil).m()
	students := rep["students"].([]interface{})
	require.Len(t, students, 1)
	row := students[0].(map[string]interface{})
	require.Equal(t, w.Student1, row["studentUserId"])
	parents := row["parents"].([]interface{})
	require.Len(t, parents, 1)
	require.Equal(t, w.Parent1, parents[0].(map[string]interface{})["userId"])

	// Once the fee is paid the accountant loses access.
	e.must(201, "POST", base+"/students/"+w.Student1+"/payments", w.AccountantTok, map[string]interface{}{
		"amount": 12000, "mode": "CASH", "allocations": []map[string]interface{}{{"studentFeeId": w.StudentFee, "amount": 12000}}})
	e.must(403, "GET", p1, w.AccountantTok, nil)
	e.must(200, "GET", p1, w.Teacher1Tok, nil)
}

// Reads of date of birth, address or blood group are audited: one row per
// request naming every student returned; phone and email alone are not.
// Only ADMIN and PRINCIPAL can read the log, and they can filter it.
func TestSensitiveReadsAreAudited(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("RDA")
	other := e.seedSchool("RDA2")
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "PUT", base+"/students/"+w.Student1, w.PrincipalTok, map[string]interface{}{"dateOfBirth": "2013-02-14", "address": "12 Rajpath"})
	e.must(200, "PUT", base+"/students/"+w.Student2, w.PrincipalTok, map[string]interface{}{"bloodGroup": "O+"})
	reads := func(where ...interface{}) []model.AuditLog {
		t.Helper()
		var rows []model.AuditLog
		q := e.a.DB.Where("action = ? AND school_id = ?", ActionSensitiveRead, w.SchoolID)
		if len(where) > 0 {
			q = q.Where(where[0], where[1:]...)
		}
		require.NoError(t, q.Order("created_at").Find(&rows).Error)
		return rows
	}
	require.Empty(t, reads(), "writes are not reads")

	// One record: one row, with the fields actually returned.
	e.must(200, "GET", base+"/students/"+w.Student1, w.Teacher1Tok, nil) // class teacher
	rows := reads("actor_id = ?", w.Teacher1)
	require.Len(t, rows, 1)
	require.Equal(t, w.Student1, rows[0].EntityID)
	require.Equal(t, "TEACHER", rows[0].ActorRole)
	require.Contains(t, rows[0].Route, "/v1/schools/{school_id}/students/{student_id}")
	require.Contains(t, rows[0].Details, `"fields":["address","dateOfBirth"]`)

	// A list: one row naming both students.
	e.must(200, "GET", base+"/students", w.PrincipalTok, nil)
	rows = reads("actor_id = ?", w.Principal)
	require.Len(t, rows, 1)
	require.Empty(t, rows[0].EntityID)
	require.Contains(t, rows[0].Details, w.Student1)
	require.Contains(t, rows[0].Details, w.Student2)
	require.Contains(t, rows[0].Details, `"count":2`)

	// Nothing sensitive returned, nothing logged: the accountant gets the
	// address of Student1 though, so that read is logged without date of birth.
	e.must(200, "GET", base+"/students/"+w.Student1, w.AccountantTok, nil)
	rows = reads("actor_id = ?", w.Accountant)
	require.Len(t, rows, 1)
	require.Contains(t, rows[0].Details, `"fields":["address"]`)
	e.must(200, "GET", base+"/students/search?q=Stu", w.PrincipalTok, nil) // names only
	require.Len(t, reads("actor_id = ?", w.Principal), 1)

	// A download of the full record is a read too.
	e.must(200, "GET", base+"/students/"+w.Student2+"/export", w.PrincipalTok, nil)
	rows = reads("actor_id = ? AND entity_id = ?", w.Principal, w.Student2)
	require.Len(t, rows, 1)
	require.Contains(t, rows[0].Details, `"export":true`)

	// The principal's reads are in the log the admin sees; filters work.
	got := e.must(200, "GET", base+"/audit-logs?action=SENSITIVE_READ&actorRole=PRINCIPAL", e.admin, nil).list()
	require.Len(t, got, 2)
	got = e.must(200, "GET", base+"/audit-logs?action=sensitive_read&studentId="+w.Student2, w.PrincipalTok, nil).list()
	require.Len(t, got, 2, "the list read and the export both name Student2")
	got = e.must(200, "GET", base+"/audit-logs?actorId="+w.Teacher1+"&from=2000-01-01&to=2999-12-31", w.PrincipalTok, nil).list()
	require.Len(t, got, 1)
	e.must(400, "GET", base+"/audit-logs?studentId=%25", w.PrincipalTok, nil)
	e.must(400, "GET", base+"/audit-logs?from=yesterday", w.PrincipalTok, nil)

	// Nobody else may read the log.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Student1Tok, w.Parent1Tok, other.PrincipalTok} {
		e.must(403, "GET", base+"/audit-logs", tok, nil)
	}
}
