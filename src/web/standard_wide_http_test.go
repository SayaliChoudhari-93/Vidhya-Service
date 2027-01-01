package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// A fee plan can name a standard; a division opened mid-year shows up as
// unbilled and is added to the plan in one call.
func TestFeePlanByStandardAndUnbilledDivisions(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("FPS")
	other := e.seedSchool("FPS2")
	base := "/v1/schools/" + w.SchoolID
	year := e.yearOf(w)
	six := e.createDivisions(w, "6", sections(3))
	e.addStudent(w, "61", six["A"])
	e.addStudent(w, "63", six["C"])

	var plan model.FeePlan
	e.must(201, "POST", base+"/fee-plans", w.PrincipalTok, map[string]interface{}{
		"academicYearId": year, "feeItemId": w.FeeItem, "amount": 1000, "frequency": "ANNUAL", "gradeLevels": []int{6},
	}).json(&plan)
	require.ElementsMatch(t, []string{six["A"], six["B"], six["C"]}, plan.ClassIDs)
	e.must(400, "POST", base+"/fee-plans", w.PrincipalTok, map[string]interface{}{
		"academicYearId": year, "feeItemId": w.FeeItem, "amount": 1000, "frequency": "ANNUAL", "gradeLevels": []int{9},
	})
	clash := e.must(409, "POST", base+"/fee-plans", w.PrincipalTok, map[string]interface{}{
		"academicYearId": year, "feeItemId": w.FeeItem, "amount": 900, "frequency": "ANNUAL", "classIds": []string{six["B"]},
	})
	// The message names the division, never its ID.
	require.Contains(t, clash.Body.String(), "6-B")
	require.NotContains(t, clash.Body.String(), six["B"])
	e.must(200, "POST", base+"/fee-plans/"+plan.ID+"/generate", w.PrincipalTok, nil)

	// 6-D opens mid-year with a student: unbilled, and the report points at
	// the plan that bills the rest of class 6.
	d := e.createDivisions(w, "6", []map[string]interface{}{{"section": "D"}})["D"]
	newcomer := e.addStudent(w, "64", d)
	var unbilled []map[string]interface{}
	e.must(200, "GET", base+"/fees/unbilled-divisions?academicYearId="+year, w.AccountantTok, nil).json(&unbilled)
	byClass := map[string]map[string]interface{}{}
	for _, u := range unbilled {
		byClass[u["classId"].(string)] = u
	}
	require.Contains(t, byClass, d)
	require.EqualValues(t, 1, byClass[d]["students"])
	require.Equal(t, []interface{}{plan.ID}, byClass[d]["plansForStandard"])
	require.NotContains(t, byClass, six["A"])
	require.NotContains(t, byClass, six["B"], "no students: nothing to bill")
	require.Contains(t, byClass, w.Class1, "10-A has students and no plan")
	e.must(400, "GET", base+"/fees/unbilled-divisions", w.AccountantTok, nil)

	// Only staff add divisions; ids of another school are not found.
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/fee-plans/"+plan.ID+"/classes", w.AccountantTok,
		map[string]interface{}{"gradeLevels": []int{6}}).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", base+"/fee-plans/"+plan.ID+"/classes", w.PrincipalTok,
		map[string]interface{}{"classIds": []string{other.Class1}}).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", "/v1/schools/"+other.SchoolID+"/fee-plans/"+plan.ID+"/classes", other.PrincipalTok,
		map[string]interface{}{"gradeLevels": []int{10}}).Code)

	var updated model.FeePlan
	e.must(200, "POST", base+"/fee-plans/"+plan.ID+"/classes", w.PrincipalTok, map[string]interface{}{"gradeLevels": []int{6}}).json(&updated)
	require.Contains(t, updated.ClassIDs, d)
	res := e.must(200, "POST", base+"/fee-plans/"+plan.ID+"/generate", w.PrincipalTok, nil).m()
	require.EqualValues(t, 1, res["instalmentsCreated"], "only the newcomer is billed")
	var fees []model.StudentFee
	e.must(200, "GET", base+"/students/"+newcomer+"/fees", w.AccountantTok, nil).json(&fees)
	require.Len(t, fees, 1)

	e.must(200, "GET", base+"/fees/unbilled-divisions?academicYearId="+year, w.PrincipalTok, nil).json(&unbilled)
	for _, u := range unbilled {
		require.NotEqual(t, d, u["classId"])
	}
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ?", "FEE_PLAN_CLASSES_ADDED"))
}

