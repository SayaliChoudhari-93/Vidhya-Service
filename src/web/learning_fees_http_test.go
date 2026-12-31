package web

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// Premium course fees: ₹10 by default, set by the principal only, fixed
// when approved; online payment only with a gateway configured (the demo
// gateway here); the student or their own parent pays; nothing plays
// unpaid. Free courses need no payment.
func TestLearning_CourseFees(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedLearning("LFE")
	other := e.seedLearning("LFE2")
	base := "/v1/schools/" + w.SchoolID

	// The class teacher makes a premium course: it costs ₹10.
	prem, prvid := e.course(base, w.Teacher1Tok, map[string]interface{}{"kind": "PREMIUM", "gradeLevel": 10, "title": "Olympiad maths"})
	require.EqualValues(t, model.DefaultPremiumPricePaise, e.must(200, "GET", base+"/learning/courses/"+prem, w.Student1Tok, nil).m()["pricePaise"])
	// Only the principal sets the price; free courses have none.
	e.must(403, "PUT", base+"/learning/courses/"+prem, w.Teacher1Tok, map[string]interface{}{"pricePaise": 0})
	e.must(403, "POST", base+"/learning/courses", w.Teacher1Tok, map[string]interface{}{"kind": "PREMIUM", "gradeLevel": 10, "title": "Free?", "pricePaise": 0})
	e.must(400, "PUT", base+"/learning/courses/"+prem, w.PrincipalTok, map[string]interface{}{"pricePaise": -5})
	e.must(400, "PUT", base+"/learning/courses/"+prem, w.PrincipalTok, map[string]interface{}{"pricePaise": 20_000_000})
	e.must(400, "POST", base+"/learning/courses", w.PrincipalTok, map[string]interface{}{"kind": "GENERAL", "title": "Free for all", "pricePaise": 500})
	require.Contains(t, []int{403, 404}, e.req("PUT", "/v1/schools/"+other.SchoolID+"/learning/courses/"+prem, other.PrincipalTok, map[string]interface{}{"pricePaise": 1}).Code)
	require.Contains(t, []int{403, 404}, e.req("PUT", base+"/learning/courses/"+prem, other.PrincipalTok, map[string]interface{}{"pricePaise": 1}).Code)
	require.EqualValues(t, 2500, e.must(200, "PUT", base+"/learning/courses/"+prem, w.PrincipalTok, map[string]interface{}{"pricePaise": 2500}).m()["pricePaise"])
	general, gvid := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "GENERAL", "title": "Road safety"})
	require.EqualValues(t, 0, e.must(200, "GET", base+"/learning/courses/"+general, w.Student1Tok, nil).m()["pricePaise"])
	play := func(vid, tok string) int {
		return e.req("POST", base+"/learning/videos/"+vid+"/play", tok, nil).Code
	}
	require.Equal(t, 200, play(gvid, w.Student1Tok), "a free course needs no payment")

	// Enrol and approve: the fee is fixed at ₹25 at approval.
	var en struct {
		ID string `json:"id"`
	}
	e.must(201, "POST", base+"/learning/courses/"+prem+"/enrolments", w.Student1Tok, map[string]string{}).json(&en)
	e.must(200, "POST", base+"/learning/enrolments/"+en.ID+"/approve", w.Teacher1Tok, map[string]string{})
	e.must(200, "PUT", base+"/learning/courses/"+prem, w.PrincipalTok, map[string]interface{}{"pricePaise": 9900})
	cv := e.must(200, "GET", base+"/learning/courses/"+prem, w.Student1Tok, nil).m()
	require.Equal(t, "PAYMENT_DUE", cv["access"])
	require.EqualValues(t, 2500, cv["enrolment"].(map[string]interface{})["amountPaise"], "price changes later do not change an approved fee")
	require.Equal(t, 403, play(prvid, w.Student1Tok))

	// The demo gateway (test only) takes the payment online.
	e.a.LearningService.SetPaymentGateway("demo")
	require.Equal(t, true, e.must(200, "GET", base+"/learning/courses/"+prem, w.Student1Tok, nil).m()["payOnline"])
	// Not by another student, a teacher, another school's parent, or the admin.
	require.Equal(t, 404, e.req("POST", base+"/learning/enrolments/"+en.ID+"/pay", w.Student2Tok, nil).Code)
	require.Equal(t, 404, e.req("POST", base+"/learning/enrolments/"+en.ID+"/pay", w.Student7Tok, nil).Code)
	require.True(t, forbiddenByRole(e.req("POST", base+"/learning/enrolments/"+en.ID+"/pay", w.Teacher1Tok, nil)))
	require.True(t, forbiddenByRole(e.req("POST", base+"/learning/enrolments/"+en.ID+"/pay", e.admin, nil)))
	require.Contains(t, []int{403, 404}, e.req("POST", "/v1/schools/"+other.SchoolID+"/learning/enrolments/"+en.ID+"/pay", other.Parent1Tok, nil).Code)
	require.Contains(t, []int{403, 404}, e.req("POST", base+"/learning/enrolments/"+en.ID+"/pay", other.Parent1Tok, nil).Code)
	// Their own parent pays.
	paid := e.must(200, "POST", base+"/learning/enrolments/"+en.ID+"/pay", w.Parent1Tok, nil).m()
	require.Equal(t, "DEMO", paid["paymentMode"])
	require.True(t, strings.HasPrefix(paid["receiptNo"].(string), "LC-"))
	e.must(409, "POST", base+"/learning/enrolments/"+en.ID+"/pay", w.Student1Tok, nil)
	require.Equal(t, 200, play(prvid, w.Student1Tok))
	require.Contains(t, e.inboxKinds(base, w.Student1Tok), model.NotifyEnrolmentDecided)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", ActionCoursePaidOnline, en.ID))
	require.ElementsMatch(t, []string{en.ID}, ids(e.must(200, "GET", base+"/learning/enrolments?status=PAID", w.AccountantTok, nil).list()))
	require.Empty(t, e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/learning/enrolments", other.AccountantTok, nil).list())

	// A withdrawal and a new approval do not charge twice.
	e.must(200, "POST", base+"/learning/enrolments/"+en.ID+"/revoke", w.PrincipalTok, map[string]string{"reason": "Testing a withdrawal."})
	e.must(201, "POST", base+"/learning/courses/"+prem+"/enrolments", w.Student1Tok, map[string]string{})
	e.must(200, "POST", base+"/learning/enrolments/"+en.ID+"/approve", w.PrincipalTok, map[string]string{})
	require.Equal(t, "APPROVED", e.must(200, "GET", base+"/learning/courses/"+prem, w.Student1Tok, nil).m()["access"])
}

