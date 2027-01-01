package web

import (
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

type gradeOut struct {
	Name       string `json:"name"`
	GradeLevel *int   `json:"gradeLevel"`
	Divisions  []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Section string `json:"section"`
	} `json:"divisions"`
}

func sections(n int) []map[string]interface{} {
	out := make([]map[string]interface{}, n)
	for i := range out {
		out[i] = map[string]interface{}{"section": string(rune('A' + i))}
	}
	return out
}

func (e *testEnv) createDivisions(w *world, name string, divs []map[string]interface{}) map[string]string {
	e.t.Helper()
	var created []struct {
		ID      string `json:"id"`
		Section string `json:"section"`
	}
	e.must(201, "POST", "/v1/schools/"+w.SchoolID+"/classes/divisions", w.PrincipalTok, map[string]interface{}{
		"name": name, "academicYear": "2026-27", "divisions": divs}).json(&created)
	ids := map[string]string{}
	for _, c := range created {
		ids[c.Section] = c.ID
	}
	return ids
}

// The owner's example: class 2 has A, B, C; class 4 has two divisions;
// class 6 has ten. A teacher who is class teacher of 2-B and teaches one
// subject in 4-C sees those two divisions (plus her existing 10-B) and
// nothing of class 9 or any other division.
func TestDivisionsOfAStandardAndTeacherVisibility(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("GRD")
	base := "/v1/schools/" + w.SchoolID

	c2 := e.createDivisions(w, "2", []map[string]interface{}{
		{"section": "A"}, {"section": "B", "classTeacherId": w.Teacher2}, {"section": "C"}})
	c4 := e.createDivisions(w, "4", []map[string]interface{}{{"section": "B"}, {"section": "C"}})
	c6 := e.createDivisions(w, "6", sections(10))
	c9 := e.createDivisions(w, "9", sections(1))
	require.Len(t, c6, 10)
	e.expert(w, w.Teacher2, w.Maths)
	e.must(201, "POST", base+"/classes/"+c4["C"]+"/subjects", w.PrincipalTok, map[string]string{
		"subjectId": w.Maths, "teacherId": w.Teacher2})

	s2b := e.addStudent(w, "21", c2["B"])
	s4c := e.addStudent(w, "41", c4["C"])
	s4b := e.addStudent(w, "42", c4["B"])
	s9 := e.addStudent(w, "91", c9["A"])

	// The principal sees every standard, ordered 2, 4, 6, 9, 10 (not "10" first).
	var all []gradeOut
	e.must(200, "GET", base+"/grades?academicYear=2026-27", w.PrincipalTok, nil).json(&all)
	var names []string
	for _, g := range all {
		names = append(names, g.Name)
	}
	require.Equal(t, []string{"2", "4", "6", "9", "10"}, names)
	require.Len(t, all[2].Divisions, 10)
	require.Equal(t, 6, *all[2].GradeLevel)

	// The teacher sees exactly 2-B, 4-C and her original 10-B.
	var mine []gradeOut
	e.must(200, "GET", base+"/grades", w.Teacher2Tok, nil).json(&mine)
	got := map[string]bool{}
	for _, g := range mine {
		for _, d := range g.Divisions {
			got[d.Name+"-"+d.Section] = true
		}
	}
	require.Equal(t, map[string]bool{"2-B": true, "4-C": true, "10-B": true}, got)

	ok := []string{s2b, s4c}
	for _, s := range ok {
		e.must(200, "GET", base+"/students/"+s, w.Teacher2Tok, nil)
	}
	for _, s := range []string{s4b, s9} {
		require.Equal(t, 403, e.req("GET", base+"/students/"+s, w.Teacher2Tok, nil).Code)
	}
	for _, c := range []string{c9["A"], c4["B"], c2["A"], c6["J"]} {
		require.Equal(t, 403, e.req("GET", base+"/classes/"+c+"/attendance", w.Teacher2Tok, nil).Code)
	}
	var students []struct {
		UserID string `json:"userId"`
	}
	e.must(200, "GET", base+"/students?limit=100", w.Teacher2Tok, nil).json(&students)
	seen := map[string]bool{}
	for _, s := range students {
		seen[s.UserID] = true
	}
	require.True(t, seen[s2b] && seen[s4c])
	require.False(t, seen[s4b] || seen[s9])

	// A student and a parent see only their own division.
	var own []gradeOut
	e.must(200, "GET", base+"/grades", w.Student1Tok, nil).json(&own)
	require.Len(t, own, 1)
	require.Len(t, own[0].Divisions, 1)
	require.Equal(t, w.Class1, own[0].Divisions[0].ID)
	e.must(200, "GET", base+"/grades", w.Parent1Tok, nil).json(&own)
	require.Len(t, own, 1)
	require.Equal(t, w.Class1, own[0].Divisions[0].ID)
}

