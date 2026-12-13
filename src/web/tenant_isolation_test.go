package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// Tenant isolation: a user of school A must never read or change data of
// school B, whether by using B's path (403) or by smuggling B's resource IDs
// into A's path (404 - we do not confirm that the ID exists).
func TestTenantIsolation(t *testing.T) {
	e := newTestEnv(t, nil)
	a := e.seedSchool("ALPHA")
	b := e.seedSchool("BRAVO")
	pathA := "/v1/schools/" + a.SchoolID
	pathB := "/v1/schools/" + b.SchoolID

	t.Run("foreign school path is forbidden for every non-admin role", func(t *testing.T) {
		for name, tok := range map[string]string{
			"principal": a.PrincipalTok, "teacher": a.Teacher1Tok, "student": a.Student1Tok, "parent": a.Parent1Tok,
		} {
			for _, p := range []string{pathB, pathB + "/students/" + b.Student1, pathB + "/classes/" + b.Class1,
				pathB + "/announcements", pathB + "/students/" + b.Student1 + "/marksheet"} {
				r := e.req("GET", p, tok, nil)
				require.Equal(t, http.StatusForbidden, r.Code, "%s GET %s: %s", name, p, r.Body.String())
			}
		}
		r := e.req("PUT", pathB, a.PrincipalTok, map[string]string{"name": "pwned"})
		require.Equal(t, http.StatusForbidden, r.Code, r.Body.String())
	})

	// Each case puts a resource ID that belongs to school B under school A's path.
	foreignIDCases := []struct {
		method, path string
		body         interface{}
	}{
		{"GET", pathA + "/students/" + b.Student1, nil},
		{"PUT", pathA + "/students/" + b.Student1, map[string]string{"firstName": "X"}},
		{"DELETE", pathA + "/students/" + b.Student1, nil},
		{"GET", pathA + "/students/" + b.Student1 + "/attendance", nil},
		{"GET", pathA + "/students/" + b.Student1 + "/marksheet", nil},
		{"GET", pathA + "/students/" + b.Student1 + "/fees", nil},
		{"GET", pathA + "/students/" + b.Student1 + "/consents", nil},
		{"GET", pathA + "/students/" + b.Student1 + "/export", nil},
		{"GET", pathA + "/classes/" + b.Class1, nil},
		{"PUT", pathA + "/classes/" + b.Class1, map[string]string{"name": "X", "section": "Z"}},
		{"DELETE", pathA + "/classes/" + b.Class1, nil},
		{"GET", pathA + "/classes/" + b.Class1 + "/attendance?date=2026-07-01", nil},
		{"GET", pathA + "/classes/" + b.Class1 + "/exams", nil},
		{"GET", pathA + "/classes/" + b.Class1 + "/timetable", nil},
		{"GET", pathA + "/classes/" + b.Class1 + "/homework", nil},
		{"GET", pathA + "/classes/" + b.Class1 + "/subjects", nil},
		{"PUT", pathA + "/subjects/" + b.Maths, map[string]string{"name": "X", "code": "X"}},
		{"DELETE", pathA + "/subjects/" + b.Maths, nil},
		{"GET", pathA + "/teachers/" + b.Teacher1, nil},
		{"DELETE", pathA + "/teachers/" + b.Teacher1, nil},
		{"GET", pathA + "/exams/" + b.Exam1, nil},
		{"DELETE", pathA + "/exams/" + b.Exam1, nil},
		{"GET", pathA + "/exams/" + b.Exam1 + "/results", nil},
		{"POST", pathA + "/exams/" + b.Exam1 + "/results", map[string]interface{}{"studentId": a.Student1, "marksObtained": 10}},
		{"DELETE", pathA + "/attendance/" + b.Attendance1, nil},
		{"POST", pathA + "/attendance", map[string]string{"studentId": b.Student1, "classId": a.Class1, "date": "2026-07-02", "status": "PRESENT"}},
		{"POST", pathA + "/attendance", map[string]string{"studentId": a.Student1, "classId": b.Class1, "date": "2026-07-02", "status": "PRESENT"}},
		{"POST", pathA + "/exams", map[string]interface{}{"name": "X", "classId": b.Class1, "subjectId": a.Maths, "examType": "UNIT_TEST", "examDate": "2026-07-10", "maxMarks": 10}},
		{"POST", pathA + "/student-fees", map[string]string{"studentUserId": b.Student1, "feeItemId": a.FeeItem}},
		{"POST", pathA + "/student-fees", map[string]string{"studentUserId": a.Student1, "feeItemId": b.FeeItem}},
		{"POST", pathA + "/student-fees/" + b.StudentFee + "/payments", map[string]interface{}{"amount": 100, "method": "CASH"}},
		{"POST", pathA + "/parents/" + b.Parent1 + "/children/" + a.Student1, nil},
		{"POST", pathA + "/parents/" + a.Parent1 + "/children/" + b.Student1, nil},
		{"GET", pathA + "/parents/" + b.Parent1 + "/children", nil},
		{"POST", pathA + "/classes/" + a.Class1 + "/subjects", map[string]string{"subjectId": b.Maths, "teacherId": a.Teacher1}},
		{"POST", pathA + "/classes/" + a.Class1 + "/subjects", map[string]string{"subjectId": a.Maths, "teacherId": b.Teacher1}},
		{"POST", pathA + "/consents", map[string]interface{}{"studentUserId": b.Student1, "consentType": "PHOTO", "granted": true}},
		{"POST", pathA + "/users/" + b.Teacher1 + "/deactivate", nil},
		{"POST", pathA + "/users/" + b.Teacher1 + "/unlock", nil},
		{"POST", pathA + "/users/" + b.Teacher1 + "/mfa/reset", nil},
	}
	for _, tc := range foreignIDCases {
		for name, tok := range map[string]string{"admin": e.admin, "principal": a.PrincipalTok} {
			r := e.req(tc.method, tc.path, tok, tc.body)
			require.Containsf(t, []int{http.StatusNotFound, http.StatusBadRequest}, r.Code,
				"%s %s %s with a school-B id must be rejected, got %d %s", name, tc.method, tc.path, r.Code, r.Body.String())
		}
	}

	// Nothing in school B changed.
	e.must(200, "GET", pathB+"/students/"+b.Student1, e.admin, nil)
	e.must(200, "GET", pathB+"/classes/"+b.Class1, e.admin, nil)
	e.must(200, "GET", pathB+"/exams/"+b.Exam1, e.admin, nil)
	u, err := e.a.UserRepo.GetByID(t.Context(), b.Teacher1)
	require.NoError(t, err)
	require.True(t, u.IsActive)

	t.Run("lists only contain own school rows", func(t *testing.T) {
		var students []map[string]interface{}
		r := e.must(200, "GET", pathA+"/students", a.PrincipalTok, nil)
		students = listOf(t, r)
		require.Len(t, students, 2)
		var users []map[string]interface{}
		users = listOf(t, e.must(200, "GET", pathA+"/users", a.PrincipalTok, nil))
		for _, u := range users {
			require.NotContains(t, []string{b.Principal, b.Teacher1, b.Student1}, u["id"])
		}
	})
}

