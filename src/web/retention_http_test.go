package web

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Recording leavers: office only, own school only; the login is off at once,
// re-admission brings it back.
func TestExitRoutes(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("EXT")
	other := e.seedSchool("EXT2")
	base := "/v1/schools/" + w.SchoolID
	exit := base + "/students/" + w.Student1 + "/exit"
	body := map[string]string{"reason": "TC_ISSUED", "tcNumber": "TC/2026/9"}

	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok, other.PrincipalTok} {
		e.must(403, "POST", exit, tok, body)
	}
	e.must(400, "POST", exit, w.PrincipalTok, map[string]string{"reason": "TC_ISSUED"})
	got := e.must(200, "POST", exit, w.PrincipalTok, body).m()
	require.Equal(t, "TC_ISSUED", got["leavingReason"])
	require.NotEmpty(t, got["eraseOn"])

	// The student can no longer use the API.
	r := e.req("GET", base+"/students/"+w.Student1, w.Student1Tok, nil)
	require.Equal(t, 401, r.Code, r.Body.String())

	list := e.must(200, "GET", base+"/departures", w.PrincipalTok, nil).list()
	require.Len(t, list, 1)
	require.Equal(t, w.Student1, list[0]["userId"])
	e.must(403, "GET", base+"/departures", w.Teacher1Tok, nil)
	require.Empty(t, e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/departures", other.PrincipalTok, nil).list())

	e.must(403, "DELETE", exit, other.PrincipalTok, nil)
	e.must(204, "DELETE", exit, w.PrincipalTok, nil)
	e.must(409, "DELETE", exit, w.PrincipalTok, nil)
	// Audit logs must be kept 1 to 10 years.
	for _, y := range []int{0, 11} {
		e.must(400, "PUT", base+"/retention-policy", w.PrincipalTok, map[string]int{"attendanceYears": 5, "examResultsYears": 5, "auditLogYears": y})
	}
	var active bool
	require.NoError(t, e.a.DB.Table("users").Where("id = ?", w.Student1).Select("is_active").Row().Scan(&active))
	require.True(t, active, "re-admitted")

	// Staff: a teacher leaves; a principal cannot record their own or another
	// principal's exit, only the platform admin can.
	staffExit := func(id string) string { return base + "/users/" + id + "/exit" }
	e.must(400, "POST", staffExit(w.Student2), w.PrincipalTok, map[string]string{"reason": "RESIGNED"})
	e.must(403, "POST", staffExit(w.Teacher1), w.Teacher2Tok, map[string]string{"reason": "RESIGNED"})
	e.must(403, "POST", staffExit(w.Teacher1), other.PrincipalTok, map[string]string{"reason": "RESIGNED"})
	e.must(200, "POST", staffExit(w.Teacher1), w.PrincipalTok, map[string]string{"reason": "RESIGNED"})
	require.Equal(t, 401, e.req("GET", base+"/classes", w.Teacher1Tok, nil).Code, "teacher signed out")
	e.must(403, "POST", staffExit(w.Principal), w.PrincipalTok, map[string]string{"reason": "RETIRED"})
	e.must(200, "POST", staffExit(w.Principal), e.admin, map[string]string{"reason": "RETIRED"})
	e.must(204, "DELETE", staffExit(w.Principal), e.admin, nil)
	require.Equal(t, 401, e.req("GET", base+"/departures", w.PrincipalTok, nil).Code, "old principal token revoked")
	e.must(204, "DELETE", staffExit(w.Teacher1), e.admin, nil)
}
