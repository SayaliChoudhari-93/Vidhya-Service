package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// editFixture seeds two schools (A is used, B supplies foreign IDs) and one
// of every editable record in each.
type editFixture struct {
	e                    *testEnv
	a, b                 *world
	baseA, baseB         string
	yearA, yearB         string
	termA, termB         string
	holidayA, holidayB   string
	homeworkA, homeworkB string // homework in Class1 (taught by Teacher1)
	homeworkA2           string // homework in Class2 (not taught by Teacher1)
	annA, annB           string
	resultA, resultB     string // Student1's result in Exam1
	spareFeeA, spareFeeB string // fee items not assigned to any student
	examA2               string // exam in Class2 (not taught by Teacher1)
	resultA2             string
}

func newEditFixture(t *testing.T) *editFixture {
	t.Helper()
	e := newTestEnv(t, nil)
	f := &editFixture{e: e, a: e.seedSchool("EDA"), b: e.seedSchool("EDB")}
	f.baseA, f.baseB = "/v1/schools/"+f.a.SchoolID, "/v1/schools/"+f.b.SchoolID
	id := func(r resp) string { return r.m()["id"].(string) }

	for _, side := range []struct {
		w                                         *world
		base                                      string
		year, term, holiday, hw, ann, result, fee *string
	}{
		{f.a, f.baseA, &f.yearA, &f.termA, &f.holidayA, &f.homeworkA, &f.annA, &f.resultA, &f.spareFeeA},
		{f.b, f.baseB, &f.yearB, &f.termB, &f.holidayB, &f.homeworkB, &f.annB, &f.resultB, &f.spareFeeB},
	} {
		P := side.w.PrincipalTok
		*side.year = id(e.must(201, "POST", side.base+"/academic-years", P,
			map[string]interface{}{"name": "2027-28", "startDate": "2027-04-01", "endDate": "2028-03-31"}))
		*side.term = id(e.must(201, "POST", side.base+"/academic-years/"+*side.year+"/terms", P,
			map[string]string{"name": "Term 1", "startDate": "2027-04-01", "endDate": "2027-09-30"}))
		*side.holiday = id(e.must(201, "POST", side.base+"/holidays", P, map[string]string{"date": "2027-08-15", "name": "Independence Day"}))
		*side.hw = id(e.must(201, "POST", side.base+"/homework", P, map[string]string{
			"classId": side.w.Class1, "subjectId": side.w.Maths, "title": "Chapter 1", "dueDate": "2027-07-20"}))
		*side.ann = id(e.must(201, "POST", side.base+"/announcements", P, map[string]string{"title": "PTM", "body": "Saturday 10am"}))
		*side.result = id(e.must(201, "POST", side.base+"/exams/"+side.w.Exam1+"/results", P,
			map[string]interface{}{"studentId": side.w.Student1, "marksObtained": 40}))
		*side.fee = id(e.must(201, "POST", side.base+"/fee-items", P, map[string]interface{}{"name": "Transport", "amount": 3000}))
	}
	P := f.a.PrincipalTok
	f.homeworkA2 = id(e.must(201, "POST", f.baseA+"/homework", P, map[string]string{
		"classId": f.a.Class2, "subjectId": f.a.Science, "title": "Lab", "dueDate": "2027-07-21"}))
	f.examA2 = id(e.must(201, "POST", f.baseA+"/exams", P, map[string]interface{}{
		"name": "Sci 1", "classId": f.a.Class2, "subjectId": f.a.Science, "examType": "UNIT_TEST", "examDate": "2026-07-11", "maxMarks": 50}))
	f.resultA2 = id(e.must(201, "POST", f.baseA+"/exams/"+f.examA2+"/results", P,
		map[string]interface{}{"studentId": f.a.Student2, "marksObtained": 30}))
	return f
}

