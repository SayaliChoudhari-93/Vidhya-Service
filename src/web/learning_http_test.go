package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// fakeMP4 is enough bytes to pass the content check (an ISO "ftyp" box).
func fakeMP4(n int) string {
	b := make([]byte, n)
	copy(b, []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'})
	return string(b)
}

const fakePDF = "%PDF-1.4\n% a tiny syllabus\n"

// learningWorld adds a Class 7 division (class teacher Teacher2) with one
// student to the usual school, whose two divisions are Class 10.
type learningWorld struct {
	world
	Class7, Student7, Student7Tok string
}

func (e *testEnv) seedLearning(code string) learningWorld {
	w := e.seedSchool(code)
	base := "/v1/schools/" + w.SchoolID
	lc := strings.ToLower(code)
	c7 := e.must(201, "POST", base+"/classes", w.PrincipalTok, map[string]interface{}{
		"name": "7", "section": "A", "academicYear": "2026-27", "classTeacherId": w.Teacher2}).m()["id"].(string)
	var s struct {
		UserID string `json:"userId"`
	}
	e.must(201, "POST", base+"/students", w.PrincipalTok, map[string]interface{}{
		"firstName": "Seven", "lastName": "Stu" + nm(code), "email": "s7@" + lc + ".test", "phone": nextPhone(),
		"password": testPass, "admissionNumber": "ADM-7", "rollNumber": "7", "classId": c7}).json(&s)
	return learningWorld{world: *w, Class7: c7, Student7: s.UserID, Student7Tok: e.tokenFor(s.UserID)}
}

func ids(rows []map[string]interface{}) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r["id"].(string))
	}
	return out
}

