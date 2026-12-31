package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func TestPublishResultsAndReportCard(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("RES")
	other := e.seedSchool("RES2")
	base := "/v1/schools/" + w.SchoolID
	e.must(201, "POST", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, map[string]interface{}{"studentId": w.Student1, "marksObtained": 42})

	entries := func(tok string) int {
		var ms model.Marksheet
		e.must(200, "GET", base+"/students/"+w.Student1+"/marksheet", tok, nil).json(&ms)
		return len(ms.Entries)
	}
	require.Zero(t, entries(w.Student1Tok), "hidden until published")
	require.Zero(t, entries(w.Parent1Tok))
	require.Equal(t, 1, entries(w.Teacher1Tok))
	csv := e.must(200, "GET", base+"/students/"+w.Student1+"/marks/export.csv", w.Parent1Tok, nil).Body.String()
	require.NotContains(t, csv, w.Exam1)

	publish := base + "/exams/" + w.Exam1 + "/publish"
	require.Equal(t, http.StatusForbidden, e.req("POST", publish, w.Teacher1Tok, nil).Code, "the principal publishes")
	require.Equal(t, http.StatusNotFound, e.req("POST", "/v1/schools/"+other.SchoolID+"/exams/"+w.Exam1+"/publish", other.PrincipalTok, nil).Code)
	e.must(200, "POST", publish, w.PrincipalTok, nil)
	require.Equal(t, http.StatusConflict, e.req("POST", publish, w.PrincipalTok, nil).Code)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ?", "EXAM_RESULTS_PUBLISHED"))
	require.Equal(t, 1, entries(w.Student1Tok))
	require.Equal(t, 1, entries(w.Parent1Tok))

	r := e.req("POST", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, map[string]interface{}{"studentId": w.Student1, "marksObtained": 50})
	require.Equal(t, http.StatusBadRequest, r.Code, "after publishing a correction needs a reason")
	e.must(200, "POST", base+"/exams/"+w.Exam1+"/unpublish", w.PrincipalTok, nil)
	e.must(201, "POST", base+"/exams/"+w.Exam1+"/results", w.Teacher1Tok, map[string]interface{}{"studentId": w.Student1, "marksObtained": 45, "reason": "totalling error"})
	e.must(200, "POST", publish, w.PrincipalTok, nil)

	// Remarks: staff, or a teacher of the student's class.
	year := e.yearOf(w)
	remarks := base + "/students/" + w.Student1 + "/remarks?academicYearId=" + year
	body := map[string]string{"remark": "Works hard; should read more."}
	require.Equal(t, http.StatusForbidden, e.req("PUT", remarks, w.Teacher2Tok, body).Code, "Teacher2 does not teach Class1")
	require.Equal(t, http.StatusForbidden, e.req("PUT", remarks, w.Parent1Tok, body).Code)
	require.Equal(t, http.StatusForbidden, e.req("PUT", remarks, w.AccountantTok, body).Code)
	require.Equal(t, http.StatusBadRequest, e.req("PUT", base+"/students/"+w.Student1+"/remarks", w.Teacher1Tok, body).Code, "year required")
	require.Equal(t, http.StatusNotFound, e.req("PUT", base+"/students/"+w.Student1+"/remarks?academicYearId="+e.yearOf(other), w.Teacher1Tok, body).Code)
	e.must(200, "PUT", remarks, w.Teacher1Tok, body)

	rc := e.must(200, "GET", base+"/students/"+w.Student1+"/marksheet/report", w.Parent1Tok, nil).m()
	require.Equal(t, "Works hard; should read more.", rc["remark"])
	require.EqualValues(t, 90, rc["percent"])
	require.Equal(t, true, rc["publishedOnly"])
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/students/"+w.Student1+"/marksheet/report", w.Student2Tok, nil).Code)
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/students/"+w.Student1+"/marksheet/report", w.AccountantTok, nil).Code)

	pdf := e.must(200, "GET", base+"/students/"+w.Student1+"/marksheet/pdf", w.Parent1Tok, nil)
	require.Equal(t, "application/pdf", pdf.Header().Get("Content-Type"))
	require.True(t, strings.HasPrefix(pdf.Body.String(), "%PDF-1.4"))
	require.Contains(t, pdf.Body.String(), "(Works hard; should read more.)")
}

func TestReceiptPDFOverHTTP(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("RPDF")
	base := "/v1/schools/" + w.SchoolID
	var pay model.FeePayment
	e.must(201, "POST", base+"/students/"+w.Student1+"/payments", w.AccountantTok, map[string]interface{}{"amount": 2500}).json(&pay)
	r := e.must(200, "GET", base+"/payments/"+pay.ID+"/receipt.pdf", w.Parent1Tok, nil)
	require.Equal(t, "application/pdf", r.Header().Get("Content-Type"))
	require.Contains(t, r.Body.String(), "(No. RCPT-000001)")
	require.Contains(t, r.Body.String(), "(2,500.00)")
	require.Equal(t, http.StatusNotFound, e.req("GET", base+"/payments/"+pay.ID+"/receipt.pdf", w.Student2Tok, nil).Code)
}
