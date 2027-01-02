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

// The syllabus of each standard: the principal writes; it is open to the
// whole school: every teacher, student and parent reads every standard's
// syllabus and PDF; nobody reads another school's.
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
	// The syllabus is open: every student and parent of the school reads
	// every standard's syllabus (only the videos follow the standard).
	require.ElementsMatch(t, all, ids(e.must(200, "GET", base+"/syllabi", w.Student1Tok, nil).list()), "a Class 10 student reads every standard")
	require.ElementsMatch(t, all, ids(e.must(200, "GET", base+"/syllabi", w.Student7Tok, nil).list()), "a Class 7 student reads Class 10 too")
	require.ElementsMatch(t, all, ids(e.must(200, "GET", base+"/syllabi", w.Parent1Tok, nil).list()))
	require.ElementsMatch(t, []string{s7}, ids(e.must(200, "GET", base+"/syllabi?gradeLevel=7", w.Student1Tok, nil).list()), "filter by standard")
	require.True(t, forbiddenByRole(e.req("GET", base+"/syllabi", w.AccountantTok, nil)))
	e.must(200, "GET", base+"/syllabi/"+s7, w.Teacher1Tok, nil)
	e.must(200, "GET", base+"/syllabi/"+s7, w.Student1Tok, nil)
	e.must(200, "GET", base+"/syllabi/"+s7, w.Parent1Tok, nil)
	require.Contains(t, []int{403, 404}, e.req("GET", base+"/syllabi/"+s7, other.Student1Tok, nil).Code, "never another school's students")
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
	e.must(200, "GET", base+"/syllabi/"+s10+"/file", w.Student7Tok, nil)
	require.Contains(t, []int{403, 404}, e.req("GET", base+"/syllabi/"+s10+"/file", other.Student1Tok, nil).Code)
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

// playCookie is the "Cookie" header a browser sends with the stream of a
// link from play response r: the play cookie r set.
func playCookie(t *testing.T, r resp) string {
	t.Helper()
	for _, c := range r.Result().Cookies() {
		if c.Name == "vidhya_play" {
			return c.Name + "=" + c.Value
		}
	}
	t.Fatalf("no play cookie set")
	return ""
}

