package web

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/util"
)

// Worst-case sweeps. Like data_leak_sweep_test.go, each walks EVERY
// registered route, so a route added later is covered without editing
// these tests:
//
//  1. Wrong role: every role a route does not allow (expectedRBAC) gets a
//     403 FORBIDDEN error and nothing else, even a STAFF user whose custom
//     role holds every permission.
//  2. Wrong child, wrong division: every write route that names a student,
//     a division or one of its records refuses a parent of another child,
//     a student of another division and a teacher who does not teach the
//     division, and the data is left unchanged.
//  3. Garbage input: malformed JSON, the wrong JSON type, hostile ids in
//     the path (SQL fragments, path traversal, very long strings). Never a
//     server error (5xx), and the error never shows SQL or a stack trace.
//  4. Forged tokens: a token signed with another key, a token whose role was
//     edited, an expired token, and a deactivated user's token are all
//     refused with 401 on every protected route.

var allRoles7 = []model.Role{
	model.RoleAdmin, model.RolePrincipal, model.RoleTeacher, model.RoleStudent,
	model.RoleParent, model.RoleAccountant, model.RoleStaff,
}

// 1. Every role that a route does not list is refused with FORBIDDEN.
func TestSweepEveryWrongRoleIsRefused(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("WRR")
	users := map[model.Role]string{
		model.RoleAdmin: e.adminID, model.RolePrincipal: w.Principal, model.RoleTeacher: w.Teacher1,
		model.RoleStudent: w.Student1, model.RoleParent: w.Parent1, model.RoleAccountant: w.Accountant,
	}
	all := []model.Permission{}
	for _, p := range model.Catalogue {
		all = append(all, p.Key)
	}
	users[model.RoleStaff] = e.staffUser(w, "Wrong")
	e.assign(w, users[model.RoleStaff], e.customRole(w, "Everything", all...))
	tokens := map[model.Role]string{}
	for r, id := range users {
		tokens[r] = e.tokenFor(id)
	}

	refused := 0
	for _, r := range listRoutes(t, e.h) {
		allowed, ok := expectedRBAC[r.key()]
		if !ok {
			continue // public routes; TestRBACPolicyMatrix fails on a missing entry
		}
		set := map[string]bool{}
		for _, a := range strings.Split(allowed, ",") {
			set[a] = true
		}
		for _, role := range allRoles7 {
			if set[string(role)] {
				continue
			}
			res := e.req(r.Method, fillPath(r.Path, w.SchoolID), tokens[role], map[string]interface{}{})
			require.Equal(t, http.StatusForbidden, res.Code, "%s as %s must be refused, got %d %s", r.key(), role, res.Code, res.Body.String())
			require.Equal(t, "FORBIDDEN", res.errCode(), "%s as %s", r.key(), role)
			require.NotContains(t, res.Body.String(), `"data"`, "a refusal carries no data")
			refused++
		}
	}
	require.Greater(t, refused, 800, "the sweep must cover the whole API")
}

// 2. Writes on another family's child or another division are refused.
func TestSweepWritesOnAnotherChildOrDivisionAreRefused(t *testing.T) {
	e := newTestEnv(t, nil)
	d := e.seedDivisionWorld("WCD")
	w := d.world
	base := "/v1/schools/" + w.SchoolID
	// A second family: Parent2 is Student2's parent (Class2), not Student1's.
	var p struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/parents", w.PrincipalTok, map[string]string{
		"firstName": "Par", "lastName": "Two", "email": "p2@wcd.test", "phone": nextPhone(), "password": testPass,
	}).json(&p)
	e.must(201, "POST", base+"/parents/"+p.ID+"/children/"+w.Student2, w.PrincipalTok, nil)
	ids := leakIDs(e, d)
	ids["school_id"] = w.SchoolID // every id below is Class1 / Student1 data

	callers := map[string]string{
		"parent of another child":           e.tokenFor(p.ID),
		"student of another division":       w.Student2Tok,
		"teacher who does not teach Class1": w.Teacher2Tok,
	}
	scoped := []string{"{student_id}", "{class_id}", "{exam_id}", "{attendance_id}", "{homework_id}", "{result_id}", "{meeting_id}"}
	before := snapshot(e, w, ids)
	checked := 0
	for _, r := range schoolRoutes(t, e) {
		if r.Method == http.MethodGet {
			continue
		}
		named := false
		for _, s := range scoped {
			named = named || strings.Contains(r.Path, s)
		}
		if !named {
			continue
		}
		path := fillWith(r.Path, ids)
		for who, tok := range callers {
			res := e.req(r.Method, path, tok, map[string]interface{}{})
			require.True(t, res.Code >= 400 && res.Code < 500,
				"%s changed Class1/Student1 data through %s: got %d %s", who, r.key(), res.Code, res.Body.String())
		}
		checked++
	}
	require.Greater(t, checked, 30)
	require.Equal(t, before, snapshot(e, w, ids), "Class1 / Student1 data must be unchanged")
}

