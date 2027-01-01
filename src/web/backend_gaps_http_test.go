package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
	t.Run("kept sign-in: the cookie lasts until the session's hard end, at most 12h", func(t *testing.T) {
		require.Greater(t, c.MaxAge, 11*3600)
		require.LessOrEqual(t, c.MaxAge, 12*3600)
	})
	t.Run("without keep-me-signed-in the cookie ends with the browser, and Continue extends the session", func(t *testing.T) {
		r := e.req("POST", "/v1/auth/login", "", map[string]interface{}{"email": "s1@rck.test", "password": testPass}, hdr...)
		require.Equal(t, 200, r.Code, r.Body.String())
		sc := refreshCookie(r)
		require.NotNil(t, sc)
		require.Equal(t, 0, sc.MaxAge, "a browser-session cookie")
		var first struct{ SessionExpiresAt, SessionEndsAt time.Time }
		r.json(&first)
		require.WithinDuration(t, time.Now().Add(time.Hour), first.SessionExpiresAt, time.Minute)
		require.WithinDuration(t, time.Now().Add(12*time.Hour), first.SessionEndsAt, time.Minute)

		req := httptest.NewRequest("POST", prefix+"/v1/auth/refresh", strings.NewReader(`{"extend":true}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(refreshTransportHeader, "cookie")
		req.AddCookie(sc)
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, req)
		rr := resp{ResponseRecorder: w, t: t}
		require.Equal(t, 200, rr.Code, rr.Body.String())
		var next struct{ SessionExpiresAt time.Time }
		rr.json(&next)
		require.False(t, next.SessionExpiresAt.Before(first.SessionExpiresAt))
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

// TestListsCarryNames: exam results, leave requests, custom-role
// assignments and concessions name the person or thing they reference.
func TestListsCarryNames(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("LCN")
	base := "/v1/schools/" + w.SchoolID

	e.must(201, "POST", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, map[string]interface{}{"studentId": w.Student1, "marksObtained": 40})
	res := e.must(200, "GET", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, nil).list()
	require.Len(t, res, 1)
	require.Equal(t, "Stu BLCN", res[0]["studentName"])
	require.Equal(t, "ADM-1", res[0]["admissionNumber"])
	require.Equal(t, "1", res[0]["rollNumber"])

	e.must(201, "POST", base+"/leave-requests", w.Parent1Tok, map[string]string{
		"userId": w.Student1, "fromDate": "2026-12-21", "toDate": "2026-12-22", "reason": "fever"})
	leave := e.must(200, "GET", base+"/leave-requests", w.PrincipalTok, nil).list()
	require.Equal(t, "Stu BLCN", leave[0]["userName"])
	mine := e.must(200, "GET", base+"/me/leave-requests", w.Parent1Tok, nil).list()
	require.Equal(t, "Stu BLCN", mine[0]["userName"])

	role := e.customRole(w, "Librarian", model.PermStudentsDirectory)
	staffID := e.staffUser(w, "Lib")
	e.assign(w, staffID, role)
	as := e.must(200, "GET", base+"/staff/"+staffID+"/assignments", e.admin, nil).list()
	require.Equal(t, "Librarian", as[0]["roleName"])

	var ct model.FeeConcessionType
	e.must(201, "POST", base+"/concession-types", w.PrincipalTok, map[string]interface{}{"code": "SIB", "name": "Sibling", "percent": 10}).json(&ct)
	e.must(201, "POST", base+"/students/"+w.Student1+"/concessions", w.PrincipalTok, map[string]string{"concessionTypeId": ct.ID})
	cs := e.must(200, "GET", base+"/students/"+w.Student1+"/concessions", w.AccountantTok, nil).list()
	require.Equal(t, "Sibling", cs[0]["concessionName"])
}

// TestParentsDirectory: the office finds, reads and corrects parents;
// nobody else can, and never across schools.
func TestParentsDirectory(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PDR")
	other := e.seedSchool("PDS")
	base := "/v1/schools/" + w.SchoolID

	rows := e.must(200, "GET", base+"/parents?q=par", w.PrincipalTok, nil).list()
	require.Len(t, rows, 1)
	require.Equal(t, w.Parent1, rows[0]["id"])
	kids := rows[0]["children"].([]interface{})
	require.Len(t, kids, 1)
	require.Equal(t, "Stu BPDR", kids[0].(map[string]interface{})["name"])
	require.Equal(t, "10-A", kids[0].(map[string]interface{})["className"])
	require.Empty(t, e.must(200, "GET", base+"/parents?q=nobody", w.PrincipalTok, nil).list())

	e.must(200, "GET", base+"/parents/"+w.Parent1, w.PrincipalTok, nil)
	got := e.must(200, "PUT", base+"/parents/"+w.Parent1, w.PrincipalTok, map[string]string{"phone": "+91 99999 11111", "lastName": "Sharma"}).m()
	require.Equal(t, "+919999911111", got["phone"])
	require.Equal(t, "Sharma", got["lastName"])
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", "CONTACT_UPDATED", w.Parent1))
	require.Equal(t, 400, e.req("PUT", base+"/parents/"+w.Parent1, w.PrincipalTok, map[string]string{"phone": "12ab"}).Code)
	require.Equal(t, 400, e.req("PUT", base+"/parents/"+w.Parent1, w.PrincipalTok, map[string]string{}).Code)
	// A teacher's id is not a parent's.
	require.Equal(t, 404, e.req("GET", base+"/parents/"+w.Teacher1, w.PrincipalTok, nil).Code)
	require.Equal(t, 404, e.req("PUT", base+"/parents/"+w.Student1, w.PrincipalTok, map[string]string{"lastName": "X"}).Code)

	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.Equal(t, 403, e.req("GET", base+"/parents", tok, nil).Code)
		require.Equal(t, 403, e.req("GET", base+"/parents/"+w.Parent1, tok, nil).Code)
		require.Equal(t, 403, e.req("PUT", base+"/parents/"+w.Parent1, tok, map[string]string{"lastName": "X"}).Code)
	}
	// Another school's principal, or this principal on another school's id.
	require.Equal(t, 403, e.req("GET", base+"/parents", other.PrincipalTok, nil).Code)
	require.Contains(t, []int{403, 404}, e.req("GET", base+"/parents/"+other.Parent1, w.PrincipalTok, nil).Code)
	require.Contains(t, []int{403, 404}, e.req("PUT", base+"/parents/"+other.Parent1, w.PrincipalTok, map[string]string{"lastName": "X"}).Code)
}

// TestUpdateUserContact: the office corrects the name or phone of anyone in
// the school (a misspelt surname of a teacher or student included); only
// the platform admin edits a principal.
func TestUpdateUserContact(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("UUC")
	other := e.seedSchool("UUD")
	base := "/v1/schools/" + w.SchoolID
	body := map[string]string{"firstName": "Asha"}

	require.Equal(t, "Asha", e.must(200, "PUT", base+"/users/"+w.Accountant, w.PrincipalTok, body).m()["firstName"])
	e.must(200, "PUT", base+"/users/"+w.Parent1, w.PrincipalTok, body)
	e.must(200, "PUT", base+"/users/"+e.staffUser(w, "Bus"), w.PrincipalTok, body)
	require.Equal(t, 403, e.req("PUT", base+"/users/"+w.Principal, w.PrincipalTok, body).Code)
	e.must(200, "PUT", base+"/users/"+w.Principal, e.admin, body)
	fix := map[string]string{"lastName": "Kulkarni"}
	require.Equal(t, "Kulkarni", e.must(200, "PUT", base+"/users/"+w.Teacher1, w.PrincipalTok, fix).m()["lastName"])
	require.Equal(t, "Kulkarni", e.must(200, "PUT", base+"/users/"+w.Student1, w.PrincipalTok, fix).m()["lastName"])
	require.Equal(t, 400, e.req("PUT", base+"/users/"+w.Teacher1, w.PrincipalTok, map[string]string{"lastName": "  "}).Code)
	require.Equal(t, 403, e.req("PUT", base+"/users/"+w.Teacher2, w.Teacher1Tok, fix).Code)
	require.Equal(t, 403, e.req("PUT", base+"/users/"+w.Student1, w.Student1Tok, fix).Code)
	require.Equal(t, 403, e.req("PUT", base+"/users/"+w.Student2, w.Parent1Tok, fix).Code)
	require.Contains(t, []int{403, 404}, e.req("PUT", base+"/users/"+other.Teacher1, w.PrincipalTok, fix).Code)
	require.Contains(t, []int{403, 404}, e.req("PUT", "/v1/schools/"+other.SchoolID+"/users/"+w.Teacher1, other.PrincipalTok, fix).Code)

	require.Equal(t, 403, e.req("PUT", base+"/users/"+w.Parent1, w.Teacher1Tok, body).Code)
	require.Equal(t, 403, e.req("PUT", base+"/users/"+w.Parent1, w.AccountantTok, body).Code)
	require.Contains(t, []int{403, 404}, e.req("PUT", base+"/users/"+other.Parent1, w.PrincipalTok, body).Code)
}

// TestProfileChanges: a user asks, the office approves or rejects; nothing
// changes before approval; a parent asks only for their own child.
func TestProfileChanges(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PCH")
	other := e.seedSchool("PCI")
	base := "/v1/schools/" + w.SchoolID

	var phone model.ProfileChangeRequest
	e.must(201, "POST", base+"/me/profile-changes", w.Parent1Tok, map[string]string{"field": "PHONE", "newValue": "+91 98111 22233"}).json(&phone)
	require.Equal(t, model.ProfileChangePending, phone.Status)
	require.Equal(t, 409, e.req("POST", base+"/me/profile-changes", w.Parent1Tok, map[string]string{"field": "PHONE", "newValue": "+91 98111 22244"}).Code)

	var addr model.ProfileChangeRequest
	e.must(201, "POST", base+"/me/profile-changes", w.Parent1Tok, map[string]string{
		"field": "ADDRESS", "newValue": "12 Lodhi Road, New Delhi", "studentUserId": w.Student1}).json(&addr)
	require.Equal(t, w.Student1, addr.SubjectID)
	// Not their child; bad input.
	require.Equal(t, 403, e.req("POST", base+"/me/profile-changes", w.Parent1Tok, map[string]string{
		"field": "ADDRESS", "newValue": "x", "studentUserId": w.Student2}).Code)
	require.Equal(t, 400, e.req("POST", base+"/me/profile-changes", w.Parent1Tok, map[string]string{"field": "EMAIL", "newValue": "a@b.c"}).Code)
	require.Equal(t, 400, e.req("POST", base+"/me/profile-changes", w.Teacher1Tok, map[string]string{"field": "ADDRESS", "newValue": "x"}).Code)
	e.must(201, "POST", base+"/me/profile-changes", w.Student2Tok, map[string]string{"field": "ADDRESS", "newValue": "Flat 4, Saket"})

	require.Len(t, e.must(200, "GET", base+"/me/profile-changes", w.Parent1Tok, nil).list(), 2)
	pending := e.must(200, "GET", base+"/profile-changes?status=PENDING", w.PrincipalTok, nil).list()
	require.Len(t, pending, 3)
	require.Equal(t, "Par EntPCH", pending[0]["requestedByName"])

	// Nothing changed yet.
	require.NotEqual(t, "+919811122233", e.must(200, "GET", base+"/parents/"+w.Parent1, w.PrincipalTok, nil).m()["phone"])

	e.must(200, "POST", base+"/profile-changes/"+phone.ID+"/approve", w.PrincipalTok, map[string]string{"note": "checked by phone"})
	require.Equal(t, "+919811122233", e.must(200, "GET", base+"/parents/"+w.Parent1, w.PrincipalTok, nil).m()["phone"])
	require.Equal(t, 409, e.req("POST", base+"/profile-changes/"+phone.ID+"/reject", w.PrincipalTok, nil).Code)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", "PROFILE_CHANGE_APPROVED", phone.ID))

	e.must(200, "POST", base+"/profile-changes/"+addr.ID+"/reject", w.PrincipalTok, nil)
	stu := e.must(200, "GET", base+"/students/"+w.Student1, w.PrincipalTok, nil).m()
	require.NotEqual(t, "12 Lodhi Road, New Delhi", stu["address"])

	// Only the office reviews; never another school's.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok} {
		require.Equal(t, 403, e.req("GET", base+"/profile-changes", tok, nil).Code)
		require.Equal(t, 403, e.req("POST", base+"/profile-changes/"+addr.ID+"/approve", tok, nil).Code)
	}
	require.Equal(t, 403, e.req("GET", base+"/profile-changes", other.PrincipalTok, nil).Code)
	require.Equal(t, 404, e.req("POST", "/v1/schools/"+other.SchoolID+"/profile-changes/"+addr.ID+"/approve", other.PrincipalTok, nil).Code)
	require.Empty(t, e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/profile-changes", other.PrincipalTok, nil).list())
}

// TestLogoutThisDeviceOnly: "Sign out here" ends only this device's
// session; another device stays signed in, and a refresh token of another
// user sent with the request changes nothing.
func TestLogoutThisDeviceOnly(t *testing.T) {
	e := newTestEnv(t, nil)
	e.seedSchool("LDO")
	e.seedSchool("LDX")
	tokens := func(r resp) (access, refresh string) {
		var b struct{ AccessToken, RefreshToken string }
		r.json(&b)
		return b.AccessToken, b.RefreshToken
	}
	laptopAT, laptopRT := tokens(e.login("s1@ldo.test", testPass))
	_, phoneRT := tokens(e.login("s1@ldo.test", testPass))
	_, otherRT := tokens(e.login("s1@ldx.test", testPass))

	r := e.req("POST", "/v1/auth/logout?device=true", laptopAT, map[string]string{"refreshToken": otherRT})
	require.Equal(t, 204, r.Code, r.Body.String())
	require.Equal(t, 200, e.req("POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": otherRT}).Code, "another user's session is untouched")

	r = e.req("POST", "/v1/auth/logout?device=true", laptopAT, map[string]string{"refreshToken": laptopRT})
	require.Equal(t, 204, r.Code, r.Body.String())
	require.Equal(t, 401, e.req("POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": laptopRT}).Code, "this device is signed out")
	require.Equal(t, 200, e.req("POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": phoneRT}).Code, "the other device stays signed in")
}
