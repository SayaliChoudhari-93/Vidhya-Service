package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// The emergency button: who may press it, who is alerted, who sees it, who
// responds and closes it, the audit row naming who pressed it, and no way
// in from another school or another role.
func TestEmergencyButton(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("EMG")
	other := e.seedSchool("EMG2")
	base := "/v1/schools/" + w.SchoolID
	raise := func(tok string, people ...string) *http.Response {
		r := e.req("POST", base+"/emergencies", tok, map[string]interface{}{
			"kind": "ACCIDENT", "location": "Science lab, 2nd floor", "note": "Riya cut her hand on glass", "people": people})
		return r.Result()
	}

	// Parents and the platform admin do not press it; nor a stranger.
	require.True(t, forbiddenByRole(e.req("POST", base+"/emergencies", w.Parent1Tok, map[string]string{"kind": "FIRE", "location": "Gate"})))
	require.Equal(t, http.StatusForbidden, raise(e.admin).StatusCode)
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/emergencies", other.PrincipalTok, map[string]string{"kind": "FIRE", "location": "Gate"}).Code)
	// Bad input.
	require.Equal(t, http.StatusBadRequest, e.req("POST", base+"/emergencies", w.Student1Tok, map[string]string{"kind": "PARTY", "location": "Gate"}).Code)
	require.Equal(t, http.StatusBadRequest, e.req("POST", base+"/emergencies", w.Student1Tok, map[string]string{"kind": "FIRE", "location": ""}).Code)
	// A student picks only classmates among students, and nobody from
	// another school or a parent.
	require.Equal(t, http.StatusBadRequest, raise(w.Student1Tok, w.Student2).StatusCode, "Student2 is in another division")
	require.Equal(t, http.StatusBadRequest, raise(w.Student1Tok, w.Parent1).StatusCode, "parents are never alerted")
	require.Equal(t, http.StatusBadRequest, raise(w.Student1Tok, other.Teacher1).StatusCode, "another school")

	// Student1 presses it and picks Teacher2. Alerted: the principal, the
	// class teacher (Teacher1) and Teacher2.
	em := e.must(201, "POST", base+"/emergencies", w.Student1Tok, map[string]interface{}{
		"kind": "ACCIDENT", "location": "Science lab, 2nd floor", "note": "Riya cut her hand on glass", "people": []string{w.Teacher2}}).m()
	id := em["id"].(string)
	require.EqualValues(t, 3, em["alerted"])
	require.Equal(t, "OPEN", em["status"])
	reasons := map[string]string{}
	for _, p := range em["people"].([]interface{}) {
		pm := p.(map[string]interface{})
		reasons[pm["userId"].(string)] = pm["reason"].(string)
		require.NotContains(t, pm, "email")
	}
	require.Equal(t, map[string]string{w.Principal: "PRINCIPAL", w.Teacher1: "CLASS_TEACHER", w.Teacher2: "CHOSEN"}, reasons)
	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.Teacher2Tok} {
		require.Contains(t, e.inboxKinds(base, tok), model.NotifyEmergency)
	}
	for _, tok := range []string{w.Parent1Tok, w.Student2Tok, w.AccountantTok} {
		require.NotContains(t, e.inboxKinds(base, tok), model.NotifyEmergency)
	}
	require.EqualValues(t, 1, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "principal@emg.test", "%EMERGENCY%"), "and by email")
	require.Equal(t, http.StatusConflict, raise(w.Student1Tok).StatusCode, "one open emergency per person")

	// The audit log names who pressed it; only the principal and admin read it.
	var row model.AuditLog
	require.NoError(t, e.a.DB.Where("action = ? AND entity_id = ?", ActionEmergencyRaised, id).First(&row).Error)
	require.Equal(t, w.Student1, *row.ActorID)
	require.Equal(t, "STUDENT", row.ActorRole)
	require.NotContains(t, row.Details+row.AfterJSON, "Riya", "the note stays out of the log")
	found := false
	for _, r := range e.must(200, "GET", base+"/audit-logs?action="+ActionEmergencyRaised, w.PrincipalTok, nil).list() {
		found = found || r["entityId"] == id
	}
	require.True(t, found)

	// Who sees it.
	count := func(tok string) int { return len(e.must(200, "GET", base+"/emergencies", tok, nil).list()) }
	for _, tok := range []string{w.Student1Tok, w.Teacher1Tok, w.Teacher2Tok, w.PrincipalTok, e.admin} {
		require.Equal(t, 1, count(tok))
		e.must(200, "GET", base+"/emergencies/"+id, tok, nil)
	}
	for _, tok := range []string{w.Student2Tok, w.AccountantTok} {
		require.Zero(t, count(tok))
		require.Equal(t, http.StatusNotFound, e.req("GET", base+"/emergencies/"+id, tok, nil).Code)
	}
	require.True(t, forbiddenByRole(e.req("GET", base+"/emergencies", w.Parent1Tok, nil)))
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/emergencies/"+id, other.PrincipalTok, nil).Code)
	require.Equal(t, http.StatusNotFound, e.req("GET", "/v1/schools/"+other.SchoolID+"/emergencies/"+id, other.PrincipalTok, nil).Code)
	require.Zero(t, len(e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/emergencies", other.PrincipalTok, nil).list()))

	// Responding: those alerted; not the admin; not someone not alerted.
	ack := base + "/emergencies/" + id + "/acknowledge"
	require.Equal(t, http.StatusNotFound, e.req("POST", ack, w.AccountantTok, nil).Code)
	require.Equal(t, http.StatusForbidden, e.req("POST", ack, e.admin, nil).Code)
	got := e.must(200, "POST", ack, w.Teacher2Tok, nil).m()
	require.Equal(t, "ACKNOWLEDGED", got["status"])

	// More people: the raiser or the principal only.
	add := base + "/emergencies/" + id + "/people"
	require.Equal(t, http.StatusForbidden, e.req("POST", add, w.Teacher1Tok, map[string]interface{}{"people": []string{w.Accountant}}).Code)
	more := e.must(200, "POST", add, w.Student1Tok, map[string]interface{}{"people": []string{w.Accountant, w.Teacher2}}).m()
	require.EqualValues(t, 1, more["alerted"], "Teacher2 was already alerted")
	require.Contains(t, e.inboxKinds(base, w.AccountantTok), model.NotifyEmergency)
	e.must(200, "GET", base+"/emergencies/"+id, w.AccountantTok, nil)

	// People search: names and roles only; a student finds no other
	// division's students, a teacher does.
	names := func(tok string) map[string]bool {
		out := map[string]bool{}
		for _, p := range e.must(200, "GET", base+"/emergencies/people?q=Stu", tok, nil).list() {
			require.NotContains(t, p, "email")
			out[p["userId"].(string)] = true
		}
		return out
	}
	require.False(t, names(w.Student1Tok)[w.Student2])
	require.False(t, names(w.Student1Tok)[w.Student1], "not yourself")
	require.True(t, names(w.Teacher1Tok)[w.Student2])
	require.Equal(t, http.StatusBadRequest, e.req("GET", base+"/emergencies/people?q=a", w.Teacher1Tok, nil).Code)
	require.True(t, forbiddenByRole(e.req("GET", base+"/emergencies/people?q=Stu", w.Parent1Tok, nil)))

	// Closing: the raiser or the principal.
	cl := base + "/emergencies/" + id + "/close"
	require.Equal(t, http.StatusForbidden, e.req("POST", cl, w.Teacher2Tok, map[string]string{"note": "done"}).Code)
	closed := e.must(200, "POST", cl, w.Student1Tok, map[string]string{"note": "First aid given; parents called"}).m()
	require.Equal(t, "CLOSED", closed["status"])
	require.Equal(t, http.StatusConflict, e.req("POST", cl, w.PrincipalTok, map[string]string{}).Code)
	require.Equal(t, http.StatusConflict, e.req("POST", ack, w.Teacher1Tok, nil).Code)
	require.Len(t, e.must(200, "GET", base+"/emergencies?status=ACTIVE", w.PrincipalTok, nil).list(), 0)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", ActionEmergencyClosed, id))

	// A teacher raises one too, picking a student of any division.
	r2 := e.must(201, "POST", base+"/emergencies", w.Teacher1Tok, map[string]interface{}{
		"kind": "MEDICAL", "location": "Playground", "people": []string{w.Student2}}).m()
	require.EqualValues(t, 2, r2["alerted"], "the principal and Student2")
	require.Equal(t, 1, count(w.Student2Tok))
	require.Equal(t, 1, count(w.Student1Tok), "only the one Student1 raised")
}