// One call schedules "Class 6 Maths unit test" in every division of class 6
// that teaches Maths; a clash anywhere creates nothing.
func TestExamForAWholeStandard(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("EXS")
	other := e.seedSchool("EXS2")
	base := "/v1/schools/" + w.SchoolID
	six := e.createDivisions(w, "6", sections(3))
	for _, s := range []string{"A", "B"} {
		e.must(201, "POST", base+"/classes/"+six[s]+"/subjects", w.PrincipalTok, map[string]string{"subjectId": w.Maths})
	}
	body := map[string]interface{}{"name": "Class 6 Maths UT1", "gradeLevel": 6, "subjectId": w.Maths,
		"examType": "UNIT_TEST", "examDate": "2026-08-01", "maxMarks": 25}

	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/exams/standard", w.Teacher1Tok, body).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", base+"/exams/standard", w.PrincipalTok, map[string]interface{}{
		"name": "X", "gradeLevel": 6, "subjectId": other.Maths, "examType": "UNIT_TEST", "examDate": "2026-08-01", "maxMarks": 25}).Code)
	e.must(400, "POST", base+"/exams/standard", w.PrincipalTok, map[string]interface{}{
		"name": "X", "gradeLevel": 6, "subjectId": w.Science, "examType": "UNIT_TEST", "examDate": "2026-08-01", "maxMarks": 25})
	e.must(400, "POST", base+"/exams/standard", w.PrincipalTok, map[string]interface{}{
		"name": "X", "gradeLevel": 6, "subjectId": w.Maths, "examType": "ORAL", "examDate": "2026-08-01", "maxMarks": 25})

	var res struct {
		Exams   []model.Exam
		Skipped []struct{ ClassID string }
	}
	e.must(201, "POST", base+"/exams/standard", w.PrincipalTok, body).json(&res)
	require.Len(t, res.Exams, 2)
	require.ElementsMatch(t, []string{six["A"], six["B"]}, []string{res.Exams[0].ClassID, res.Exams[1].ClassID})
	require.Len(t, res.Skipped, 1)
	require.Equal(t, six["C"], res.Skipped[0].ClassID)
	require.EqualValues(t, 2, e.count(&model.AuditLog{}, "action = ?", "EXAM_CREATED_FOR_STANDARD"))

	// 6-C now teaches Maths; the repeat clashes in 6-A and 6-B, so 6-C gets
	// nothing either.
	e.must(201, "POST", base+"/classes/"+six["C"]+"/subjects", w.PrincipalTok, map[string]string{"subjectId": w.Maths})
	e.must(409, "POST", base+"/exams/standard", w.PrincipalTok, body)
	require.EqualValues(t, 0, e.count(&model.Exam{}, "class_id = ?", six["C"]))
	// The other school is untouched.
	require.EqualValues(t, 0, e.count(&model.Exam{}, "school_id = ? AND name = ?", other.SchoolID, "Class 6 Maths UT1"))
}

// "All of class 6" reaches every class-6 division, and nobody else.
func TestAnnouncementToAStandard(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("ANS")
	base := "/v1/schools/" + w.SchoolID
	six := e.createDivisions(w, "6", sections(2))
	sixer := e.addStudent(w, "62", six["B"])
	// Teacher2 teaches Science in 6-A; Teacher1 has nothing in class 6.
	e.must(201, "POST", base+"/classes/"+six["A"]+"/subjects", w.PrincipalTok, map[string]string{"subjectId": w.Science, "teacherId": w.Teacher2})

	e.must(400, "POST", base+"/announcements", w.PrincipalTok, map[string]interface{}{"title": "T", "body": "B", "gradeLevel": 9})
	e.must(400, "POST", base+"/announcements", w.PrincipalTok, map[string]interface{}{"title": "T", "body": "B", "gradeLevel": 6, "classId": six["A"]})
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/announcements", w.Teacher1Tok, map[string]interface{}{"title": "T", "body": "B", "gradeLevel": 6}).Code)

	res := e.must(201, "POST", base+"/announcements", w.PrincipalTok, map[string]interface{}{
		"title": "Class 6 picnic", "body": "Friday", "gradeLevel": 6, "notifyEmail": true}).m()
	require.EqualValues(t, 6, res["gradeLevel"])
	require.EqualValues(t, 2, res["emailsQueued"], "the class-6 student and Teacher2")

	titles := func(tok, query string) []string {
		var rows []model.Announcement
		e.must(200, "GET", base+"/announcements"+query, tok, nil).json(&rows)
		out := []string{}
		for _, a := range rows {
			out = append(out, a.Title)
		}
		return out
	}
	require.Contains(t, titles(e.tokenFor(sixer), ""), "Class 6 picnic")
	require.Contains(t, titles(w.Teacher2Tok, ""), "Class 6 picnic")
	require.Contains(t, titles(w.PrincipalTok, ""), "Class 6 picnic")
	require.Contains(t, titles(w.PrincipalTok, "?classId="+six["A"]), "Class 6 picnic")
	require.NotContains(t, titles(w.PrincipalTok, "?classId="+w.Class1), "Class 6 picnic")
	require.NotContains(t, titles(w.Teacher1Tok, ""), "Class 6 picnic")
	require.NotContains(t, titles(w.Student1Tok, ""), "Class 6 picnic")
	require.NotContains(t, titles(w.Parent1Tok, ""), "Class 6 picnic")

	// A division of class 6 opened later sees it too.
	late := e.createDivisions(w, "6", []map[string]interface{}{{"section": "C"}})["C"]
	require.Contains(t, titles(e.tokenFor(e.addStudent(w, "63", late)), ""), "Class 6 picnic")
}

