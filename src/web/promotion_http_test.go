package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func (e *testEnv) classOf(w *world, studentID string) *string {
	e.t.Helper()
	var s struct {
		ClassID *string `json:"classId"`
	}
	e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/students/"+studentID, w.PrincipalTok, nil).json(&s)
	return s.ClassID
}

func (e *testEnv) addStudent(w *world, n, classID string) string {
	e.t.Helper()
	var s struct {
		UserID string `json:"userId"`
	}
	e.must(201, "POST", "/v1/schools/"+w.SchoolID+"/students", w.PrincipalTok, map[string]interface{}{
		"firstName": "Extra", "lastName": "Extra" + nm(n), "email": "extra" + n + "@" + w.Code + ".test", "phone": nextPhone(),
		"password": testPass, "admissionNumber": "ADM-X" + n, "rollNumber": n, "classId": classID,
	}).json(&s)
	return s.UserID
}

func TestSinglePromotionMovesTheStudent(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PRM")
	other := e.seedSchool("PRM2")
	base := "/v1/schools/" + w.SchoolID

	// The old endpoint only wrote history; the student now really moves.
	var p map[string]interface{}
	e.must(201, "POST", base+"/promotions", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student2, "fromClassId": w.Class2, "toClassId": w.Class1}).json(&p)
	require.Equal(t, w.Class1, *e.classOf(w, w.Student2))
	require.Equal(t, w.Class2, p["fromClassId"])
	require.NotEqual(t, "0001-01-01T00:00:00Z", p["promotedAt"])

	// A stale screen cannot move the student again from the old class.
	require.Equal(t, http.StatusConflict, e.req("POST", base+"/promotions", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student2, "fromClassId": w.Class2, "toClassId": w.Class1}).Code)
	require.Equal(t, http.StatusBadRequest, e.req("POST", base+"/promotions", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student2, "toClassId": w.Class1}).Code, "already there")
	require.Equal(t, http.StatusBadRequest, e.req("POST", base+"/promotions", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student2}).Code, "no destination")
	require.Equal(t, http.StatusBadRequest, e.req("POST", base+"/promotions", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student2, "toClassId": w.Class2, "graduate": true}).Code)

	// Graduation clears the class.
	e.must(201, "POST", base+"/promotions", w.PrincipalTok, map[string]interface{}{"studentUserId": w.Student2, "graduate": true})
	require.Nil(t, e.classOf(w, w.Student2))

	// Wrong role and another school's IDs.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.Equal(t, http.StatusForbidden, e.req("POST", base+"/promotions", tok, map[string]interface{}{
			"studentUserId": w.Student1, "toClassId": w.Class2}).Code)
	}
	require.Equal(t, http.StatusNotFound, e.req("POST", base+"/promotions", w.PrincipalTok, map[string]interface{}{
		"studentUserId": other.Student1, "toClassId": w.Class2}).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", base+"/promotions", w.PrincipalTok, map[string]interface{}{
		"studentUserId": w.Student1, "toClassId": other.Class2}).Code)
	require.Equal(t, w.Class1, *e.classOf(w, w.Student1))
}

func TestBulkPromotion(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("BPR")
	other := e.seedSchool("BPR2")
	base := "/v1/schools/" + w.SchoolID
	year := e.yearOf(w)
	extra := e.addStudent(w, "7", w.Class1)
	stay := e.addStudent(w, "8", w.Class1)
	// The roll number 1 is free in Class2 only because promotion clears roll numbers.
	e.addStudent(w, "1", w.Class2)

	path := base + "/promotions/bulk"
	body := map[string]interface{}{"fromClassId": w.Class1, "toClassId": w.Class2, "holdBack": []string{stay},
		"fromAcademicYearId": year, "toAcademicYearId": year}

	// Wrong role, other school, bad payloads: nothing moves.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Parent1Tok, w.Student1Tok} {
		require.Equal(t, http.StatusForbidden, e.req("POST", path, tok, body).Code)
	}
	require.Equal(t, http.StatusNotFound, e.req("POST", path, w.PrincipalTok, map[string]interface{}{
		"fromClassId": w.Class1, "toClassId": other.Class2}).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", path, w.PrincipalTok, map[string]interface{}{
		"fromClassId": w.Class1, "toClassId": w.Class2, "holdBack": []string{other.Student1}}).Code)
	require.Equal(t, http.StatusForbidden, e.req("POST", "/v1/schools/"+other.SchoolID+"/promotions/bulk", w.PrincipalTok, body).Code,
		"another school's URL")
	require.Equal(t, http.StatusBadRequest, e.req("POST", path, w.PrincipalTok, map[string]interface{}{
		"fromClassId": w.Class1, "toClassId": w.Class2, "holdBack": []string{w.Student2}}).Code, "held-back student is not in the class")
	require.Equal(t, http.StatusBadRequest, e.req("POST", path, w.PrincipalTok, map[string]interface{}{
		"fromClassId": w.Class1, "toClassId": w.Class1}).Code)
	require.Equal(t, http.StatusBadRequest, e.req("POST", path, w.PrincipalTok, map[string]interface{}{"fromClassId": w.Class1}).Code)
	require.Equal(t, w.Class1, *e.classOf(w, w.Student1))

	var res struct {
		Promoted   int      `json:"promoted"`
		HeldBack   int      `json:"heldBack"`
		StudentIDs []string `json:"studentIds"`
	}
	e.must(200, "POST", path, w.PrincipalTok, body).json(&res)
	require.Equal(t, 2, res.Promoted)
	require.Equal(t, 1, res.HeldBack)
	require.ElementsMatch(t, []string{w.Student1, extra}, res.StudentIDs)
	require.Equal(t, w.Class2, *e.classOf(w, w.Student1))
	require.Equal(t, w.Class2, *e.classOf(w, extra))
	require.Equal(t, w.Class1, *e.classOf(w, stay))

	var hist []map[string]interface{}
	e.must(200, "GET", base+"/promotions", w.PrincipalTok, nil).json(&hist)
	require.Len(t, hist, 2)

	// Running it again moves nobody else: only the held-back student is left.
	e.must(200, "POST", path, w.PrincipalTok, map[string]interface{}{"fromClassId": w.Class1, "graduate": true}).json(&res)
	require.Equal(t, 1, res.Promoted)
	require.Nil(t, e.classOf(w, stay))
}
