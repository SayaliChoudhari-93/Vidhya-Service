package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func TestRouteEntity(t *testing.T) {
	v := map[string]string{"school_id": "S", "student_id": "ST", "exam_id": "E", "result_id": "R", "user_id": "U"}
	for tpl, want := range map[string][2]string{
		"/v1/schools/{school_id}/students/{student_id}":               {"students", "ST"},
		"/v1/schools/{school_id}/exams/{exam_id}/results/{result_id}": {"results", "R"},
		"/v1/schools/{school_id}/users/{user_id}/deactivate":          {"users", "U"},
		"/v1/schools/{school_id}/announcements":                       {"announcements", ""},
		"/v1/schools/{school_id}":                                     {"schools", "S"},
		"/v1/auth/login":                                              {"login", ""},
	} {
		typ, id := routeEntity(tpl, v)
		require.Equal(t, want, [2]string{typ, id}, tpl)
	}
	require.Equal(t, OutcomeSuccess, outcomeOf(201))
	require.Equal(t, OutcomeDenied, outcomeOf(403))
	require.Equal(t, OutcomeDenied, outcomeOf(401))
	require.Equal(t, OutcomeRejected, outcomeOf(409))
	require.Equal(t, OutcomeError, outcomeOf(500))
	require.Equal(t, "x1", createdID([]byte(`{"id":"x1"}`)))
	require.Equal(t, "u1", createdID([]byte(`{"userId":"u1"}`)))
	require.Equal(t, "a1", createdID([]byte(`{"announcement":{"id":"a1"},"emailsQueued":0}`)))
	require.Equal(t, "", createdID([]byte(`[1,2]`)))
}

// Every route that changes data leaves an audit row, whatever its result.
func TestEveryWriteRouteIsAudited(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("AUD")
	n := 0
	for _, r := range listRoutes(t, e.h) {
		if !isWrite(r.Method) {
			continue
		}
		n++
		route := prefix + r.Path
		before := e.count(&model.AuditLog{}, "route = ? AND http_method = ? AND action LIKE ?", route, r.Method, "API_%")
		res := e.req(r.Method, fillPath(r.Path, w.SchoolID), e.tokenFor(e.adminID), map[string]interface{}{})
		after := e.count(&model.AuditLog{}, "route = ? AND http_method = ? AND action LIKE ?", route, r.Method, "API_%")
		require.Equal(t, before+1, after, "%s %s (status %d) was not audited", r.Method, r.Path, res.Code)
	}
	require.Greater(t, n, 100)
}

func lastAudit(t *testing.T, e *testEnv, where string, args ...interface{}) model.AuditLog {
	t.Helper()
	var row model.AuditLog
	require.NoError(t, e.a.DB.Where(where, args...).Order("created_at DESC").First(&row).Error)
	return row
}

