package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func TestDeactivatedSchoolIsLockedOut(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("OFF")
	other := e.seedSchool("ON")
	base := "/v1/schools/" + w.SchoolID

	lr := e.login("s1@off.test", testPass)
	require.Equal(t, http.StatusOK, lr.Code, lr.Body.String())
	var sess struct{ AccessToken, RefreshToken string }
	lr.json(&sess)

	// Only the platform admin may deactivate or reactivate a school.
	require.Equal(t, http.StatusForbidden, e.req("DELETE", base, w.PrincipalTok, nil).Code)
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/activate", w.PrincipalTok, nil).Code)
	e.must(204, "DELETE", base, e.admin, nil)

	// Every existing session of the school ends at once...
	for _, tok := range []string{w.PrincipalTok, w.AccountantTok, w.Teacher1Tok, w.Parent1Tok, sess.AccessToken} {
		require.Equal(t, http.StatusUnauthorized, e.req("GET", base+"/students/"+w.Student1, tok, nil).Code)
	}
	require.Equal(t, http.StatusUnauthorized, e.req("POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": sess.RefreshToken}).Code)
	// ...no new one can be started...
	r := e.login("s1@off.test", testPass)
	require.Equal(t, http.StatusForbidden, r.Code)
	require.Contains(t, r.Body.String(), "school's account is not active")
	// ...other schools and the platform admin are unaffected.
	e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/students", other.PrincipalTok, nil)
	e.must(200, "GET", base+"/students", e.admin, nil)

	e.must(204, "POST", base+"/activate", e.admin, nil)
	e.must(200, "POST", "/v1/auth/login", "", map[string]string{"email": "s1@off.test", "password": testPass})
	e.must(200, "GET", base+"/students", e.tokenFor(w.Principal), nil)
	require.Equal(t, http.StatusNotFound, e.req("POST", "/v1/schools/no-such-school/activate", e.admin, nil).Code)

	var n int64
	require.NoError(t, e.a.DB.Model(&model.AuditLog{}).Where("action IN ?", []string{"DEACTIVATE_SCHOOL", "ACTIVATE_SCHOOL"}).Count(&n).Error)
	require.EqualValues(t, 2, n)
}

// A school switched off directly in the database (no session revocation)
// is still refused on the next request.
func TestSchoolSwitchedOffInDatabaseIsRefused(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("DBOFF")
	base := "/v1/schools/" + w.SchoolID
	tok := e.tokenFor(w.Principal)
	e.must(200, "GET", base+"/students", tok, nil)
	require.NoError(t, e.a.DB.Model(&model.School{}).Where("id = ?", w.SchoolID).Update("is_active", false).Error)
	// The positive answer may be cached for a few seconds: use a fresh router.
	e2 := e.withFreshRouter()
	require.Equal(t, http.StatusForbidden, e2.req("GET", base+"/students", tok, nil).Code)
}

func (e *testEnv) withFreshRouter() *testEnv {
	c := *e
	c.h = NewRouter(e.a)
	return &c
}
