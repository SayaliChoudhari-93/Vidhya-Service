package web

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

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