// The four kinds of course: who sees and plays each, the school's Premium
// package switching the platform's PREMIUM courses on and off, and signed
// play links. (Premium Pro: learning_pro_http_test.go.)
func TestLearning_FourKindsOfCourse(t *testing.T) {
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
	// Kind 3: the platform's premium, for Class 10 and for every standard.
	prem, prvid := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM", "gradeLevel": 10, "title": "Board exam masterclass"})
	premAll, _ := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM", "title": "Study skills"})
	draft := e.must(201, "POST", base+"/learning/courses", w.PrincipalTok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 10, "title": "Not ready yet"}).m()["id"].(string)
	otherCourse, _ := e.course("/v1/schools/"+other.SchoolID, other.PrincipalTok, map[string]interface{}{"kind": "GENERAL", "title": "Other school's course"})

	// Who may make what. A school makes only free GENERAL and SYLLABUS
	// courses; PREMIUM and PREMIUM_PRO come from the platform.
	e.must(403, "POST", base+"/learning/courses", w.Teacher1Tok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 7, "title": "Not my standard"})
	e.must(403, "POST", base+"/learning/courses", w.Teacher1Tok, map[string]interface{}{"kind": "GENERAL", "title": "Whole school"})
	for _, kind := range []string{"PREMIUM", "PREMIUM_PRO"} {
		e.must(403, "POST", base+"/learning/courses", w.PrincipalTok, map[string]interface{}{"kind": kind, "gradeLevel": 10, "title": "A school's paid course"})
		e.must(403, "POST", base+"/learning/courses", w.Teacher1Tok, map[string]interface{}{"kind": kind, "gradeLevel": 10, "title": "A teacher's paid course"})
	}
	e.must(400, "POST", base+"/learning/courses", w.PrincipalTok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 10, "title": "Priced", "pricePaise": 1000})
	e.must(400, "POST", base+"/learning/courses", w.PrincipalTok, map[string]interface{}{"kind": "GENERAL", "title": "Free for all", "pricePaise": 500})
	e.must(400, "PUT", base+"/learning/courses/"+syl10, w.PrincipalTok, map[string]interface{}{"pricePaise": 500})
	for _, tok := range []string{w.Student1Tok, w.Parent1Tok, w.AccountantTok, e.admin} {
		require.True(t, forbiddenByRole(e.req("POST", base+"/learning/courses", tok, map[string]interface{}{"kind": "GENERAL", "title": "Nope"})))
	}
	// The platform: no syllabus course; a price only on PREMIUM_PRO.
	e.must(400, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 10, "title": "Platform syllabus"})
	e.must(400, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "PREMIUM", "title": "Priced premium", "pricePaise": 1000})
	e.must(400, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "title": "No price"})
	e.must(400, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "title": "Too cheap", "pricePaise": 50})
	e.must(400, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "PREMIUM", "gradeLevel": 42, "title": "No such standard"})
	require.True(t, forbiddenByRole(e.req("POST", "/v1/learning/courses", w.PrincipalTok, map[string]interface{}{"title": "Not the admin"})))
	e.must(409, "PUT", base+"/learning/courses/"+draft, w.PrincipalTok, map[string]interface{}{"status": "PUBLISHED"})
	e.must(403, "PUT", base+"/learning/courses/"+syl7, w.Teacher1Tok, map[string]interface{}{"title": "Someone else's course"})
	e.must(403, "PUT", base+"/learning/courses/"+platform, w.PrincipalTok, map[string]interface{}{"title": "A school cannot edit a platform course"})

	// The catalogue each one sees, first without the Premium package.
	list := func(tok string) []string { return ids(e.must(200, "GET", base+"/learning/courses", tok, nil).list()) }
	require.ElementsMatch(t, []string{platform, general, syl10, syl7}, list(w.Student1Tok), "Class 10 student, no package: own standard and below")
	require.ElementsMatch(t, []string{platform, general, syl7}, list(w.Student7Tok), "Class 7 student: never a higher standard")
	require.ElementsMatch(t, []string{platform, general, syl10, syl7}, list(w.Parent1Tok))
	require.ElementsMatch(t, []string{platform, general, syl10, syl7}, list(w.Teacher2Tok), "teachers: every published course")
	require.ElementsMatch(t, []string{platform, general, syl10, syl7, draft}, list(w.PrincipalTok))
	e.must(404, "GET", base+"/learning/courses/"+prem, w.Student1Tok, nil)
	require.Equal(t, 404, e.req("POST", base+"/learning/videos/"+prvid+"/play", w.Student1Tok, map[string]string{}).Code)

	// The admin switches the package on for this school only.
	pkgURL := base + "/premium-package"
	require.Equal(t, false, e.must(200, "GET", pkgURL, w.PrincipalTok, nil).m()["active"])
	require.True(t, forbiddenByRole(e.req("PUT", pkgURL, w.PrincipalTok, map[string]string{"until": "2030-01-01"})))
	for _, tok := range []string{w.Teacher1Tok, w.Student1Tok, w.Parent1Tok, w.AccountantTok} {
		require.True(t, forbiddenByRole(e.req("GET", pkgURL, tok, nil)))
	}
	require.Contains(t, []int{403, 404}, e.req("GET", pkgURL, other.PrincipalTok, nil).Code)
	e.must(400, "PUT", pkgURL, e.admin, map[string]string{"until": "yesterday"})
	e.must(400, "PUT", pkgURL, e.admin, map[string]string{"until": "2020-01-01"})
	e.must(400, "PUT", pkgURL, e.admin, map[string]string{"until": "2099-01-01"})
	until := time.Now().In(time.FixedZone("IST", 5*3600+1800)).AddDate(0, 1, 0).Format("2006-01-02")
	pk := e.must(200, "PUT", pkgURL, e.admin, map[string]string{"until": until, "note": "Paid for the year"}).m()
	require.Equal(t, true, pk["active"])
	require.Equal(t, until, pk["until"])
	require.Equal(t, true, e.must(200, "GET", pkgURL, w.PrincipalTok, nil).m()["active"])
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND school_id = ?", ActionPremiumPackageSet, w.SchoolID))
	all := e.must(200, "GET", "/v1/learning/premium-packages", e.admin, nil).list()
	require.GreaterOrEqual(t, len(all), 2)
	require.True(t, forbiddenByRole(e.req("GET", "/v1/learning/premium-packages", w.PrincipalTok, nil)))

	require.ElementsMatch(t, []string{platform, general, syl10, syl7, prem, premAll}, list(w.Student1Tok), "Class 10 student, with the package")
	require.ElementsMatch(t, []string{platform, general, syl10, syl7, prem, premAll}, list(w.Student2Tok), "Class 10 student, other division")
	require.ElementsMatch(t, []string{platform, general, syl7, premAll}, list(w.Student7Tok), "Class 7: premium of every standard only")
	require.ElementsMatch(t, []string{platform, general, syl10, syl7, prem, premAll}, list(w.Parent1Tok))
	require.ElementsMatch(t, []string{platform, general, syl10, syl7, prem, premAll}, list(w.Teacher2Tok))
	require.ElementsMatch(t, []string{platform, general, syl10, syl7, prem, premAll, draft}, list(w.PrincipalTok))
	otherList := ids(e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/learning/courses", other.Student1Tok, nil).list())
	require.NotContains(t, otherList, general)
	require.NotContains(t, otherList, prem, "the other school has no package")
	require.Contains(t, otherList, platform, "a platform course reaches every school")
	require.NotContains(t, list(w.Student1Tok), otherCourse)
	require.True(t, forbiddenByRole(e.req("GET", base+"/learning/courses", w.AccountantTok, nil)))

	// Detail: another standard's course, a draft, another school's: 404.
	e.must(200, "GET", base+"/learning/courses/"+syl7, w.Student1Tok, nil)  // a lower standard
	e.must(404, "GET", base+"/learning/courses/"+syl10, w.Student7Tok, nil) // never a higher one
	e.must(404, "GET", base+"/learning/courses/"+prem, w.Student7Tok, nil)
	e.must(404, "GET", base+"/learning/courses/"+draft, w.Student1Tok, nil)
	e.must(404, "GET", base+"/learning/courses/"+draft, w.Teacher1Tok, nil)
	e.must(404, "GET", base+"/learning/courses/"+otherCourse, w.PrincipalTok, nil)
	e.must(404, "GET", "/v1/schools/"+other.SchoolID+"/learning/courses/"+general, other.PrincipalTok, nil)
	e.must(200, "GET", base+"/learning/courses/"+platform, w.Student7Tok, nil)

	// Playing: straight away, through a signed link.
	play := func(vid, tok string) resp {
		return e.req("POST", base+"/learning/videos/"+vid+"/play", tok, map[string]string{})
	}
	for _, vid := range []string{pvid, gvid, svid, prvid} {
		p := play(vid, w.Student1Tok)
		require.Equal(t, 200, p.Code, p.Body.String())
		s := e.req("GET", playURL(p), "", nil, "Cookie", playCookie(t, p))
		require.Equal(t, 200, s.Code)
		require.Equal(t, "video/mp4", s.Header().Get("Content-Type"))
		require.Equal(t, 4096, s.Body.Len())
	}
	require.Equal(t, "OPEN", e.must(200, "GET", base+"/learning/courses/"+prem, w.Student1Tok, nil).m()["access"])
	require.Equal(t, 200, play(prvid, w.Teacher2Tok).Code, "staff check the content")
	require.Equal(t, 404, play(svid, w.Student7Tok).Code, "another standard's video")
	require.Equal(t, 404, play(prvid, w.Student7Tok).Code, "another standard's premium video")
	require.Contains(t, []int{403, 404}, play(gvid, other.Student1Tok).Code, "another school's token on this school")
	require.Equal(t, 404, e.req("POST", "/v1/schools/"+other.SchoolID+"/learning/videos/"+gvid+"/play", other.Student1Tok, map[string]string{}).Code, "another school's video")
	require.Equal(t, 404, e.req("POST", "/v1/schools/"+other.SchoolID+"/learning/videos/"+prvid+"/play", other.Student1Tok, map[string]string{}).Code, "no package there")
	// Seeking: a range request gets 206.
	p := play(svid, w.Student1Tok)
	rg := e.req("GET", playURL(p), "", nil, "Range", "bytes=100-199", "Cookie", playCookie(t, p))
	require.Equal(t, http.StatusPartialContent, rg.Code)
	require.Equal(t, 100, rg.Body.Len())

	// A link is for its own user only, and expires.
	ok := play(prvid, w.Student1Tok)
	link, ck := playURL(ok), playCookie(t, ok)
	tok := strings.TrimPrefix(link, "/v1/media/videos/")
	body, sig, _ := strings.Cut(tok, ".")
	require.Equal(t, 404, e.req("GET", "/v1/media/videos/"+body+"x."+sig, "", nil, "Cookie", ck).Code, "altered link")
	require.Equal(t, 404, e.req("GET", "/v1/media/videos/garbage", "", nil).Code)
	e.a.LearningService.SetClock(func() time.Time { return time.Now().Add(3 * time.Hour) })
	require.Equal(t, 404, e.req("GET", link, "", nil, "Cookie", ck).Code, "expired")
	e.a.LearningService.SetClock(time.Now)

	// The package switched off: the same link stops at once.
	require.Equal(t, 200, e.req("GET", link, "", nil, "Cookie", ck).Code)
	require.Equal(t, false, e.must(200, "PUT", pkgURL, e.admin, map[string]interface{}{"until": nil}).m()["active"])
	require.Equal(t, 404, e.req("GET", link, "", nil, "Cookie", ck).Code)
	require.Equal(t, 404, play(prvid, w.Student1Tok).Code)
	// It ends by itself after its last day.
	e.must(200, "PUT", pkgURL, e.admin, map[string]string{"until": until})
	require.Equal(t, 200, play(prvid, w.Student1Tok).Code)
	e.a.LearningService.SetClock(func() time.Time { return time.Now().AddDate(0, 1, 2) })
	require.Equal(t, 404, play(prvid, w.Student1Tok).Code, "the package has ended")
	require.NotContains(t, ids(e.must(200, "GET", base+"/learning/courses", w.Student1Tok, nil).list()), prem)
	e.a.LearningService.SetClock(time.Now)

	// Progress: students only, on videos they may play; 95% completes.
	pr := e.must(200, "POST", base+"/learning/videos/"+svid+"/progress", w.Student1Tok, map[string]int{"positionSeconds": 40}).m()
	require.Nil(t, pr["completedAt"])
	pr = e.must(200, "POST", base+"/learning/videos/"+svid+"/progress", w.Student1Tok, map[string]int{"positionSeconds": 95}).m()
	require.NotNil(t, pr["completedAt"])
	pr = e.must(200, "POST", base+"/learning/videos/"+svid+"/progress", w.Student1Tok, map[string]int{"positionSeconds": 10}).m()
	require.NotNil(t, pr["completedAt"], "completion stays when rewatching")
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
	e.must(400, "POST", "/v1/learning/courses/"+prem+"/videos", e.admin, map[string]interface{}{"title": "Link", "youtubeUrl": "https://www.youtube.com/watch?v=dQw4w9WgXcQ"})
	e.must(400, "POST", base+"/learning/courses/"+syl10+"/videos", w.PrincipalTok, map[string]interface{}{"title": "Bad link", "youtubeUrl": "https://evil.example/watch?v=dQw4w9WgXcQ"})
	yt := e.must(201, "POST", base+"/learning/courses/"+syl10+"/videos", w.PrincipalTok, map[string]interface{}{"title": "On YouTube", "youtubeUrl": "https://youtu.be/dQw4w9WgXcQ"}).m()["id"].(string)
	ytp := play(yt, w.Student1Tok).m()
	require.Equal(t, "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ", ytp["url"])
	require.True(t, forbiddenByRole(e.req("PUT", base+"/learning/videos/"+v2+"/file", w.Student1Tok, fakeMP4(100))))
	e.must(403, "PUT", base+"/learning/videos/"+v2+"/file", w.Teacher2Tok, fakeMP4(100))
	require.Contains(t, []int{403, 404}, e.req("PUT", base+"/learning/videos/"+v2+"/file", other.PrincipalTok, fakeMP4(100)).Code)
	e.must(403, "DELETE", base+"/learning/videos/"+pvid, w.PrincipalTok, nil)

	// The admin reads a school's courses.
	e.must(200, "GET", base+"/learning/courses/"+syl10, e.admin, nil)
	require.GreaterOrEqual(t, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", ActionVideoUploaded, syl10), int64(1))
	_ = fmt.Sprint
}

// A deactivated student's play link stops working.
func TestLearning_DeactivatedAccountStopsPlayback(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedLearning("LDA")
	base := "/v1/schools/" + w.SchoolID
	_, vid := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "GENERAL", "title": "Road safety"})
	p := e.must(200, "POST", base+"/learning/videos/"+vid+"/play", w.Student1Tok, map[string]string{})
	link, ck := playURL(p), playCookie(t, p)
	require.Equal(t, 200, e.req("GET", link, "", nil, "Cookie", ck).Code)
	require.NoError(t, e.a.DB.Model(&model.User{}).Where("id = ?", w.Student1).Update("is_active", false).Error)
	require.Equal(t, 404, e.req("GET", link, "", nil, "Cookie", ck).Code)
}

