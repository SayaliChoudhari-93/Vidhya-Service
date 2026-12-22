package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// Data-leak sweeps. Where the other isolation tests pick routes by hand,
// these walk EVERY registered route, so a route added tomorrow is covered
// without anyone remembering to add it:
//
//  1. Cross-school, wrong path: every role of school B calls every route of
//     school A (A's id in the path, A's real ids for every other
//     parameter). Nothing may succeed: always 403.
//  2. Cross-school, own path: every role of school B calls every route of
//     its own school with A's real ids in the other parameters. Nothing
//     may succeed: 4xx, never 2xx or 5xx.
//  3. Cross-role, same school: a parent, a student and a teacher call every
//     GET route of a student who is not theirs (another family, another
//     division). Nothing may succeed.

// leakIDs are real ids of school A for each path parameter.
func leakIDs(e *testEnv, d divisionWorld) map[string]string {
	e.t.Helper()
	base := "/v1/schools/" + d.SchoolID
	var m struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/meetings", d.Teacher1Tok, ptmBody(d.Class1, time.Now().Add(48*time.Hour).Truncate(time.Minute))).json(&m)
	inbox := e.must(200, "GET", base+"/me/notifications", d.Parent1Tok, nil).m()
	nid := inbox["notifications"].([]interface{})[0].(map[string]interface{})["id"].(string)
	var years []struct {
		ID string `json:"id"`
	}
	e.must(200, "GET", base+"/academic-years", d.PrincipalTok, nil).json(&years)
	return map[string]string{
		"student_id": d.Student1, "class_id": d.Class1, "exam_id": d.Exam1, "attendance_id": d.Attendance1,
		"user_id": d.Teacher1, "teacher_id": d.Teacher1, "parent_id": d.Parent1, "fee_item_id": d.FeeItem,
		"student_fee_id": d.StudentFee, "payment_id": d.Payment1, "homework_id": d.Homework1,
		"result_id": d.Result1, "announcement_id": d.Announcement1, "meeting_id": m.ID,
		"notification_id": nid, "year_id": years[0].ID, "subject_id": d.Maths,
	}
}

// fillWith fills a route template with ids (unknown parameters get a
// random uuid, which can never belong to anyone).
func fillWith(path string, ids map[string]string) string {
	return pathVar.ReplaceAllStringFunc(path, func(v string) string {
		name := strings.Trim(v, "{}")
		if id, ok := ids[name]; ok {
			return id
		}
		return uuid.NewString()
	})
}

// schoolRoutes are the routes under /v1/schools/{school_id}/..., minus
// the platform-admin ones that other schools' users cannot reach anyway.
func schoolRoutes(t *testing.T, e *testEnv) []routeInfo {
	var out []routeInfo
	for _, r := range listRoutes(t, e.h) {
		if strings.HasPrefix(r.Path, "/v1/schools/{school_id}/") || r.Path == "/v1/schools/{school_id}" {
			out = append(out, r)
		}
	}
	require.Greater(t, len(out), 200, "the sweep must see the whole API")
	return out
}

func TestSweepNoRouteServesAnotherSchool(t *testing.T) {
	e := newTestEnv(t, nil)
	a := e.seedDivisionWorld("LKA")
	b := e.seedSchool("LKB")
	ids := leakIDs(e, a)
	ids["school_id"] = a.SchoolID
	callers := map[string]string{
		"principal": b.PrincipalTok, "teacher": b.Teacher1Tok, "student": b.Student1Tok,
		"parent": b.Parent1Tok, "accountant": b.AccountantTok,
	}
	for _, r := range schoolRoutes(t, e) {
		path := fillWith(r.Path, ids)
		for who, tok := range callers {
			res := e.req(r.Method, path, tok, map[string]interface{}{})
			require.Equal(t, http.StatusForbidden, res.Code,
				"%s of school B called %s on school A: got %d %s", who, r.key(), res.Code, res.Body.String())
		}
	}
}

func TestSweepNoRouteAcceptsAnotherSchoolsIDs(t *testing.T) {
	e := newTestEnv(t, nil)
	a := e.seedDivisionWorld("LIA")
	b := e.seedSchool("LIB")
	ids := leakIDs(e, a)
	ids["school_id"] = b.SchoolID // B's own path, A's ids everywhere else
	callers := map[string]string{
		"principal": b.PrincipalTok, "teacher": b.Teacher1Tok, "student": b.Student1Tok,
		"parent": b.Parent1Tok, "accountant": b.AccountantTok,
	}
	checked := 0
	for _, r := range schoolRoutes(t, e) {
		if !strings.Contains(strings.TrimPrefix(r.Path, "/v1/schools/{school_id}"), "{") {
			continue // no id of A in the path: the body-id checks are in each module's tests
		}
		path := fillWith(r.Path, ids)
		for who, tok := range callers {
			res := e.req(r.Method, path, tok, map[string]interface{}{})
			require.True(t, res.Code >= 400 && res.Code < 500,
				"%s of school B reached school A's data through %s: got %d %s", who, r.key(), res.Code, res.Body.String())
		}
		checked++
	}
	require.Greater(t, checked, 100)
	// And school A's data is untouched (DELETE and POST calls above failed).
	require.EqualValues(t, 1, e.count(&model.Student{}, "user_id = ?", a.Student1))
	require.EqualValues(t, 1, e.count(&model.Meeting{}, "id = ?", ids["meeting_id"]))
}

// cross-role: routes that name a student, called about a student who is
// not the caller's (another family's child, another division).
func TestSweepNoStudentRouteLeaksAcrossFamiliesOrDivisions(t *testing.T) {
	e := newTestEnv(t, nil)
	d := e.seedDivisionWorld("LKR")
	w := d.world
	// Student2 is in Class2: not Parent1's child, not Student1, not taught by Teacher1.
	ids := map[string]string{"school_id": w.SchoolID, "student_id": w.Student2}
	callers := map[string]string{"parent": w.Parent1Tok, "student": w.Student1Tok, "teacher": w.Teacher1Tok}
	checked := 0
	for _, r := range schoolRoutes(t, e) {
		if r.Method != http.MethodGet || !strings.Contains(r.Path, "{student_id}") {
			continue
		}
		path := fillWith(r.Path, ids)
		for who, tok := range callers {
			res := e.req(r.Method, path, tok, nil)
			require.True(t, res.Code == http.StatusForbidden || res.Code == http.StatusNotFound,
				"%s read another child's data through %s: got %d %s", who, r.key(), res.Code, res.Body.String())
		}
		checked++
	}
	require.Greater(t, checked, 15)

	// And the positive side: each reaches their own child / self / division.
	ids["student_id"] = w.Student1
	for who, tok := range callers {
		for _, p := range []string{"/students/{student_id}", "/students/{student_id}/attendance", "/students/{student_id}/marksheet"} {
			res := e.req("GET", fillWith("/v1/schools/{school_id}"+p, ids), tok, nil)
			require.Equal(t, http.StatusOK, res.Code, "%s %s: %s", who, p, res.Body.String())
		}
	}
}