// Re-dividing: students move between divisions in one all-or-nothing call,
// with new roll numbers; a swap of roll numbers works, a clash moves no one.
func TestBulkMoveBetweenDivisions(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("MOV")
	other := e.seedSchool("MOV2")
	base := "/v1/schools/" + w.SchoolID
	seven := e.createDivisions(w, "7", sections(3))
	a1 := e.addStudent(w, "71", seven["A"]) // roll 71 in 7-A
	b1 := e.addStudent(w, "72", seven["B"]) // roll 72 in 7-B
	stays := e.addStudent(w, "73", seven["B"])

	classOf := func(id string) (string, string) {
		var s model.StudentWithUser
		e.must(200, "GET", base+"/students/"+id, w.PrincipalTok, nil).json(&s)
		return *s.ClassID, s.RollNumber
	}
	move := func(moves ...map[string]string) map[string]interface{} { return map[string]interface{}{"moves": moves} }

	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/students/moves", w.Teacher1Tok,
		move(map[string]string{"studentId": a1, "toClassId": seven["B"]})).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", base+"/students/moves", w.PrincipalTok,
		move(map[string]string{"studentId": other.Student1, "toClassId": seven["B"]})).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", base+"/students/moves", w.PrincipalTok,
		move(map[string]string{"studentId": a1, "toClassId": other.Class1})).Code)
	e.must(400, "POST", base+"/students/moves", w.PrincipalTok, move())
	e.must(400, "POST", base+"/students/moves", w.PrincipalTok, move(
		map[string]string{"studentId": a1, "toClassId": seven["B"]}, map[string]string{"studentId": a1, "toClassId": seven["B"]}))
	e.must(400, "POST", base+"/students/moves", w.PrincipalTok, move(map[string]string{"studentId": a1, "toClassId": seven["A"]}))

	// Roll 73 is held in 7-B by a student who stays: nobody moves.
	e.must(409, "POST", base+"/students/moves", w.PrincipalTok, move(
		map[string]string{"studentId": b1, "toClassId": seven["A"], "rollNumber": "1"},
		map[string]string{"studentId": a1, "toClassId": seven["B"], "rollNumber": "73"}))
	c, _ := classOf(b1)
	require.Equal(t, seven["B"], c, "all or nothing")
	// The same roll number twice in one target.
	e.must(409, "POST", base+"/students/moves", w.PrincipalTok, move(
		map[string]string{"studentId": a1, "toClassId": seven["C"], "rollNumber": "9"},
		map[string]string{"studentId": b1, "toClassId": seven["C"], "rollNumber": "9"}))
	// Another standard is never a move (7-A to 10-A, 10-A to 7-B), in
	// one move or mixed with a good one; nor through the student record.
	r := e.req("POST", base+"/students/moves", w.PrincipalTok, move(map[string]string{"studentId": a1, "toClassId": w.Class1}))
	require.Equal(t, 400, r.Code)
	require.Contains(t, r.Body.String(), "same standard")
	e.must(400, "POST", base+"/students/moves", w.PrincipalTok, move(map[string]string{"studentId": w.Student1, "toClassId": seven["B"]}))
	e.must(400, "POST", base+"/students/moves", w.PrincipalTok, move(
		map[string]string{"studentId": b1, "toClassId": seven["C"]}, map[string]string{"studentId": a1, "toClassId": w.Class1}))
	c, _ = classOf(b1)
	require.Equal(t, seven["B"], c, "all or nothing")
	e.must(400, "PUT", base+"/students/"+a1, w.PrincipalTok, map[string]string{"classId": w.Class1})
	e.must(200, "PUT", base+"/students/"+a1, w.PrincipalTok, map[string]string{"classId": seven["C"]})
	e.must(200, "PUT", base+"/students/"+a1, w.PrincipalTok, map[string]string{"classId": seven["A"]})
	c, _ = classOf(a1)
	require.Equal(t, seven["A"], c)

	// A swap: a1 takes b1's roll number 72 in 7-B while b1 leaves it.
	res := e.must(200, "POST", base+"/students/moves", w.PrincipalTok, move(
		map[string]string{"studentId": a1, "toClassId": seven["B"], "rollNumber": "72"},
		map[string]string{"studentId": b1, "toClassId": seven["A"], "rollNumber": "71"})).m()
	require.EqualValues(t, 2, res["moved"])
	c, roll := classOf(a1)
	require.Equal(t, seven["B"], c)
	require.Equal(t, "72", roll)
	c, roll = classOf(b1)
	require.Equal(t, seven["A"], c)
	require.Equal(t, "71", roll)
	_, roll = classOf(stays)
	require.Equal(t, "73", roll)
	require.EqualValues(t, 2, e.count(&model.AuditLog{}, "action = ?", "STUDENT_MOVED"))
	require.EqualValues(t, 2, e.count(&model.ClassPromotion{}, "school_id = ?", w.SchoolID), "each move is in the history")
}