// Videos follow the standard, for every kind of course: a student sees
// the courses of their own standard and every standard below it (Nursery
// up), never a higher one, and cannot play one either; a platform course
// carries a subject name for the subject filter.
func TestLearning_OwnStandardAndBelow(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedLearning("LGB")
	base := "/v1/schools/" + w.SchoolID
	e.must(200, "PUT", base+"/premium-package", e.admin, map[string]string{"until": time.Now().AddDate(0, 2, 0).Format("2006-01-02")})

	nursery, _ := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": -3, "title": "Nursery rhymes"})
	c6, c6vid := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 6, "title": "Class 6 Science"})
	c8, c8vid := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 8, "title": "Class 8 English"})
	p5, _ := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM", "gradeLevel": 5, "title": "Class 5 English grammar", "subjectName": " English "})
	p8, p8vid := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM", "gradeLevel": 8, "title": "Class 8 English poems", "subjectName": "English"})
	pro6, _ := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "gradeLevel": 6, "title": "Class 6 robotics", "pricePaise": 10000, "subjectName": "Computer science"})
	pro9, _ := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "gradeLevel": 9, "title": "Class 9 coding", "pricePaise": 10000})

	list := func(tok string) []string { return ids(e.must(200, "GET", base+"/learning/courses", tok, nil).list()) }
	// Class 7: Nursery, 5 and 6 of every kind; never 8 or 9.
	got := list(w.Student7Tok)
	require.Subset(t, got, []string{nursery, c6, p5, pro6})
	for _, id := range []string{c8, p8, pro9} {
		require.NotContains(t, got, id)
		e.must(404, "GET", base+"/learning/courses/"+id, w.Student7Tok, nil)
	}
	play := func(vid, tok string) int {
		return e.req("POST", base+"/learning/videos/"+vid+"/play", tok, map[string]string{}).Code
	}
	require.Equal(t, 200, play(c6vid, w.Student7Tok), "a lower standard plays")
	require.Equal(t, 404, play(c8vid, w.Student7Tok), "a higher standard never plays")
	require.Equal(t, 404, play(p8vid, w.Student7Tok))
	// Class 10: everything up to 10.
	require.Subset(t, list(w.Student1Tok), []string{nursery, c6, c8, p5, p8, pro6, pro9})
	require.Equal(t, 200, play(c8vid, w.Student1Tok))
	// The filter by standard returns just that standard.
	only := ids(e.must(200, "GET", base+"/learning/courses?gradeLevel=8", w.Student1Tok, nil).list())
	require.ElementsMatch(t, []string{c8, p8}, only)
	require.Empty(t, e.must(200, "GET", base+"/learning/courses?gradeLevel=8", w.Student7Tok, nil).list(), "no way round it with the filter")

	// A platform course's subject name; school courses keep subjectId.
	var c struct {
		SubjectName string `json:"subjectName"`
	}
	e.must(200, "GET", base+"/learning/courses/"+p5, w.Student7Tok, nil).json(&c)
	require.Equal(t, "English", c.SubjectName)
	e.must(400, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "PREMIUM", "title": "Bad", "subjectName": "x"})
	e.must(400, "POST", base+"/learning/courses", w.PrincipalTok, map[string]interface{}{"kind": "GENERAL", "title": "Bad", "subjectName": "English"})
	e.must(200, "PUT", "/v1/learning/courses/"+p5, e.admin, map[string]interface{}{"subjectName": ""})
	c = struct {
		SubjectName string `json:"subjectName"`
	}{}
	e.must(200, "GET", base+"/learning/courses/"+p5, w.Student7Tok, nil).json(&c)
	require.Empty(t, c.SubjectName)
}