func TestCreateDivisionsIsAllOrNothing(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("DVA")
	w2 := e.seedSchool("DVB")
	path := "/v1/schools/" + w.SchoolID + "/classes/divisions"
	body := func(divs []map[string]interface{}) map[string]interface{} {
		return map[string]interface{}{"name": "5", "academicYear": "2026-27", "divisions": divs}
	}

	// Wrong roles.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Student1Tok, w.Parent1Tok} {
		require.Equal(t, 403, e.req("POST", path, tok, body(sections(2))).Code)
	}
	// Another school's principal, and another school's teacher as class teacher.
	require.Equal(t, 403, e.req("POST", path, w2.PrincipalTok, body(sections(2))).Code)
	require.Equal(t, 404, e.req("POST", path, w.PrincipalTok, body([]map[string]interface{}{
		{"section": "A", "classTeacherId": w2.Teacher1}})).Code)

	// Bad input.
	for _, b := range []map[string]interface{}{
		body(nil), body(sections(31)),
		body([]map[string]interface{}{{"section": "A"}, {"section": "a"}}),
		body([]map[string]interface{}{{"section": ""}}),
		{"name": "5", "academicYear": "2026-27", "gradeLevel": 99, "divisions": sections(1)},
		{"name": "", "academicYear": "2026-27", "divisions": sections(1)},
	} {
		require.Equal(t, 400, e.req("POST", path, w.PrincipalTok, b).Code, "%v", b)
	}

	// 5-B exists, so a request for A, B, C creates nothing.
	e.createDivisions(w, "5", []map[string]interface{}{{"section": "B"}})
	r := e.req("POST", path, w.PrincipalTok, body(sections(3)))
	require.Equal(t, 409, r.Code, r.Body.String())
	var grades []gradeOut
	e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/grades?academicYear=2026-27", w.PrincipalTok, nil).json(&grades)
	for _, g := range grades {
		if g.Name == "5" {
			require.Len(t, g.Divisions, 1)
		}
	}
}

// Deleting a division would cascade away its attendance and exams, so it
// is refused while it holds students or history; an empty one can go.
func TestDivisionWithHistoryCannotBeDeleted(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("DEL")
	base := "/v1/schools/" + w.SchoolID

	r := e.req("DELETE", base+"/classes/"+w.Class1, w.PrincipalTok, nil)
	require.Equal(t, 409, r.Code, r.Body.String())
	require.Contains(t, r.Body.String(), "attendance records")
	e.must(200, "GET", base+"/exams/"+w.Exam1, w.PrincipalTok, nil)
	e.must(200, "GET", base+"/classes/"+w.Class1+"/attendance?date=2026-07-01", w.PrincipalTok, nil)

	empty := e.createDivisions(w, "3", []map[string]interface{}{{"section": "Z"}})
	e.must(204, "DELETE", base+"/classes/"+empty["Z"], w.PrincipalTok, nil)
	require.Equal(t, 404, e.req("GET", base+"/classes/"+empty["Z"], w.PrincipalTok, nil).Code)
}

// Giving a teacher a division gives them its children's data, so every
// allocation change is audited.
func TestDivisionAllocationChangesAreAudited(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("AUD")
	base := "/v1/schools/" + w.SchoolID
	audited := func(action, classID string) {
		t.Helper()
		require.Positive(t, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", action, classID), action)
	}

	c := e.createDivisions(w, "7", []map[string]interface{}{{"section": "A"}})
	audited("CREATE_DIVISION", c["A"])

	e.must(200, "PUT", base+"/classes/"+c["A"], w.PrincipalTok, map[string]string{"classTeacherId": w.Teacher2})
	audited("ASSIGN_CLASS_TEACHER", c["A"])

	var cs struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/classes/"+c["A"]+"/subjects", w.PrincipalTok, map[string]string{
		"subjectId": w.Maths, "teacherId": w.Teacher1}).json(&cs)
	audited("ALLOCATE_SUBJECT_TEACHER", c["A"])
	e.must(204, "DELETE", base+"/classes/"+c["A"]+"/subjects/"+cs.ID, w.PrincipalTok, nil)
	audited("REMOVE_SUBJECT_TEACHER", c["A"])

	e.must(204, "DELETE", base+"/classes/"+c["A"], w.PrincipalTok, nil)
	audited("DELETE_CLASS", c["A"])
}

// TestClassesCarryTheClassTeachersName: a class comes with its class
// teacher's name (list, one class, after an update), so no screen has to
// show the ID; the name is looked up in the same school only.
func TestClassesCarryTheClassTeachersName(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("CTN")
	base := "/v1/schools/" + w.SchoolID
	c := e.createDivisions(w, "6", []map[string]interface{}{{"section": "A"}, {"section": "B"}})
	var teacher model.User
	require.NoError(t, e.a.DB.First(&teacher, "id = ?", w.Teacher2).Error)
	want := teacher.FirstName + " " + teacher.LastName

	got := e.must(200, "PUT", base+"/classes/"+c["A"], w.PrincipalTok, map[string]string{"classTeacherId": w.Teacher2}).m()
	require.Equal(t, want, got["classTeacherName"], "the updated class")
	require.Equal(t, want, e.must(200, "GET", base+"/classes/"+c["A"], w.PrincipalTok, nil).m()["classTeacherName"], "one class")
	found := 0
	for _, row := range e.must(200, "GET", base+"/classes?limit=200", w.PrincipalTok, nil).list() {
		switch row["id"] {
		case c["A"]:
			require.Equal(t, want, row["classTeacherName"])
			found++
		case c["B"]:
			require.Nil(t, row["classTeacherName"], "no class teacher, no name")
			found++
		}
	}
	require.Equal(t, 2, found)

	// Another school's admin-visible list never names this school's teacher.
	other := e.seedSchool("CTX")
	for _, row := range e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/classes?limit=200", other.PrincipalTok, nil).list() {
		require.NotEqual(t, want, row["classTeacherName"])
	}
}