func (f *editFixture) audited(t *testing.T, action, entityID string) {
	t.Helper()
	require.Positive(t, f.e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", action, entityID), "%s is audited", action)
}

// Every new edit/delete route, in school A, with B's ID substituted: a
// principal of A gets 404 and B's record is untouched.
func TestEditEndpointsRejectForeignIDs(t *testing.T) {
	f := newEditFixture(t)
	e, a, b, P := f.e, f.a, f.b, f.a.PrincipalTok
	cases := []struct {
		method, path string
		body         interface{}
	}{
		{"PUT", f.baseA + "/teachers/" + b.Teacher1, map[string]string{"firstName": "X"}},
		{"PUT", f.baseA + "/exams/" + b.Exam1, map[string]string{"name": "X"}},
		{"PUT", f.baseA + "/exams/" + b.Exam1 + "/results/" + f.resultB, map[string]float64{"marksObtained": 1}},
		{"PUT", f.baseA + "/exams/" + a.Exam1 + "/results/" + f.resultB, map[string]float64{"marksObtained": 1}},
		{"DELETE", f.baseA + "/exams/" + b.Exam1 + "/results/" + f.resultB, nil},
		{"DELETE", f.baseA + "/exams/" + a.Exam1 + "/results/" + f.resultB, nil},
		{"DELETE", f.baseA + "/parents/" + b.Parent1 + "/children/" + b.Student1, nil},
		{"DELETE", f.baseA + "/parents/" + a.Parent1 + "/children/" + b.Student1, nil},
		{"PUT", f.baseA + "/academic-years/" + f.yearB + "/terms/" + f.termB, map[string]string{"name": "X"}},
		{"PUT", f.baseA + "/academic-years/" + f.yearA + "/terms/" + f.termB, map[string]string{"name": "X"}},
		{"DELETE", f.baseA + "/academic-years/" + f.yearB + "/terms/" + f.termB, nil},
		{"DELETE", f.baseA + "/academic-years/" + f.yearA + "/terms/" + f.termB, nil},
		{"PUT", f.baseA + "/holidays/" + f.holidayB, map[string]string{"name": "X"}},
		{"DELETE", f.baseA + "/holidays/" + f.holidayB, nil},
		{"PUT", f.baseA + "/homework/" + f.homeworkB, map[string]string{"title": "X"}},
		{"DELETE", f.baseA + "/homework/" + f.homeworkB, nil},
		{"PUT", f.baseA + "/announcements/" + f.annB, map[string]string{"title": "X"}},
		{"DELETE", f.baseA + "/announcements/" + f.annB, nil},
		{"PUT", f.baseA + "/fee-items/" + f.spareFeeB, map[string]float64{"amount": 1}},
		{"DELETE", f.baseA + "/fee-items/" + f.spareFeeB, nil},
		// Foreign IDs inside the body are refused too.
		{"PUT", f.baseA + "/homework/" + f.homeworkA, map[string]string{"subjectId": b.Maths}},
		{"PUT", f.baseA + "/holidays/" + f.holidayA, map[string]string{"academicYearId": f.yearB}},
	}
	for _, c := range cases {
		r := e.req(c.method, c.path, P, c.body)
		require.Equal(t, http.StatusNotFound, r.Code, "%s %s: %s", c.method, c.path, r.Body.String())
	}
	// Nothing in school B changed.
	B := b.PrincipalTok
	require.Equal(t, "Tea", e.must(200, "GET", f.baseB+"/teachers/"+b.Teacher1, B, nil).m()["firstName"])
	require.Equal(t, "Unit 1", e.must(200, "GET", f.baseB+"/exams/"+b.Exam1, B, nil).m()["name"])
	require.Len(t, listOf(t, e.must(200, "GET", f.baseB+"/exams/"+b.Exam1+"/results", B, nil)), 1)
	require.Len(t, listOf(t, e.must(200, "GET", f.baseB+"/parents/"+b.Parent1+"/children", B, nil)), 1)
	require.Equal(t, int64(1), e.count(&model.Term{}, "id = ? AND name = ?", f.termB, "Term 1"))
	require.Equal(t, int64(1), e.count(&model.Holiday{}, "id = ? AND name = ?", f.holidayB, "Independence Day"))
	require.Equal(t, int64(1), e.count(&model.Homework{}, "id = ? AND title = ?", f.homeworkB, "Chapter 1"))
	require.Equal(t, int64(1), e.count(&model.Announcement{}, "id = ? AND title = ?", f.annB, "PTM"))
	require.Equal(t, int64(1), e.count(&model.FeeItem{}, "id = ? AND amount = ?", f.spareFeeB, 3000))

	// Other roles of school A cannot even reach school B's path.
	for _, tok := range []string{a.PrincipalTok, a.Teacher1Tok} {
		require.Equal(t, http.StatusForbidden, e.req("DELETE", f.baseB+"/homework/"+f.homeworkB, tok, nil).Code)
		require.Equal(t, http.StatusForbidden, e.req("PUT", f.baseB+"/exams/"+b.Exam1, tok, map[string]string{"name": "X"}).Code)
	}
}

// Students and parents can use none of the new routes; teachers only the
// exam/result/homework ones, and only for classes they teach.
func TestEditEndpointsRoles(t *testing.T) {
	f := newEditFixture(t)
	e, a := f.e, f.a
	staffOnly := []struct {
		method, path string
		body         interface{}
	}{
		{"PUT", f.baseA + "/teachers/" + a.Teacher2, map[string]string{"firstName": "X"}},
		{"DELETE", f.baseA + "/parents/" + a.Parent1 + "/children/" + a.Student1, nil},
		{"PUT", f.baseA + "/academic-years/" + f.yearA + "/terms/" + f.termA, map[string]string{"name": "X"}},
		{"DELETE", f.baseA + "/academic-years/" + f.yearA + "/terms/" + f.termA, nil},
		{"PUT", f.baseA + "/holidays/" + f.holidayA, map[string]string{"name": "X"}},
		{"DELETE", f.baseA + "/holidays/" + f.holidayA, nil},
		{"PUT", f.baseA + "/announcements/" + f.annA, map[string]string{"title": "X"}},
		{"DELETE", f.baseA + "/announcements/" + f.annA, nil},
		{"PUT", f.baseA + "/fee-items/" + f.spareFeeA, map[string]float64{"amount": 1}},
		{"DELETE", f.baseA + "/fee-items/" + f.spareFeeA, nil},
	}
	teacherAllowed := []struct {
		method, path string
		body         interface{}
	}{
		{"PUT", f.baseA + "/exams/" + a.Exam1, map[string]string{"name": "Unit 1 (revised)"}},
		{"PUT", f.baseA + "/exams/" + a.Exam1 + "/results/" + f.resultA, map[string]float64{"marksObtained": 45}},
		{"PUT", f.baseA + "/homework/" + f.homeworkA, map[string]string{"title": "Chapter 1 and 2"}},
	}
	notTaught := []struct {
		method, path string
		body         interface{}
	}{
		{"PUT", f.baseA + "/exams/" + f.examA2, map[string]string{"name": "X"}},
		{"PUT", f.baseA + "/exams/" + f.examA2 + "/results/" + f.resultA2, map[string]float64{"marksObtained": 1}},
		{"DELETE", f.baseA + "/exams/" + f.examA2 + "/results/" + f.resultA2, nil},
		{"PUT", f.baseA + "/homework/" + f.homeworkA2, map[string]string{"title": "X"}},
		{"DELETE", f.baseA + "/homework/" + f.homeworkA2, nil},
	}

	for _, tok := range []string{a.Student1Tok, a.Parent1Tok} {
		for _, list := range [][]struct {
			method, path string
			body         interface{}
		}{staffOnly, teacherAllowed, notTaught} {
			for _, c := range list {
				require.Equal(t, http.StatusForbidden, e.req(c.method, c.path, tok, c.body).Code, "%s %s", c.method, c.path)
			}
		}
	}
	for _, c := range staffOnly {
		require.Equal(t, http.StatusForbidden, e.req(c.method, c.path, a.Teacher1Tok, c.body).Code, "teacher: %s %s", c.method, c.path)
	}
	for _, c := range notTaught {
		require.Equal(t, http.StatusForbidden, e.req(c.method, c.path, a.Teacher1Tok, c.body).Code, "class not taught: %s %s", c.method, c.path)
	}
	for _, c := range teacherAllowed {
		e.must(200, c.method, c.path, a.Teacher1Tok, c.body)
	}
	// Teacher1 may delete homework and results in their own class.
	e.must(204, "DELETE", f.baseA+"/homework/"+f.homeworkA, a.Teacher1Tok, nil)
	e.must(204, "DELETE", f.baseA+"/exams/"+a.Exam1+"/results/"+f.resultA, a.Teacher1Tok, nil)
	// Nothing was changed by the refused calls.
	require.Equal(t, int64(1), e.count(&model.Homework{}, "id = ?", f.homeworkA2))
	require.Equal(t, int64(1), e.count(&model.ExamResult{}, "id = ? AND marks_obtained = ?", f.resultA2, 30))
	require.Equal(t, int64(1), e.count(&model.Term{}, "id = ?", f.termA))
	// Unauthenticated calls are refused.
	require.Equal(t, http.StatusUnauthorized, e.req("DELETE", f.baseA+"/holidays/"+f.holidayA, "", nil).Code)
}

func TestUpdateAndDeleteTeacher(t *testing.T) {
	f := newEditFixture(t)
	e, a, P := f.e, f.a, f.a.PrincipalTok
	path := f.baseA + "/teachers/" + a.Teacher1
	r := e.must(200, "PUT", path, P, map[string]string{"firstName": "Anita", "phone": "+91 98100 00001", "employeeNumber": "E100"})
	require.Equal(t, "Anita", r.m()["firstName"])
	require.Equal(t, "One", r.m()["lastName"], "omitted fields keep their value")
	require.Equal(t, "+919810000001", r.m()["phone"])
	require.Equal(t, "E100", r.m()["employeeNumber"])
	require.Equal(t, "t1@eda.test", r.m()["email"], "email cannot be changed here")
	f.audited(t, "TEACHER_UPDATED", a.Teacher1)

	require.Equal(t, 409, e.req("PUT", path, P, map[string]string{"employeeNumber": "E2"}).Code, "employee number in use")
	e.must(200, "PUT", path, P, map[string]string{"employeeNumber": "E100"}) // own number is fine
	require.Equal(t, 400, e.req("PUT", path, P, map[string]string{"phone": "call me"}).Code)
	require.Equal(t, 400, e.req("PUT", path, P, map[string]string{"firstName": "  "}).Code)
	require.Equal(t, 404, e.req("PUT", f.baseA+"/teachers/"+a.Student1, P, map[string]string{"firstName": "X"}).Code, "not a teacher")
	require.Equal(t, 404, e.req("PUT", f.baseA+"/teachers/no-such-id", P, map[string]string{"firstName": "X"}).Code)
}

func TestUpdateExamAndResults(t *testing.T) {
	f := newEditFixture(t)
	e, a, P := f.e, f.a, f.a.PrincipalTok
	exam := f.baseA + "/exams/" + a.Exam1
	result := exam + "/results/" + f.resultA

	r := e.must(200, "PUT", exam, P, map[string]interface{}{"name": "Unit Test 1", "examDate": "2026-07-12"})
	require.Equal(t, "Unit Test 1", r.m()["name"])
	require.Equal(t, 50.0, r.m()["maxMarks"])
	f.audited(t, "EXAM_UPDATED", a.Exam1)

	// 40/50 = 80% is "A"; raising maxMarks to 100 re-grades the result (40% = "D").
	e.must(200, "PUT", exam, P, map[string]float64{"maxMarks": 100})
	res := listOf(t, e.must(200, "GET", exam+"/results", P, nil))
	require.Equal(t, "D", res[0]["grade"])
	// maxMarks cannot drop below marks already recorded.
	require.Equal(t, 409, e.req("PUT", exam, P, map[string]float64{"maxMarks": 30}).Code)
	require.Equal(t, 400, e.req("PUT", exam, P, map[string]float64{"maxMarks": 0}).Code)
	require.Equal(t, 400, e.req("PUT", exam, P, map[string]string{"examType": "ORAL"}).Code)
	require.Equal(t, 400, e.req("PUT", exam, P, map[string]string{"examDate": "12/07/2026"}).Code)
	// Moving onto another exam's slot (same class, subject, type, date) conflicts.
	e.must(201, "POST", f.baseA+"/exams", P, map[string]interface{}{
		"name": "Unit 2", "classId": a.Class1, "subjectId": a.Maths, "examType": "UNIT_TEST", "examDate": "2026-08-10", "maxMarks": 50})
	require.Equal(t, 409, e.req("PUT", exam, P, map[string]string{"examDate": "2026-08-10"}).Code)

	// Correct a result: marks re-graded, evaluator recorded, audited.
	r = e.must(200, "PUT", result, a.Teacher1Tok, map[string]interface{}{"marksObtained": 95, "remarks": "Rechecked"})
	require.Equal(t, 95.0, r.m()["marksObtained"])
	require.Equal(t, "A+", r.m()["grade"])
	require.Equal(t, "Rechecked", r.m()["remarks"])
	require.Equal(t, a.Teacher1, r.m()["evaluatedBy"])
	f.audited(t, "EXAM_RESULT_UPDATED", f.resultA)
	require.Equal(t, 400, e.req("PUT", result, P, map[string]float64{"marksObtained": 101}).Code)
	require.Equal(t, 400, e.req("PUT", result, P, map[string]float64{"marksObtained": -1}).Code)
	// A result must belong to the exam in the path.
	require.Equal(t, 404, e.req("PUT", f.baseA+"/exams/"+f.examA2+"/results/"+f.resultA, P, map[string]float64{"marksObtained": 1}).Code)

	e.must(204, "DELETE", result, P, nil)
	f.audited(t, "EXAM_RESULT_DELETED", f.resultA)
	require.Equal(t, 404, e.req("DELETE", result, P, nil).Code)
	require.Empty(t, listOf(t, e.must(200, "GET", exam+"/results", P, nil)))
}

func TestUnlinkParentChild(t *testing.T) {
	f := newEditFixture(t)
	e, a, P := f.e, f.a, f.a.PrincipalTok
	link := f.baseA + "/parents/" + a.Parent1 + "/children/" + a.Student1

	e.must(200, "GET", f.baseA+"/students/"+a.Student1, a.Parent1Tok, nil)
	e.must(204, "DELETE", link, P, nil)
	f.audited(t, "PARENT_UNLINKED", a.Student1)
	var entry model.AuditLog
	require.NoError(t, e.a.DB.Where("action = ?", "PARENT_UNLINKED").First(&entry).Error)
	require.Contains(t, entry.BeforeJSON, a.Parent1, "the audit entry names the parent")
	require.Empty(t, listOf(t, e.must(200, "GET", f.baseA+"/parents/"+a.Parent1+"/children", P, nil)))
	// The parent loses access to the child's records at once.
	require.Equal(t, 403, e.req("GET", f.baseA+"/students/"+a.Student1, a.Parent1Tok, nil).Code)
	require.Equal(t, 403, e.req("GET", f.baseA+"/students/"+a.Student1+"/marksheet", a.Parent1Tok, nil).Code)
	require.Equal(t, 404, e.req("DELETE", link, P, nil).Code, "already unlinked")
	// Linking again works.
	e.must(201, "POST", link, P, nil)
	e.must(200, "GET", f.baseA+"/students/"+a.Student1, a.Parent1Tok, nil)
}

func TestUpdateAndDeleteTermsAndHolidays(t *testing.T) {
	f := newEditFixture(t)
	e, P := f.e, f.a.PrincipalTok
	term := f.baseA + "/academic-years/" + f.yearA + "/terms/" + f.termA

	r := e.must(200, "PUT", term, P, map[string]string{"name": "Term I", "endDate": "2027-10-15"})
	require.Equal(t, "Term I", r.m()["name"])
	require.Contains(t, r.m()["endDate"], "2027-10-15")
	require.Contains(t, r.m()["startDate"], "2027-04-01", "omitted fields keep their value")
	e.must(201, "POST", f.baseA+"/academic-years/"+f.yearA+"/terms", P,
		map[string]string{"name": "Term II", "startDate": "2027-10-16", "endDate": "2028-03-31"})
	require.Equal(t, 409, e.req("PUT", term, P, map[string]string{"name": "Term II"}).Code)
	require.Equal(t, 400, e.req("PUT", term, P, map[string]string{"endDate": "2027-01-01"}).Code, "end before start")
	require.Equal(t, 400, e.req("PUT", term, P, map[string]string{"startDate": "first of april"}).Code)
	require.Equal(t, 400, e.req("PUT", term, P, map[string]string{"name": ""}).Code)
	e.must(204, "DELETE", term, P, nil)
	f.audited(t, "TERM_DELETED", f.termA)
	require.Equal(t, 404, e.req("DELETE", term, P, nil).Code)

	holiday := f.baseA + "/holidays/" + f.holidayA
	r = e.must(200, "PUT", holiday, P, map[string]string{"name": "Diwali", "date": "2027-10-29", "academicYearId": f.yearA})
	require.Equal(t, "Diwali", r.m()["name"])
	require.Equal(t, f.yearA, r.m()["academicYearId"])
	e.must(201, "POST", f.baseA+"/holidays", P, map[string]string{"date": "2027-01-26", "name": "Republic Day"})
	require.Equal(t, 409, e.req("PUT", holiday, P, map[string]string{"date": "2027-01-26"}).Code, "one holiday per date")
	e.must(200, "PUT", holiday, P, map[string]string{"date": "2027-10-29"}) // its own date is fine
	require.Equal(t, 400, e.req("PUT", holiday, P, map[string]string{"date": "29-10-2027"}).Code)
	e.must(204, "DELETE", holiday, P, nil)
	f.audited(t, "HOLIDAY_DELETED", f.holidayA)
	require.Equal(t, 404, e.req("PUT", holiday, P, map[string]string{"name": "X"}).Code)
}

func TestUpdateAndDeleteHomeworkAndAnnouncements(t *testing.T) {
	f := newEditFixture(t)
	e, a, P := f.e, f.a, f.a.PrincipalTok
	hw := f.baseA + "/homework/" + f.homeworkA

	r := e.must(200, "PUT", hw, P, map[string]string{"title": "Exercise 1.2", "description": "Q1-Q10", "dueDate": "2027-07-25", "subjectId": a.Science})
	require.Equal(t, "Exercise 1.2", r.m()["title"])
	require.Equal(t, a.Science, r.m()["subjectId"])
	require.Equal(t, a.Class1, r.m()["classId"], "the class does not change")
	require.Equal(t, 400, e.req("PUT", hw, P, map[string]string{"dueDate": "tomorrow"}).Code)
	require.Equal(t, 400, e.req("PUT", hw, P, map[string]string{"title": " "}).Code)
	// Students of the class see the change.
	list := listOf(t, e.must(200, "GET", f.baseA+"/classes/"+a.Class1+"/homework", a.Student1Tok, nil))
	require.Equal(t, "Exercise 1.2", list[0]["title"])
	e.must(204, "DELETE", hw, P, nil)
	f.audited(t, "HOMEWORK_DELETED", f.homeworkA)
	require.Equal(t, 404, e.req("DELETE", hw, P, nil).Code)

	ann := f.baseA + "/announcements/" + f.annA
	before := e.count(&model.NotificationOutbox{})
	r = e.must(200, "PUT", ann, P, map[string]string{"body": "Saturday 11am (time changed)"})
	require.Equal(t, "PTM", r.m()["title"])
	require.Equal(t, "Saturday 11am (time changed)", r.m()["body"])
	require.Equal(t, before, e.count(&model.NotificationOutbox{}), "editing does not email everyone again")
	f.audited(t, "ANNOUNCEMENT_UPDATED", f.annA)
	require.Equal(t, 400, e.req("PUT", ann, P, map[string]string{"title": ""}).Code)
	long := make([]byte, 201)
	for i := range long {
		long[i] = 'x'
	}
	require.Equal(t, 400, e.req("PUT", ann, P, map[string]string{"title": string(long)}).Code)
	e.must(204, "DELETE", ann, P, nil)
	f.audited(t, "ANNOUNCEMENT_DELETED", f.annA)
	require.Empty(t, listOf(t, e.must(200, "GET", f.baseA+"/announcements", a.Student1Tok, nil)))
}

func TestUpdateAndDeleteFeeItems(t *testing.T) {
	f := newEditFixture(t)
	e, a, P := f.e, f.a, f.a.PrincipalTok
	spare := f.baseA + "/fee-items/" + f.spareFeeA

	r := e.must(200, "PUT", spare, P, map[string]interface{}{"name": "Bus", "amount": 3500})
	require.Equal(t, "Bus", r.m()["name"])
	require.Equal(t, 3500.0, r.m()["amount"])
	f.audited(t, "FEE_ITEM_UPDATED", f.spareFeeA)
	require.Equal(t, 409, e.req("PUT", spare, P, map[string]string{"name": "Tuition"}).Code, "name in use")
	require.Equal(t, 400, e.req("PUT", spare, P, map[string]float64{"amount": 0}).Code)
	require.Equal(t, 400, e.req("PUT", spare, P, map[string]float64{"amount": -5}).Code)

	// Changing the amount of an assigned item leaves students' fees alone.
	assigned := f.baseA + "/fee-items/" + a.FeeItem
	e.must(200, "PUT", assigned, P, map[string]float64{"amount": 15000})
	require.Equal(t, int64(1), e.count(&model.StudentFee{}, "id = ? AND amount_due = ?", a.StudentFee, 12000))
	// An assigned item cannot be deleted (it would delete payment records).
	r = e.req("DELETE", assigned, P, nil)
	require.Equal(t, 409, r.Code)
	require.Contains(t, r.Body.String(), "assigned to 1 student")
	require.Equal(t, int64(1), e.count(&model.FeeItem{}, "id = ?", a.FeeItem))

	e.must(204, "DELETE", spare, P, nil)
	f.audited(t, "FEE_ITEM_DELETED", f.spareFeeA)
	require.Equal(t, 404, e.req("DELETE", spare, P, nil).Code)
}

// The platform admin can use every new endpoint in any school.
func TestAdminCanEditAnySchool(t *testing.T) {
	f := newEditFixture(t)
	e, b := f.e, f.b
	e.must(200, "PUT", f.baseB+"/teachers/"+b.Teacher1, e.admin, map[string]string{"lastName": "Sharma"})
	e.must(200, "PUT", f.baseB+"/exams/"+b.Exam1, e.admin, map[string]string{"name": "Unit A"})
	e.must(200, "PUT", f.baseB+"/exams/"+b.Exam1+"/results/"+f.resultB, e.admin, map[string]float64{"marksObtained": 41})
	e.must(200, "PUT", f.baseB+"/academic-years/"+f.yearB+"/terms/"+f.termB, e.admin, map[string]string{"name": "T1"})
	e.must(200, "PUT", f.baseB+"/holidays/"+f.holidayB, e.admin, map[string]string{"name": "I-Day"})
	e.must(200, "PUT", f.baseB+"/homework/"+f.homeworkB, e.admin, map[string]string{"title": "Ch 1"})
	e.must(200, "PUT", f.baseB+"/announcements/"+f.annB, e.admin, map[string]string{"title": "PTM!"})
	e.must(200, "PUT", f.baseB+"/fee-items/"+f.spareFeeB, e.admin, map[string]float64{"amount": 10})
	e.must(204, "DELETE", f.baseB+"/fee-items/"+f.spareFeeB, e.admin, nil)
	e.must(204, "DELETE", f.baseB+"/announcements/"+f.annB, e.admin, nil)
	e.must(204, "DELETE", f.baseB+"/homework/"+f.homeworkB, e.admin, nil)
	e.must(204, "DELETE", f.baseB+"/holidays/"+f.holidayB, e.admin, nil)
	e.must(204, "DELETE", f.baseB+"/academic-years/"+f.yearB+"/terms/"+f.termB, e.admin, nil)
	e.must(204, "DELETE", f.baseB+"/exams/"+b.Exam1+"/results/"+f.resultB, e.admin, nil)
	e.must(204, "DELETE", f.baseB+"/parents/"+b.Parent1+"/children/"+b.Student1, e.admin, nil)
}