// snapshot counts the rows the write sweep must not change.
func snapshot(e *testEnv, w *world, ids map[string]string) map[string]int64 {
	return map[string]int64{
		"student":    e.count(&model.Student{}, "user_id = ? AND class_id = ?", w.Student1, w.Class1),
		"attendance": e.count(&model.Attendance{}, "class_id = ?", w.Class1),
		"exam":       e.count(&model.Exam{}, "id = ?", w.Exam1),
		"results":    e.count(&model.ExamResult{}, "exam_id = ?", w.Exam1),
		"homework":   e.count(&model.Homework{}, "id = ?", ids["homework_id"]),
		"meeting":    e.count(&model.Meeting{}, "id = ? AND status = ?", ids["meeting_id"], model.MeetingScheduled),
		"answered":   e.count(&model.MeetingInvite{}, "meeting_id = ? AND response <> ?", ids["meeting_id"], model.InvitePending),
		"payments":   e.count(&model.FeePayment{}, "student_user_id = ?", w.Student1),
		"parents":    e.count(&model.ParentStudent{}, "student_user_id = ?", w.Student1),
	}
}

// 3. Garbage never crashes the server or leaks internals.
func TestSweepGarbageInputNeverCrashes(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("GRB")
	hostile := []string{
		"' OR '1'='1", "1;DROP TABLE users;--", "../../etc/passwd", strings.Repeat("9", 300),
		"%00", "<script>alert(1)</script>",
	}
	bodies := []interface{}{"{not json", `["an","array"]`, `{"amount":"lots","classId":12,"date":[]}`, `null`}
	leaks := []string{"panic", "goroutine", "SQLSTATE", "syntax error", "gorm", "runtime error", "pq:", "sqlite"}

	check := func(r routeInfo, path string, body interface{}) {
		res := e.req(r.Method, path, e.admin, body)
		require.Less(t, res.Code, 500, "%s %s with %v -> %d %s", r.Method, path, body, res.Code, res.Body.String())
		low := strings.ToLower(res.Body.String())
		for _, l := range leaks {
			require.NotContains(t, low, strings.ToLower(l), "%s leaks internals: %s", r.key(), res.Body.String())
		}
	}
	for _, r := range listRoutes(t, e.h) {
		if publicRoutes[r.key()] && r.Method == http.MethodGet {
			continue
		}
		// Hostile ids in every path parameter except the school.
		for _, h := range hostile {
			path := pathVar.ReplaceAllStringFunc(r.Path, func(v string) string {
				if v == "{school_id}" {
					return w.SchoolID
				}
				return urlPathEscape(h)
			})
			check(r, path, map[string]interface{}{})
		}
		// Malformed bodies on every write, with a random id in the path.
		if r.Method != http.MethodGet {
			for _, b := range bodies {
				check(r, fillPath(r.Path, w.SchoolID), b)
			}
		}
	}
}

func urlPathEscape(s string) string {
	r := strings.NewReplacer("/", "%2F", " ", "%20", "'", "%27", ";", "%3B", "<", "%3C", ">", "%3E", "%", "%25")
	return r.Replace(s)
}

// 4. Forged, expired and revoked tokens are refused on every route.
func TestSweepForgedTokensAreRefused(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("FRG")
	base := "/v1/schools/" + w.SchoolID
	u, err := e.a.UserRepo.GetByID(t.Context(), w.Student1)
	require.NoError(t, err)
	sub := util.TokenSubject{UserID: u.ID, SchoolID: w.SchoolID, Email: u.Email, Role: u.Role, Version: u.TokenVersion}

	otherKey, _, err := util.NewJWTIssuer("a-completely-different-secret-0123456789", e.a.Config.JWT.Issuer, time.Hour).GenerateAccessToken(sub)
	require.NoError(t, err)
	expired, _, err := util.NewJWTIssuer(e.a.Config.JWT.Secret, e.a.Config.JWT.Issuer, -time.Minute).GenerateAccessToken(sub)
	require.NoError(t, err)
	// Edit the role inside a valid token without re-signing it.
	parts := strings.Split(w.Student1Tok, ".")
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	edited := strings.Replace(string(payload), `"STUDENT"`, `"ADMIN"`, 1)
	require.NotEqual(t, string(payload), edited)
	roleEdited := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(edited)) + "." + parts[2]
	// A deactivated user's (otherwise valid) token.
	revoked := e.tokenFor(w.Student2)
	e.must(204, "POST", base+"/users/"+w.Student2+"/deactivate", w.PrincipalTok, nil)

	tokens := map[string]string{"other key": otherKey, "expired": expired, "role edited": roleEdited, "deactivated user": revoked}
	for _, r := range listRoutes(t, e.h) {
		if publicRoutes[r.key()] {
			continue
		}
		path := fillPath(r.Path, w.SchoolID)
		for name, tok := range tokens {
			res := e.req(r.Method, path, tok, nil)
			require.Equal(t, http.StatusUnauthorized, res.Code, "%s with a %s token -> %d %s", r.key(), name, res.Code, res.Body.String())
		}
	}
	// The genuine token still works, so the refusals above are about the token.
	e.must(200, "GET", base+"/students/"+w.Student1, w.Student1Tok, nil)
}