// A certificate is issued automatically once every lesson of a course is
// watched to the end, with the student's name and the date; whoever may
// see the student may download it, nobody else.
func TestLearning_CompletionCertificate(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedLearning("LCE")
	other := e.seedLearning("LCE2")
	base := "/v1/schools/" + w.SchoolID

	cid, v1 := e.course(base, w.PrincipalTok, map[string]interface{}{"kind": "SYLLABUS", "gradeLevel": 10, "title": "Class 10 Physics", "subjectId": w.Science})
	v2 := e.must(201, "POST", base+"/learning/courses/"+cid+"/videos", w.PrincipalTok, map[string]interface{}{"title": "Lesson two", "durationSeconds": 100}).m()["id"].(string)
	require.Equal(t, 200, e.req("PUT", base+"/learning/videos/"+v2+"/file", w.PrincipalTok, fakeMP4(4096), "Content-Type", "video/mp4").Code)
	prog := func(vid string, body map[string]interface{}) {
		e.must(200, "POST", base+"/learning/videos/"+vid+"/progress", w.Student1Tok, body)
	}
	certs := func(tok string) []map[string]interface{} {
		return e.must(200, "GET", base+"/students/"+w.Student1+"/certificates", tok, nil).list()
	}

	// Not watched to the end: 90 of 100 seconds, or a bare "completed" flag
	// on a lesson whose length is known, does not complete it.
	prog(v1, map[string]interface{}{"positionSeconds": 90, "completed": true})
	prog(v2, map[string]interface{}{"positionSeconds": 100})
	require.Empty(t, certs(w.Student1Tok))
	require.Nil(t, e.must(200, "GET", base+"/learning/courses/"+cid, w.Student1Tok, nil).m()["certificateId"])
	// The last lesson played to the end: the certificate is issued.
	prog(v1, map[string]interface{}{"positionSeconds": 98})
	list := certs(w.Student1Tok)
	require.Len(t, list, 1)
	c := list[0]
	require.Equal(t, "Class 10 Physics", c["courseTitle"])
	require.NotEmpty(t, c["studentName"])
	require.NotEmpty(t, c["completedAt"])
	require.EqualValues(t, 2, c["lessons"])
	certID := c["id"].(string)
	require.Equal(t, certID, e.must(200, "GET", base+"/learning/courses/"+cid, w.Student1Tok, nil).m()["certificateId"])
	// Watching again issues no second one.
	prog(v2, map[string]interface{}{"positionSeconds": 100})
	require.Len(t, certs(w.Student1Tok), 1)
	require.Contains(t, e.inboxKinds(base, w.Parent1Tok), model.NotifyEnrolmentDecided)

	// The PDF: the student, their parent, their teacher, the principal, the admin.
	pdf := base + "/learning/certificates/" + certID + "/pdf"
	for _, tok := range []string{w.Student1Tok, w.Parent1Tok, w.Teacher1Tok, w.PrincipalTok, e.admin} {
		r := e.req("GET", pdf, tok, nil)
		require.Equal(t, 200, r.Code)
		require.Equal(t, "application/pdf", r.Header().Get("Content-Type"))
		require.True(t, strings.HasPrefix(r.Body.String(), "%PDF"))
		require.Contains(t, r.Body.String(), "Certificate of Completion")
		require.Contains(t, r.Body.String(), c["studentName"].(string))
	}
	// Not another student, another division's teacher, or another school.
	require.Equal(t, 404, e.req("GET", pdf, w.Student2Tok, nil).Code)
	require.Equal(t, 404, e.req("GET", pdf, w.Student7Tok, nil).Code)
	require.Contains(t, []int{403, 404}, e.req("GET", base+"/students/"+w.Student1+"/certificates", w.Student2Tok, nil).Code)
	require.Contains(t, []int{403, 404}, e.req("GET", pdf, other.PrincipalTok, nil).Code)
	require.Contains(t, []int{403, 404}, e.req("GET", "/v1/schools/"+other.SchoolID+"/learning/certificates/"+certID+"/pdf", other.PrincipalTok, nil).Code)
	require.Contains(t, []int{403, 404}, e.req("GET", base+"/students/"+w.Student1+"/certificates", other.Parent1Tok, nil).Code)
	require.True(t, forbiddenByRole(e.req("GET", pdf, w.AccountantTok, nil)))
}