// The syllabus of each standard: the principal writes; every teacher reads
// every standard; a student reads only their own; a parent only their
// children's; nobody reads another school's.
func TestLearning_SyllabusPerStandard(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedLearning("LSY")
	other := e.seedSchool("LSY2")
	base := "/v1/schools/" + w.SchoolID
	mk := func(grade int, title string) string {
		return e.must(201, "POST", base+"/syllabi", w.PrincipalTok, map[string]interface{}{
			"gradeLevel": grade, "academicYear": "2026-27", "title": title, "subjectId": w.Maths,
			"content": "Unit 1: Number systems\nUnit 2: Algebra"}).m()["id"].(string)
	}
	s10 := mk(10, "Class 10 Mathematics (NCERT)")
	s7 := mk(7, "Class 7 Mathematics (NCERT)")

	// Writing: the principal only.
	for _, tok := range []string{w.Teacher1Tok, w.Student1Tok, w.Parent1Tok, w.AccountantTok, e.admin} {
		require.True(t, forbiddenByRole(e.req("POST", base+"/syllabi", tok, map[string]interface{}{"gradeLevel": 10, "academicYear": "2026-27", "title": "Nope"})))
	}
	e.must(400, "POST", base+"/syllabi", w.PrincipalTok, map[string]interface{}{"gradeLevel": 0, "academicYear": "2026-27", "title": "Zero"})
	e.must(400, "POST", base+"/syllabi", w.PrincipalTok, map[string]interface{}{"gradeLevel": 5, "academicYear": "2026-27", "title": "Other school's subject", "subjectId": other.Maths})

	// Reading.
	all := []string{s10, s7}
	require.ElementsMatch(t, all, ids(e.must(200, "GET", base+"/syllabi", w.PrincipalTok, nil).list()))
	require.ElementsMatch(t, all, ids(e.must(200, "GET", base+"/syllabi", w.Teacher1Tok, nil).list()), "any teacher reads every standard")
	require.ElementsMatch(t, all, ids(e.must(200, "GET", base+"/syllabi", e.admin, nil).list()))
	require.ElementsMatch(t, []string{s10}, ids(e.must(200, "GET", base+"/syllabi", w.Student1Tok, nil).list()), "a Class 10 student reads Class 10 only")
	require.ElementsMatch(t, []string{s7}, ids(e.must(200, "GET", base+"/syllabi", w.Student7Tok, nil).list()))
	require.ElementsMatch(t, []string{s10}, ids(e.must(200, "GET", base+"/syllabi", w.Parent1Tok, nil).list()), "a parent reads their child's standard")
	require.Empty(t, e.must(200, "GET", base+"/syllabi?gradeLevel=7", w.Student1Tok, nil).list())
	require.True(t, forbiddenByRole(e.req("GET", base+"/syllabi", w.AccountantTok, nil)))
	e.must(200, "GET", base+"/syllabi/"+s7, w.Teacher1Tok, nil)
	e.must(404, "GET", base+"/syllabi/"+s7, w.Student1Tok, nil)
	e.must(404, "GET", base+"/syllabi/"+s7, w.Parent1Tok, nil)
	require.Contains(t, []int{403, 404}, e.req("GET", base+"/syllabi/"+s10, other.PrincipalTok, nil).Code)
	require.Contains(t, []int{403, 404}, e.req("GET", "/v1/schools/"+other.SchoolID+"/syllabi/"+s10, other.PrincipalTok, nil).Code)
	require.Empty(t, e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/syllabi", other.Teacher1Tok, nil).list())

	// The PDF: checked by content, capped, readable as the syllabus is.
	e.must(415, "PUT", base+"/syllabi/"+s10+"/file", w.PrincipalTok, "<html>not a pdf</html>")
	up := e.req("PUT", base+"/syllabi/"+s10+"/file", w.PrincipalTok, fakePDF, "Content-Type", "application/pdf", "X-File-Name", `../../evil"name.pdf`)
	require.Equal(t, 200, up.Code, up.Body.String())
	require.Equal(t, true, up.m()["hasFile"])
	require.Equal(t, "evilname.pdf", up.m()["fileName"])
	got := e.must(200, "GET", base+"/syllabi/"+s10+"/file", w.Student1Tok, nil)
	require.Equal(t, "application/pdf", got.Header().Get("Content-Type"))
	require.Equal(t, fakePDF, got.Body.String())
	e.must(404, "GET", base+"/syllabi/"+s10+"/file", w.Student7Tok, nil)
	require.True(t, forbiddenByRole(e.req("PUT", base+"/syllabi/"+s10+"/file", w.Teacher1Tok, fakePDF)))
	big := e.req("PUT", base+"/syllabi/"+s10+"/file", w.PrincipalTok, "%PDF-"+strings.Repeat("x", 21<<20))
	require.Equal(t, http.StatusRequestEntityTooLarge, big.Code)

	// Edit and delete: the principal.
	e.must(200, "PUT", base+"/syllabi/"+s7, w.PrincipalTok, map[string]interface{}{"title": "Class 7 Maths, revised"})
	require.True(t, forbiddenByRole(e.req("DELETE", base+"/syllabi/"+s7, w.Teacher1Tok, nil)))
	e.must(204, "DELETE", base+"/syllabi/"+s7, w.PrincipalTok, nil)
	e.must(404, "GET", base+"/syllabi/"+s7, w.Teacher1Tok, nil)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", ActionSyllabusDeleted, s7))
}

// course makes a published course with one uploaded video and returns the
// course and video IDs.
func (e *testEnv) course(base, tok string, body map[string]interface{}) (string, string) {
	e.t.Helper()
	cid := e.must(201, "POST", base+"/learning/courses", tok, body).m()["id"].(string)
	vid := e.must(201, "POST", base+"/learning/courses/"+cid+"/videos", tok, map[string]interface{}{"title": "Lesson one", "durationSeconds": 100}).m()["id"].(string)
	r := e.req("PUT", base+"/learning/videos/"+vid+"/file", tok, fakeMP4(4096), "Content-Type", "video/mp4")
	require.Equal(e.t, 200, r.Code, r.Body.String())
	e.must(200, "PUT", base+"/learning/courses/"+cid, tok, map[string]interface{}{"status": "PUBLISHED"})
	return cid, vid
}

func playURL(r resp) string { return strings.TrimPrefix(r.m()["url"].(string), prefix) }

// The three kinds of course, who sees and plays each, premium enrolment
// approved by the class teacher or principal, and signed play links.
func TestLearning_ThreeKindsOfCourse(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedLearning("LCO")
	other := e.seedLearning("LCO2")
	base := "/v1/schools/" + w.SchoolID

	// Kind 1, platform-wide (admin), and kind 1 of this school (principal).
	platform, pvid := e.course("/v1", e.admin, map[string]interface{}{"title": "Fire safety for everyone"})
	general, gvid := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "GENERAL", "title": "First aid basics"})
	// Kind 2: Class 10 syllabus, by the principal; Class 7 by its class teacher.
	syl10, svid := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 10, "title": "Class 10 Science", "subjectId": w.Science})
	syl7, _ := e.course(base, w.Teacher2Tok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 7, "title": "Class 7 Maths"})
	// Kind 3: premium for Class 10, by Teacher1 (class teacher of 10-A).
	prem, prvid := e.course(base, w.Teacher1Tok, map[string]interface{}{"kind": "PREMIUM", "gradeLevel": 10, "title": "Board exam masterclass"})
	draft := e.must(201, "POST", base+"/learning/courses", w.PrincipalTok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 10, "title": "Not ready yet"}).m()["id"].(string)
	otherCourse, _ := e.course("/v1/schools/"+other.SchoolID, other.PrincipalTok, map[string]interface{}{"kind": "GENERAL", "title": "Other school's course"})

	// Who may make what.
	e.must(403, "POST", base+"/learning/courses", w.Teacher1Tok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 7, "title": "Not my standard"})
	e.must(403, "POST", base+"/learning/courses", w.Teacher1Tok, map[string]interface{}{"kind": "GENERAL", "title": "Whole school"})
	e.must(403, "POST", base+"/learning/courses", w.Teacher2Tok, map[string]interface{}{"kind": "PREMIUM", "gradeLevel": 10, "title": "Teacher2 teaches 10-B but is not its class teacher"})
	for _, tok := range []string{w.Student1Tok, w.Parent1Tok, w.AccountantTok, e.admin} {
		require.True(t, forbiddenByRole(e.req("POST", base+"/learning/courses", tok, map[string]interface{}{"kind": "GENERAL", "title": "Nope"})))
	}
	e.must(400, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "PREMIUM", "gradeLevel": 10, "title": "Platform premium"})
	require.True(t, forbiddenByRole(e.req("POST", "/v1/learning/courses", w.PrincipalTok, map[string]interface{}{"title": "Not the admin"})))
	e.must(409, "PUT", base+"/learning/courses/"+draft, w.PrincipalTok, map[string]interface{}{"status": "PUBLISHED"})
	e.must(403, "PUT", base+"/learning/courses/"+syl7, w.Teacher1Tok, map[string]interface{}{"title": "Someone else's course"})
	e.must(403, "PUT", base+"/learning/courses/"+platform, w.PrincipalTok, map[string]interface{}{"title": "A school cannot edit a platform course"})

	// The catalogue each one sees.
	list := func(tok string) []string { return ids(e.must(200, "GET", base+"/learning/courses", tok, nil).list()) }
	require.ElementsMatch(t, []string{platform, general, syl10, prem}, list(w.Student1Tok), "Class 10 student")
	require.ElementsMatch(t, []string{platform, general, syl10, prem}, list(w.Student2Tok), "Class 10 student, other division")
	require.ElementsMatch(t, []string{platform, general, syl7}, list(w.Student7Tok), "Class 7 student")
	require.ElementsMatch(t, []string{platform, general, syl10, prem}, list(w.Parent1Tok))
	require.ElementsMatch(t, []string{platform, general, syl10, syl7, prem}, list(w.Teacher2Tok), "teachers: every published course")
	require.ElementsMatch(t, []string{platform, general, syl10, syl7, prem, draft}, list(w.PrincipalTok))
	otherList := ids(e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/learning/courses", other.Student1Tok, nil).list())
	require.NotContains(t, otherList, general)
	require.Contains(t, otherList, platform, "a platform course reaches every school")
	require.NotContains(t, list(w.Student1Tok), otherCourse)
	require.True(t, forbiddenByRole(e.req("GET", base+"/learning/courses", w.AccountantTok, nil)))

	// Detail: another standard's course, a draft, another school's: 404.
	e.must(404, "GET", base+"/learning/courses/"+syl7, w.Student1Tok, nil)
	e.must(404, "GET", base+"/learning/courses/"+draft, w.Student1Tok, nil)
	e.must(404, "GET", base+"/learning/courses/"+draft, w.Teacher1Tok, nil)
	e.must(404, "GET", base+"/learning/courses/"+otherCourse, w.PrincipalTok, nil)
	e.must(404, "GET", "/v1/schools/"+other.SchoolID+"/learning/courses/"+general, other.PrincipalTok, nil)
	e.must(200, "GET", base+"/learning/courses/"+platform, w.Student7Tok, nil)

	// Playing kinds 1 and 2: straight away, through a signed link.
	play := func(vid, tok string) resp {
		return e.req("POST", base+"/learning/videos/"+vid+"/play", tok, map[string]string{})
	}
	for _, vid := range []string{pvid, gvid, svid} {
		p := play(vid, w.Student1Tok)
		require.Equal(t, 200, p.Code, p.Body.String())
		s := e.req("GET", playURL(p), "", nil)
		require.Equal(t, 200, s.Code)
		require.Equal(t, "video/mp4", s.Header().Get("Content-Type"))
		require.Equal(t, 4096, s.Body.Len())
	}
	require.Equal(t, 404, play(svid, w.Student7Tok).Code, "another standard's video")
	require.Contains(t, []int{403, 404}, play(gvid, other.Student1Tok).Code, "another school's token on this school")
	require.Equal(t, 404, e.req("POST", "/v1/schools/"+other.SchoolID+"/learning/videos/"+gvid+"/play", other.Student1Tok, map[string]string{}).Code, "another school's video")
	// Seeking: a range request gets 206.
	p := play(svid, w.Student1Tok)
	rg := e.req("GET", playURL(p), "", nil, "Range", "bytes=100-199")
	require.Equal(t, http.StatusPartialContent, rg.Code)
	require.Equal(t, 100, rg.Body.Len())

	// Premium: listed, not playable until approved.
	d := e.must(200, "GET", base+"/learning/courses/"+prem, w.Student1Tok, nil).m()
	require.Equal(t, "ENROL", d["access"])
	require.Equal(t, false, d["lessons"].([]interface{})[0].(map[string]interface{})["canPlay"])
	require.Equal(t, 403, play(prvid, w.Student1Tok).Code)
	require.Equal(t, 403, play(prvid, w.Parent1Tok).Code, "parents do not play premium videos")
	require.Equal(t, 200, play(prvid, w.Teacher2Tok).Code, "staff check the content")
	e.must(409, "POST", base+"/learning/courses/"+syl10+"/enrolments", w.Student1Tok, map[string]string{})
	e.must(404, "POST", base+"/learning/courses/"+prem+"/enrolments", w.Student7Tok, map[string]string{})
	require.True(t, forbiddenByRole(e.req("POST", base+"/learning/courses/"+prem+"/enrolments", w.Parent1Tok, map[string]string{})))

	en1 := e.must(201, "POST", base+"/learning/courses/"+prem+"/enrolments", w.Student1Tok, map[string]string{"note": "For my board exams"}).m()["id"].(string)
	en2 := e.must(201, "POST", base+"/learning/courses/"+prem+"/enrolments", w.Student2Tok, map[string]string{}).m()["id"].(string)
	e.must(409, "POST", base+"/learning/courses/"+prem+"/enrolments", w.Student1Tok, map[string]string{})
	require.Contains(t, e.inboxKinds(base, w.PrincipalTok), model.NotifyEnrolmentRequested)
	require.Contains(t, e.inboxKinds(base, w.Teacher1Tok), model.NotifyEnrolmentRequested, "class teacher of 10-A")
	require.Equal(t, "REQUESTED", e.must(200, "GET", base+"/learning/courses/"+prem, w.Student1Tok, nil).m()["access"])

	// Who decides: the principal, or the student's own class teacher.
	require.ElementsMatch(t, []string{en1}, ids(e.must(200, "GET", base+"/learning/enrolments", w.Teacher1Tok, nil).list()))
	require.ElementsMatch(t, []string{en1, en2}, ids(e.must(200, "GET", base+"/learning/enrolments", w.PrincipalTok, nil).list()))
	require.ElementsMatch(t, []string{en1}, ids(e.must(200, "GET", base+"/learning/enrolments", w.Parent1Tok, nil).list()))
	require.ElementsMatch(t, []string{en2}, ids(e.must(200, "GET", base+"/learning/enrolments", w.Student2Tok, nil).list()))
	e.must(404, "POST", base+"/learning/enrolments/"+en2+"/approve", w.Teacher1Tok, map[string]string{})
	require.True(t, forbiddenByRole(e.req("POST", base+"/learning/enrolments/"+en1+"/approve", w.Student1Tok, map[string]string{})))
	require.True(t, forbiddenByRole(e.req("POST", base+"/learning/enrolments/"+en1+"/approve", e.admin, map[string]string{})))
	require.Contains(t, []int{403, 404}, e.req("POST", base+"/learning/enrolments/"+en1+"/approve", other.PrincipalTok, map[string]string{}).Code)
	require.Contains(t, []int{403, 404}, e.req("POST", "/v1/schools/"+other.SchoolID+"/learning/enrolments/"+en1+"/approve", other.PrincipalTok, map[string]string{}).Code)
	e.must(200, "POST", base+"/learning/enrolments/"+en1+"/approve", w.Teacher1Tok, map[string]string{})
	e.must(409, "POST", base+"/learning/enrolments/"+en1+"/approve", w.Teacher1Tok, map[string]string{})
	e.must(200, "POST", base+"/learning/enrolments/"+en2+"/reject", w.PrincipalTok, map[string]string{"reason": "Seats are full this term."})
	require.Contains(t, e.inboxKinds(base, w.Student1Tok), model.NotifyEnrolmentDecided)
	require.Equal(t, "REJECTED", e.must(200, "GET", base+"/learning/courses/"+prem, w.Student2Tok, nil).m()["access"])

	// Approved, but the fee (₹10 by default) is not paid: no play yet.
	cv := e.must(200, "GET", base+"/learning/courses/"+prem, w.Student1Tok, nil).m()
	require.Equal(t, "PAYMENT_DUE", cv["access"])
	require.EqualValues(t, 1000, cv["pricePaise"])
	require.EqualValues(t, 1000, cv["enrolment"].(map[string]interface{})["amountPaise"])
	require.Nil(t, cv["payOnline"], "no gateway: pay at the office")
	require.Equal(t, 403, play(prvid, w.Student1Tok).Code)
	require.ElementsMatch(t, []string{en1}, ids(e.must(200, "GET", base+"/learning/enrolments?status=PAYMENT_DUE", w.AccountantTok, nil).list()))
	// Online payment is off: the family is told to pay at the office.
	require.Equal(t, 409, e.req("POST", base+"/learning/enrolments/"+en1+"/pay", w.Student1Tok, nil).Code)
	// The office records it: principal or accountant only, own school.
	cash := map[string]string{"mode": "CASH"}
	require.True(t, forbiddenByRole(e.req("POST", base+"/learning/enrolments/"+en1+"/payment", w.Teacher1Tok, cash)))
	require.True(t, forbiddenByRole(e.req("POST", base+"/learning/enrolments/"+en1+"/payment", w.Student1Tok, cash)))
	require.True(t, forbiddenByRole(e.req("POST", base+"/learning/enrolments/"+en1+"/payment", e.admin, cash)))
	require.Contains(t, []int{403, 404}, e.req("POST", "/v1/schools/"+other.SchoolID+"/learning/enrolments/"+en1+"/payment", other.AccountantTok, cash).Code)
	e.must(400, "POST", base+"/learning/enrolments/"+en1+"/payment", w.AccountantTok, map[string]string{"mode": "UPI"})
	e.must(400, "POST", base+"/learning/enrolments/"+en1+"/payment", w.AccountantTok, map[string]string{"mode": "BITCOIN", "reference": "x"})
	e.must(409, "POST", base+"/learning/enrolments/"+en2+"/payment", w.AccountantTok, cash) // rejected: nothing due
	paid := e.must(200, "POST", base+"/learning/enrolments/"+en1+"/payment", w.AccountantTok, map[string]string{"mode": "UPI", "reference": "UPI-4471"}).m()
	require.NotEmpty(t, paid["receiptNo"])
	require.NotEmpty(t, paid["paidAt"])
	e.must(409, "POST", base+"/learning/enrolments/"+en1+"/payment", w.AccountantTok, cash)
	require.Equal(t, "APPROVED", e.must(200, "GET", base+"/learning/courses/"+prem, w.Student1Tok, nil).m()["access"])

	// Approved and paid: plays. A link is for its own user only, and expires.
	ok := play(prvid, w.Student1Tok)
	require.Equal(t, 200, ok.Code)
	link := playURL(ok)
	require.Equal(t, 200, e.req("GET", link, "", nil).Code)
	require.Equal(t, 403, play(prvid, w.Student2Tok).Code)
	tok := strings.TrimPrefix(link, "/v1/media/videos/")
	body, sig, _ := strings.Cut(tok, ".")
	require.Equal(t, 404, e.req("GET", "/v1/media/videos/"+body+"x."+sig, "", nil).Code, "altered link")
	require.Equal(t, 404, e.req("GET", "/v1/media/videos/garbage", "", nil).Code)
	e.a.LearningService.SetClock(func() time.Time { return time.Now().Add(3 * time.Hour) })
	require.Equal(t, 404, e.req("GET", link, "", nil).Code, "expired")
	e.a.LearningService.SetClock(time.Now)

	// Revoked: the same link stops working at once.
	e.must(200, "POST", base+"/learning/enrolments/"+en1+"/revoke", w.PrincipalTok, map[string]string{"reason": "Term over"})
	require.Equal(t, 404, e.req("GET", link, "", nil).Code)
	require.Equal(t, 403, play(prvid, w.Student1Tok).Code)
	// Asking again reopens the request.
	e.must(201, "POST", base+"/learning/courses/"+prem+"/enrolments", w.Student1Tok, map[string]string{})

	// Progress: students only, on videos they may play; 90% completes.
	pr := e.must(200, "POST", base+"/learning/videos/"+svid+"/progress", w.Student1Tok, map[string]int{"positionSeconds": 40}).m()
	require.Nil(t, pr["completedAt"])
	pr = e.must(200, "POST", base+"/learning/videos/"+svid+"/progress", w.Student1Tok, map[string]int{"positionSeconds": 95}).m()
	require.NotNil(t, pr["completedAt"])
	pr = e.must(200, "POST", base+"/learning/videos/"+svid+"/progress", w.Student1Tok, map[string]int{"positionSeconds": 10}).m()
	require.NotNil(t, pr["completedAt"], "completion stays when rewatching")
	e.must(403, "POST", base+"/learning/videos/"+prvid+"/progress", w.Student1Tok, map[string]int{"positionSeconds": 10})
	e.must(404, "POST", base+"/learning/videos/"+svid+"/progress", w.Student7Tok, map[string]int{"positionSeconds": 10})
	require.True(t, forbiddenByRole(e.req("POST", base+"/learning/videos/"+svid+"/progress", w.Teacher1Tok, map[string]int{"positionSeconds": 10})))
	sc := e.must(200, "GET", base+"/learning/courses/"+syl10, w.Student1Tok, nil).m()
	require.EqualValues(t, 1, sc["progress"].(map[string]interface{})["done"])

	// A student's learning, for their parent and the teachers of their
	// division; not for another parent or another division's teacher.
	sl := e.must(200, "GET", base+"/students/"+w.Student1+"/learning", w.Parent1Tok, nil).list()
	require.NotEmpty(t, sl)
	e.must(200, "GET", base+"/students/"+w.Student1+"/learning", w.Teacher1Tok, nil)
	require.Contains(t, []int{403, 404}, e.req("GET", base+"/students/"+w.Student7+"/learning", w.Teacher1Tok, nil).Code)
	require.Contains(t, []int{403, 404}, e.req("GET", base+"/students/"+w.Student2+"/learning", w.Parent1Tok, nil).Code)

	// Uploads: checked by content; premium cannot be a YouTube link.
	v2 := e.must(201, "POST", base+"/learning/courses/"+syl10+"/videos", w.PrincipalTok, map[string]interface{}{"title": "Lesson two"}).m()["id"].(string)
	require.Equal(t, http.StatusUnsupportedMediaType, e.req("PUT", base+"/learning/videos/"+v2+"/file", w.PrincipalTok, "<script>alert(1)</script>").Code)
	e.must(400, "POST", base+"/learning/courses/"+prem+"/videos", w.Teacher1Tok, map[string]interface{}{"title": "Link", "youtubeUrl": "https://www.youtube.com/watch?v=dQw4w9WgXcQ"})
	e.must(400, "POST", base+"/learning/courses/"+syl10+"/videos", w.PrincipalTok, map[string]interface{}{"title": "Bad link", "youtubeUrl": "https://evil.example/watch?v=dQw4w9WgXcQ"})
	yt := e.must(201, "POST", base+"/learning/courses/"+syl10+"/videos", w.PrincipalTok, map[string]interface{}{"title": "On YouTube", "youtubeUrl": "https://youtu.be/dQw4w9WgXcQ"}).m()["id"].(string)
	ytp := play(yt, w.Student1Tok).m()
	require.Equal(t, "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ", ytp["url"])
	require.True(t, forbiddenByRole(e.req("PUT", base+"/learning/videos/"+v2+"/file", w.Student1Tok, fakeMP4(100))))
	e.must(403, "PUT", base+"/learning/videos/"+v2+"/file", w.Teacher2Tok, fakeMP4(100))
	require.Contains(t, []int{403, 404}, e.req("PUT", base+"/learning/videos/"+v2+"/file", other.PrincipalTok, fakeMP4(100)).Code)
	e.must(403, "DELETE", base+"/learning/videos/"+pvid, w.PrincipalTok, nil)

	// The admin reads a school's courses but does not act in one.
	e.must(200, "GET", base+"/learning/courses/"+prem, e.admin, nil)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", ActionEnrolmentApproved, en1))
	require.GreaterOrEqual(t, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", ActionVideoUploaded, prem), int64(1))
	_ = fmt.Sprint
}

// A deactivated student's play link stops working.
func TestLearning_DeactivatedAccountStopsPlayback(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedLearning("LDA")
	base := "/v1/schools/" + w.SchoolID
	_, vid := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "GENERAL", "title": "Road safety"})
	p := e.must(200, "POST", base+"/learning/videos/"+vid+"/play", w.Student1Tok, map[string]string{})
	link := playURL(p)
	require.Equal(t, 200, e.req("GET", link, "", nil).Code)
	require.NoError(t, e.a.DB.Model(&model.User{}).Where("id = ?", w.Student1).Update("is_active", false).Error)
	require.Equal(t, 404, e.req("GET", link, "", nil).Code)
}
