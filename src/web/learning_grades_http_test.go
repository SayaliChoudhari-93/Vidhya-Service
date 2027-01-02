package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// A course for several standards: the lowest tag decides who sees it (that
// standard and every higher one); the standard filter matches any tag. For
// Premium Pro, seeing is not watching: only the student's approved
// enrolment plays, and a play link copied to another browser, student or
// device does not play at all.
func TestLearning_GradeTagsAndProLinkSharing(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedLearning("LGT") // Student1, Student2: Class 10; Student7: Class 7
	e.a.LearningService.SetProPayee("vidhyalearning@okhdfc", "Vidhya Learning")
	base := "/v1/schools/" + w.SchoolID

	// Tags: checked, de-duplicated, sorted.
	e.must(400, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "title": "Both", "pricePaise": 100, "gradeLevel": 5, "gradeLevels": []int{5}})
	e.must(400, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "title": "Zero", "pricePaise": 100, "gradeLevels": []int{0}})
	e.must(400, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "GENERAL", "title": "Tagged general", "gradeLevels": []int{5}})
	e.must(400, "POST", base+"/learning/courses", w.PrincipalTok, map[string]interface{}{"kind": "SYLLABUS", "title": "No standard", "gradeLevels": []int{}})

	p57, vid57 := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "title": "Robotics for Class 5 to 7", "pricePaise": 10000, "gradeLevels": []int{7, 5, 6, 6}})
	p89, _ := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "title": "Coding for Class 8 and 9", "pricePaise": 10000, "gradeLevels": []int{8, 9}})
	every, _ := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "title": "For every standard", "pricePaise": 10000})
	s7, _ := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "SYLLABUS", "title": "Class 7 and 10 revision", "gradeLevels": []int{10, 7}})

	var c struct {
		GradeLevels []int  `json:"gradeLevels"`
		GradeName   string `json:"gradeName"`
		Access      string `json:"access"`
	}
	e.must(200, "GET", base+"/learning/courses/"+p57, w.Student7Tok, nil).json(&c)
	require.Equal(t, []int{5, 6, 7}, c.GradeLevels)
	require.Equal(t, "Class 5 to 7", c.GradeName)
	require.Equal(t, "ENROL", c.Access, "seen, not playable")

	list := func(tok, q string) []string {
		return ids(e.must(200, "GET", base+"/learning/courses"+q, tok, nil).list())
	}
	// Class 7: the 5-7 course, every-standard and its own; never 8-9.
	require.Subset(t, list(w.Student7Tok, ""), []string{p57, every, s7})
	require.NotContains(t, list(w.Student7Tok, ""), p89)
	e.must(404, "GET", base+"/learning/courses/"+p89, w.Student7Tok, nil)
	// Class 10: everything below too.
	require.Subset(t, list(w.Student1Tok, ""), []string{p57, p89, every, s7})
	// The standard filter matches any of a course's standards.
	require.Contains(t, list(w.Student1Tok, "?gradeLevel=6"), p57)
	require.NotContains(t, list(w.Student1Tok, "?gradeLevel=6"), p89)
	require.Contains(t, list(w.Student1Tok, "?gradeLevel=9"), p89)
	require.ElementsMatch(t, []string{p57, s7}, intersect(list(w.Student1Tok, "?gradeLevel=7"), []string{p57, p89, every, s7}))
	// School staff never see Premium Pro, tagged or not.
	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.Teacher2Tok} {
		require.NotContains(t, list(tok, ""), p57)
		e.must(404, "GET", base+"/learning/courses/"+p57, tok, nil)
	}

	// Retagging: the admin may; the lowest tag still decides.
	e.must(200, "PUT", "/v1/learning/courses/"+p89, e.admin, map[string]interface{}{"gradeLevels": []int{6, 8, 9}})
	require.Contains(t, list(w.Student7Tok, ""), p89)
	e.must(200, "PUT", "/v1/learning/courses/"+p89, e.admin, map[string]interface{}{"gradeLevels": []int{8, 9}})
	require.NotContains(t, list(w.Student7Tok, ""), p89)
	// A class teacher (Teacher2: Class 7) tags only their own standards.
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/learning/courses", w.Teacher2Tok, map[string]interface{}{"kind": "SYLLABUS", "title": "7 and 8", "gradeLevels": []int{7, 8}}).Code)
	own := e.must(201, "POST", base+"/learning/courses", w.Teacher2Tok, map[string]interface{}{"kind": "SYLLABUS", "title": "Class 7 only", "gradeLevels": []int{7}}).m()["id"].(string)
	require.Equal(t, http.StatusForbidden, e.req("PUT", base+"/learning/courses/"+own, w.Teacher2Tok, map[string]interface{}{"gradeLevels": []int{6, 7}}).Code)

	// --- Premium Pro revenue: a Class 10 student takes the 5-7 course. ---
	proPlay := func(tok string) resp {
		return e.req("POST", "/v1/learning/pro/videos/"+vid57+"/play", tok, map[string]string{})
	}
	require.Equal(t, 403, proPlay(w.Student1Tok).Code, "not enrolled")
	require.Equal(t, 404, e.req("POST", base+"/learning/videos/"+vid57+"/play", w.Student1Tok, map[string]string{}).Code, "never the school's route")
	var en struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", "/v1/learning/pro/courses/"+p57+"/enrolments", w.Student1Tok, map[string]string{}).json(&en)
	require.Equal(t, 403, proPlay(w.Student1Tok).Code, "enrolled, not paid")
	e.must(200, "POST", "/v1/learning/pro/enrolments/"+en.ID+"/payment", w.Student1Tok, map[string]string{"reference": "UTR-LGT-000001"})
	require.Equal(t, 403, proPlay(w.Student1Tok).Code, "paid, not approved")
	e.must(200, "POST", "/v1/learning/pro-enrolments/"+en.ID+"/approve", e.admin, map[string]string{})
	ok := proPlay(w.Student1Tok)
	require.Equal(t, 200, ok.Code, ok.Body.String())
	link, ck := playURL(ok), playCookie(t, ok)

	// The play cookie: httpOnly, SameSite=Strict, only for the stream path.
	var cookie *http.Cookie
	for _, x := range ok.Result().Cookies() {
		if x.Name == "vidhya_play" {
			cookie = x
		}
	}
	require.NotNil(t, cookie)
	require.True(t, cookie.HttpOnly)
	require.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
	require.Equal(t, "/vidhyaservice/v1/media/videos/", cookie.Path)
	require.NotContains(t, ok.Body.String(), cookie.Value, "the cookie is never in the answer")
	require.NotContains(t, link, cookie.Value, "nor in the link")

	// The payer's own browser plays.
	require.Equal(t, 200, e.req("GET", link, "", nil, "Cookie", ck).Code)
	// The link copied and opened anywhere else does not.
	require.Equal(t, 404, e.req("GET", link, "", nil).Code, "copied link, no cookie (another browser or device)")
	require.Equal(t, 404, e.req("GET", link, "", nil, "Cookie", "vidhya_play=forged").Code, "a made-up cookie")
	// A brother or friend with their own account and their own play cookie
	// (from a free video they may watch) cannot use the payer's link either.
	_, freeVid := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "GENERAL", "title": "Road safety"})
	friend := e.req("POST", base+"/learning/videos/"+freeVid+"/play", w.Student2Tok, map[string]string{})
	require.Equal(t, 200, friend.Code)
	require.Equal(t, 404, e.req("GET", link, "", nil, "Cookie", playCookie(t, friend)).Code, "another student's cookie")
	require.Equal(t, 404, e.req("GET", playURL(friend), "", nil, "Cookie", ck).Code, "and the other way round")
	// …and cannot get their own link to the Pro video without paying.
	require.Equal(t, 403, proPlay(w.Student2Tok).Code)
	require.Equal(t, 403, proPlay(w.Parent1Tok).Code, "a parent sees, does not play")
	require.Contains(t, []int{403, 404}, proPlay(w.PrincipalTok).Code)

	// Withdrawn (a refund): even the payer's own link stops at once.
	e.must(200, "POST", "/v1/learning/pro-enrolments/"+en.ID+"/revoke", e.admin, map[string]string{"reason": "Refunded."})
	require.Equal(t, 404, e.req("GET", link, "", nil, "Cookie", ck).Code)
	require.Equal(t, 403, proPlay(w.Student1Tok).Code)
	require.Equal(t, model.ProRevoked, e.must(200, "GET", base+"/learning/courses/"+p57, w.Student1Tok, nil).m()["access"])
}

func intersect(xs, keep []string) []string {
	out := []string{}
	for _, x := range xs {
		for _, k := range keep {
			if x == k {
				out = append(out, x)
			}
		}
	}
	return out
}