// listOf accepts either a bare JSON array or an {"items": [...]} / {"data": [...]} envelope.
func listOf(t *testing.T, r resp) []map[string]interface{} {
	t.Helper()
	var arr []map[string]interface{}
	if err := jsonUnmarshal(r.Body.Bytes(), &arr); err == nil {
		return arr
	}
	m := r.m()
	for _, k := range []string{"items", "data", "students", "users", "results"} {
		if v, ok := m[k].([]interface{}); ok {
			out := make([]map[string]interface{}, 0, len(v))
			for _, it := range v {
				out = append(out, it.(map[string]interface{}))
			}
			return out
		}
	}
	t.Fatalf("not a list response: %s", r.Body.String())
	return nil
}

// Row-level access inside one school.
func TestRowLevelAccess(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("ROWS")
	base := "/v1/schools/" + w.SchoolID

	t.Run("student sees only own records", func(t *testing.T) {
		e.must(200, "GET", base+"/students/"+w.Student1, w.Student1Tok, nil)
		e.must(200, "GET", base+"/students/"+w.Student1+"/marksheet", w.Student1Tok, nil)
		e.must(200, "GET", base+"/students/"+w.Student1+"/fees", w.Student1Tok, nil)
		require.Equal(t, 403, e.req("GET", base+"/students/"+w.Student2, w.Student1Tok, nil).Code)
		require.Equal(t, 403, e.req("GET", base+"/students/"+w.Student2+"/attendance", w.Student1Tok, nil).Code)
		require.Equal(t, 403, e.req("GET", base+"/students/"+w.Student2+"/fees", w.Student1Tok, nil).Code)
		require.Equal(t, 403, e.req("GET", base+"/students", w.Student1Tok, nil).Code)
		require.Equal(t, 403, e.req("POST", base+"/attendance", w.Student1Tok, map[string]string{}).Code)
	})

	t.Run("student sees only own class", func(t *testing.T) {
		e.must(200, "GET", base+"/classes/"+w.Class1+"/homework", w.Student1Tok, nil)
		require.Equal(t, 403, e.req("GET", base+"/classes/"+w.Class2+"/homework", w.Student1Tok, nil).Code)
		require.Equal(t, 403, e.req("GET", base+"/classes/"+w.Class2+"/timetable", w.Student1Tok, nil).Code)
	})

	t.Run("parent sees only linked children", func(t *testing.T) {
		e.must(200, "GET", base+"/students/"+w.Student1, w.Parent1Tok, nil)
		e.must(200, "GET", base+"/students/"+w.Student1+"/attendance", w.Parent1Tok, nil)
		e.must(200, "GET", base+"/parents/"+w.Parent1+"/children", w.Parent1Tok, nil)
		require.Equal(t, 403, e.req("GET", base+"/students/"+w.Student2, w.Parent1Tok, nil).Code)
		require.Equal(t, 403, e.req("GET", base+"/classes/"+w.Class2+"/homework", w.Parent1Tok, nil).Code)
		// a parent cannot list another parent's children
		var p struct {
			ID string `json:"id"`
		}
		e.must(201, "POST", base+"/parents", w.PrincipalTok, map[string]string{
			"firstName": "Other", "lastName": "Parent", "email": "p2@rows.test", "phone": nextPhone(), "password": testPass,
		}).json(&p)
		require.Equal(t, 403, e.req("GET", base+"/parents/"+p.ID+"/children", w.Parent1Tok, nil).Code)
	})

	t.Run("teacher is limited to classes they teach", func(t *testing.T) {
		// Teacher1 teaches Class1 (class teacher + Maths); Teacher2 teaches Science in Class2.
		e.must(201, "POST", base+"/attendance", w.Teacher1Tok, map[string]string{
			"studentId": w.Student1, "classId": w.Class1, "date": "2026-07-03", "status": "PRESENT",
		})
		r := e.req("POST", base+"/attendance", w.Teacher1Tok, map[string]string{
			"studentId": w.Student2, "classId": w.Class2, "date": "2026-07-03", "status": "ABSENT",
		})
		require.Equal(t, 403, r.Code, r.Body.String())
		e.must(201, "POST", base+"/attendance", w.Teacher2Tok, map[string]string{
			"studentId": w.Student2, "classId": w.Class2, "date": "2026-07-03", "status": "ABSENT",
		})
		// Teacher2 cannot grade or delete Class1's exam.
		require.Equal(t, 403, e.req("POST", base+"/exams/"+w.Exam1+"/results", w.Teacher2Tok,
			map[string]interface{}{"studentId": w.Student1, "marksObtained": 10}).Code)
		require.Equal(t, 403, e.req("DELETE", base+"/exams/"+w.Exam1, w.Teacher2Tok, nil).Code)
		require.Equal(t, 403, e.req("DELETE", base+"/attendance/"+w.Attendance1, w.Teacher2Tok, nil).Code)
		e.must(201, "POST", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok,
			map[string]interface{}{"studentId": w.Student1, "marksObtained": 42})
		// Teachers never manage staff, fees or school settings.
		require.Equal(t, 403, e.req("POST", base+"/fee-items", w.Teacher1Tok, map[string]interface{}{"name": "X", "amount": 1}).Code)
		require.Equal(t, 403, e.req("PUT", base, w.Teacher1Tok, map[string]string{"name": "X"}).Code)
		require.Equal(t, 403, e.req("GET", base+"/users", w.Teacher1Tok, nil).Code)
	})

	t.Run("leave can only be filed for yourself or your child", func(t *testing.T) {
		body := func(uid string) map[string]string {
			return map[string]string{"userId": uid, "fromDate": "2026-08-01", "toDate": "2026-08-02", "reason": "family"}
		}
		e.must(201, "POST", base+"/leave-requests", w.Student1Tok, body(w.Student1))
		e.must(201, "POST", base+"/leave-requests", w.Parent1Tok, body(w.Student1))
		require.Equal(t, 403, e.req("POST", base+"/leave-requests", w.Student1Tok, body(w.Student2)).Code)
		require.Equal(t, 403, e.req("POST", base+"/leave-requests", w.Parent1Tok, body(w.Student2)).Code)
	})

	t.Run("principal cannot manage admins, other principals or themselves", func(t *testing.T) {
		var p struct {
			ID string `json:"id"`
		}
		e.must(201, "POST", base+"/principals", e.admin, map[string]string{
			"firstName": "Vice", "lastName": "Principal", "email": "vp@rows.test", "phone": nextPhone(), "password": testPass,
		}).json(&p)
		require.Equal(t, 403, e.req("POST", base+"/users/"+p.ID+"/deactivate", w.PrincipalTok, nil).Code)
		require.Equal(t, 403, e.req("POST", base+"/users/"+w.Principal+"/deactivate", w.PrincipalTok, nil).Code)
		require.Equal(t, 403, e.req("POST", base+"/principals", w.PrincipalTok, map[string]string{}).Code)
		// ...but can manage teachers; admin can manage the principal.
		e.must(204, "POST", base+"/users/"+w.Teacher2+"/deactivate", w.PrincipalTok, nil)
		e.must(204, "POST", base+"/users/"+w.Teacher2+"/activate", w.PrincipalTok, nil)
		e.must(204, "POST", base+"/users/"+p.ID+"/deactivate", e.admin, nil)
	})
}