func TestAuditRecordsWhoWhatWhereAndOutcome(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("AUW")
	other := e.seedSchool("AUW2")
	base := "/v1/schools/" + w.SchoolID

	// A teacher's edit: who, role, route, the created id, success.
	var hw struct{ ID string }
	e.must(201, "POST", base+"/homework", w.Teacher1Tok, map[string]string{
		"classId": w.Class1, "subjectId": w.Maths, "title": "Ex 1", "dueDate": "2026-07-20"}).json(&hw)
	row := lastAudit(t, e, "action = ? AND route LIKE ?", "API_POST", "%/homework")
	require.Equal(t, w.Teacher1, *row.ActorID)
	require.Equal(t, "TEACHER", row.ActorRole)
	require.Equal(t, w.SchoolID, *row.SchoolID)
	require.Equal(t, "homework", row.EntityType)
	require.Equal(t, hw.ID, row.EntityID)
	require.Equal(t, OutcomeSuccess, row.Outcome)
	require.Equal(t, 201, row.StatusCode)
	require.NotEmpty(t, row.RequestID)

	// A refused attempt is recorded too.
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/students", w.Teacher1Tok, map[string]string{}).Code)
	row = lastAudit(t, e, "action = ? AND route LIKE ? AND actor_id = ?", "API_POST", "%/students", w.Teacher1)
	require.Equal(t, OutcomeDenied, row.Outcome)
	require.Equal(t, 403, row.StatusCode)

	// Aiming at another school: kept in the caller's own school's trail.
	e.req("DELETE", "/v1/schools/"+other.SchoolID+"/homework/"+hw.ID, w.Teacher1Tok, nil)
	row = lastAudit(t, e, "action = ? AND actor_id = ?", "API_DELETE", w.Teacher1)
	require.Equal(t, w.SchoolID, *row.SchoolID)
	require.Equal(t, OutcomeDenied, row.Outcome)
	var det map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(row.Details), &det))
	require.Equal(t, true, det["otherSchool"])

	// Bodies never reach the log: no password, date of birth or phone.
	e.must(201, "POST", base+"/students", w.PrincipalTok, map[string]interface{}{
		"firstName": "Secret", "lastName": "Child", "email": "secret@auw.test", "phone": "9123400001",
		"password": "Body#Pass2026", "admissionNumber": "ADM-S1", "classId": w.Class1, "dateOfBirth": "2013-02-14"})
	for _, needle := range []string{"Body#Pass2026", "2013-02-14", "9123400001", "secret@auw.test"} {
		require.Zero(t, e.count(&model.AuditLog{}, "details LIKE ? OR before_json LIKE ? OR after_json LIKE ? OR entity_id LIKE ?",
			"%"+needle+"%", "%"+needle+"%", "%"+needle+"%", "%"+needle+"%"), needle)
	}

	// Admin giving a role to a staff member: the generic and the named event.
	roleID := e.customRole(w, "Exam helper", model.PermMarksRead)
	staffID := e.staffUser(w, "Aud")
	asID := e.assign(w, staffID, roleID, w.Class1)
	named := lastAudit(t, e, "action = ?", "CUSTOM_ROLE_ASSIGNED")
	require.Equal(t, asID, named.EntityID)
	require.Equal(t, "ADMIN", named.ActorRole)
	require.True(t, strings.HasSuffix(named.Route, "/staff/{user_id}/assignments"))
	generic := lastAudit(t, e, "action = ? AND route LIKE ?", "API_POST", "%/staff/{user_id}/assignments")
	require.Equal(t, "staff", generic.EntityType)
	require.Equal(t, staffID, generic.EntityID)
	require.Contains(t, generic.Details, `"createdId":"`+asID+`"`)

	// A STAFF user's write carries the STAFF role.
	role2 := e.customRole(w, "Sub", model.PermAttendanceMark)
	e.assign(w, staffID, role2, w.Class1)
	e.must(201, "POST", base+"/attendance", e.tokenFor(staffID), map[string]string{
		"studentId": w.Student1, "classId": w.Class1, "date": "2026-07-03", "status": "PRESENT"})
	row = lastAudit(t, e, "action = ? AND actor_id = ?", "API_POST", staffID)
	require.Equal(t, "STAFF", row.ActorRole)
	require.Equal(t, "attendance", row.EntityType)
	require.Equal(t, OutcomeSuccess, row.Outcome)

	// Principal allocating a class teacher: audited with the principal.
	e.must(200, "PUT", base+"/classes/"+w.Class2, w.PrincipalTok, map[string]interface{}{"classTeacherId": w.Teacher2})
	row = lastAudit(t, e, "action = ? AND route LIKE ?", "API_PUT", "%/classes/{class_id}")
	require.Equal(t, "PRINCIPAL", row.ActorRole)
	require.Equal(t, w.Class2, row.EntityID)
}

func TestSignInAttemptsAreAudited(t *testing.T) {
	e := newTestEnv(t, nil)
	e.req("POST", "/v1/auth/login", "", map[string]string{"email": adminEmail, "password": "wrong-Pass1"})
	row := lastAudit(t, e, "route LIKE ?", "%/v1/auth/login")
	require.Nil(t, row.ActorID)
	require.Equal(t, OutcomeDenied, row.Outcome)
	require.NotContains(t, row.Details, "wrong-Pass1")

	e.req("POST", "/v1/auth/login", "", map[string]string{"email": adminEmail, "password": testPass})
	row = lastAudit(t, e, "route LIKE ?", "%/v1/auth/login")
	require.Equal(t, OutcomeSuccess, row.Outcome)
	require.NotNil(t, row.ActorID)
	require.Equal(t, e.adminID, *row.ActorID)
	require.Equal(t, "ADMIN", row.ActorRole)
}
