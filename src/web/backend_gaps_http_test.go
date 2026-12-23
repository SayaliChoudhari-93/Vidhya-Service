package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// refreshCookie returns the vidhya_refresh cookie a response set, if any.
func refreshCookie(r resp) *http.Cookie {
	for _, c := range r.Result().Cookies() {
		if c.Name == refreshCookieName {
			return c
		}
	}
	return nil
}

// TestRefreshCookie: a browser client asks for the refresh token as an
// httpOnly cookie; it never appears in the body, refresh reads it only with
// the header, rotation still kills the old one, and logout clears it.
func TestRefreshCookie(t *testing.T) {
	e := newTestEnv(t, nil)
	e.seedSchool("RCK")
	hdr := []string{refreshTransportHeader, "cookie"}
	body := map[string]interface{}{"email": "s1@rck.test", "password": testPass, "rememberDevice": true}

	r := e.req("POST", "/v1/auth/login", "", body, hdr...)
	require.Equal(t, 200, r.Code, r.Body.String())
	require.NotContains(t, r.Body.String(), "refreshToken")
	require.Equal(t, true, r.m()["refreshInCookie"])
	c := refreshCookie(r)
	require.NotNil(t, c)
	require.True(t, c.HttpOnly)
	require.Equal(t, http.SameSiteStrictMode, c.SameSite)
	require.Equal(t, prefix+"/v1/auth", c.Path)

	refresh := func(cookie *http.Cookie, headers ...string) resp {
		req := httptest.NewRequest("POST", prefix+"/v1/auth/refresh", nil)
		req.AddCookie(cookie)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, req)
		return resp{ResponseRecorder: w, t: t}
	}

	t.Run("without the header the cookie is ignored", func(t *testing.T) {
		require.Equal(t, 400, refresh(c).Code)
	})
	var next *http.Cookie
	t.Run("with the header refresh rotates the cookie", func(t *testing.T) {
		rr := refresh(c, hdr...)
		require.Equal(t, 200, rr.Code, rr.Body.String())
		require.NotContains(t, rr.Body.String(), "refreshToken")
		require.NotEmpty(t, rr.m()["accessToken"])
		next = refreshCookie(rr)
		require.NotNil(t, next)
		require.NotEqual(t, c.Value, next.Value)
	})
	t.Run("the old cookie is dead and a refused refresh clears it", func(t *testing.T) {
		rr := refresh(c, hdr...)
		require.Equal(t, 401, rr.Code)
		cleared := refreshCookie(rr)
		require.NotNil(t, cleared)
		require.True(t, cleared.MaxAge < 0)
	})
	t.Run("logout clears the cookie and revokes it", func(t *testing.T) {
		rr := refresh(next, hdr...)
		require.Equal(t, 200, rr.Code)
		var tok struct{ AccessToken string }
		rr.json(&tok)
		last := refreshCookie(rr)
		lo := e.req("POST", "/v1/auth/logout", tok.AccessToken, nil)
		require.Equal(t, 204, lo.Code)
		require.True(t, refreshCookie(lo).MaxAge < 0)
		require.Equal(t, 401, refresh(last, hdr...).Code)
	})
	t.Run("clients without the header still get the token in the body", func(t *testing.T) {
		r := e.login("s1@rck.test", testPass)
		require.Equal(t, 200, r.Code)
		require.True(t, strings.Contains(r.Body.String(), "refreshToken"))
		require.Nil(t, refreshCookie(r))
	})
	t.Run("CORS lets the browser send the header", func(t *testing.T) {
		require.Contains(t, allowedCORSHeaders, refreshTransportHeader)
	})
}

// TestStaffListsOwnClasses: a custom-role holder lists only the divisions
// their assignment covers; without an assignment, none; another school's
// classes never appear.
func TestStaffListsOwnClasses(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("SLC")
	other := e.seedSchool("SLD")
	base := "/v1/schools/" + w.SchoolID
	role := e.customRole(w, "Attendance helper", model.PermAttendanceMark)

	idle := e.tokenFor(e.staffUser(w, "Idle"))
	require.Empty(t, e.must(200, "GET", base+"/classes", idle, nil).list())

	helper := e.staffUser(w, "Helper")
	e.assign(w, helper, role, w.Class1)
	tok := e.tokenFor(helper)
	rows := e.must(200, "GET", base+"/classes", tok, nil).list()
	require.Len(t, rows, 1)
	require.Equal(t, w.Class1, rows[0]["id"])

	require.Equal(t, 403, e.req("GET", "/v1/schools/"+other.SchoolID+"/classes", tok, nil).Code)
	// Students and parents still cannot list the school's classes.
	require.Equal(t, 403, e.req("GET", base+"/classes", w.Student1Tok, nil).Code)
	require.Equal(t, 403, e.req("GET", base+"/classes", w.Parent1Tok, nil).Code)
}

// TestMyClassForStudent: a student sees their own division with the class
// teacher's and subject teachers' names; other roles and schools cannot.
func TestMyClassForStudent(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("MCS")
	other := e.seedSchool("MCT")
	path := "/v1/schools/" + w.SchoolID + "/me/class"

	var got struct {
		Class            struct{ ID string }
		ClassTeacherName string
		Subjects         []struct {
			SubjectName, TeacherName string
		}
	}
	e.must(200, "GET", path, w.Student1Tok, nil).json(&got)
	require.Equal(t, w.Class1, got.Class.ID)
	require.Equal(t, "Tea One", got.ClassTeacherName)
	require.Len(t, got.Subjects, 1)
	require.Equal(t, "Mathematics", got.Subjects[0].SubjectName)
	require.Equal(t, "Tea One", got.Subjects[0].TeacherName)

	for _, tok := range []string{w.Teacher1Tok, w.Parent1Tok, w.PrincipalTok, w.AccountantTok} {
		require.Equal(t, 403, e.req("GET", path, tok, nil).Code)
	}
	require.Equal(t, 403, e.req("GET", "/v1/schools/"+other.SchoolID+"/me/class", w.Student1Tok, nil).Code)
	// The admin has no division.
	require.Equal(t, 404, e.req("GET", path, e.admin, nil).Code)
}

// TestClassSubjectsCarryNames: the subject list names subject and teacher.
func TestClassSubjectsCarryNames(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("CSN")
	rows := e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/classes/"+w.Class2+"/subjects", w.PrincipalTok, nil).list()
	require.Len(t, rows, 1)
	require.Equal(t, "Science", rows[0]["subjectName"])
	require.Equal(t, "SCI", rows[0]["subjectCode"])
	require.Equal(t, "Tea Two", rows[0]["teacherName"])
	require.Equal(t, w.Science, rows[0]["subjectId"])
}
