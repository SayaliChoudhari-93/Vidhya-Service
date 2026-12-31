package web

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// The marks lock over HTTP: before publishing the teacher corrects freely;
// in the 10-day window a correction needs a reason, is audited with the old
// and new mark and reaches the student and parents; once final (day 10 or
// Finalise) no one, the principal and the admin included, changes a mark.
// Only the principal and the admin finalise or read the audit rows.
func TestMarksLock(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("MLK")
	other := e.seedSchool("MLK2")
	base := "/v1/schools/" + w.SchoolID
	results := base + "/exams/" + w.Exam1 + "/results"
	rec := e.must(201, "POST", results, w.Teacher1Tok, map[string]interface{}{"studentId": w.Student1, "marksObtained": 30}).m()
	resultID := rec["id"].(string)

	// Draft: no deadline, no reason needed; a changed mark is still audited.
	e.must(200, "PUT", results+"/"+resultID, w.Teacher1Tok, map[string]interface{}{"marksObtained": 32})
	changes := func() []model.AuditLog {
		var rows []model.AuditLog
		require.NoError(t, e.a.DB.Where("action = ?", ActionMarksChanged).Order("created_at").Find(&rows).Error)
		return rows
	}
	require.Len(t, changes(), 1)
	require.JSONEq(t, `{"marksObtained":30,"remarks":""}`, changes()[0].BeforeJSON)
	require.JSONEq(t, `{"marksObtained":32,"remarks":""}`, changes()[0].AfterJSON)
	require.Equal(t, w.Teacher1, *changes()[0].ActorID, "who changed it")

	// Finalise: principal and admin only, after publishing, own school.
	finalise := base + "/exams/" + w.Exam1 + "/finalise"
	for _, tok := range []string{w.Teacher1Tok, w.Student1Tok, w.Parent1Tok, w.AccountantTok} {
		require.True(t, forbiddenByRole(e.req("POST", finalise, tok, nil)))
	}
	require.Equal(t, http.StatusConflict, e.req("POST", finalise, w.PrincipalTok, nil).Code, "publish first")
	pub := e.must(200, "POST", base+"/exams/"+w.Exam1+"/publish", w.PrincipalTok, nil).m()
	require.Equal(t, model.MarksCorrection, pub["marksStage"])
	until, err := time.Parse(time.RFC3339Nano, pub["correctionUntil"].(string))
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(10*24*time.Hour), until, time.Minute, "10 days")

	// Window: a reason is required; the change is audited and told.
	require.Equal(t, http.StatusBadRequest, e.req("PUT", results+"/"+resultID, w.Teacher1Tok, map[string]interface{}{"marksObtained": 35}).Code)
	require.Equal(t, http.StatusBadRequest, e.req("DELETE", results+"/"+resultID, w.Teacher1Tok, nil).Code)
	require.Equal(t, http.StatusForbidden, e.req("PUT", results+"/"+resultID, w.Teacher2Tok, map[string]interface{}{"marksObtained": 50, "reason": "x"}).Code,
		"a teacher who does not teach the class")
	e.must(200, "PUT", results+"/"+resultID, w.Teacher1Tok, map[string]interface{}{"marksObtained": 35, "reason": "re-check: Q3 missed"})
	last := changes()[len(changes())-1]
	var det map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(last.Details), &det))
	require.Equal(t, "re-check: Q3 missed", det["reason"])
	require.Equal(t, model.MarksCorrection, det["stage"])
	require.EqualValues(t, 32, det["before"])
	require.EqualValues(t, 35, det["after"])
	require.Contains(t, e.inboxKinds(base, w.Parent1Tok), model.NotifyMarksCorrected)
	require.Contains(t, e.inboxKinds(base, w.Student1Tok), model.NotifyMarksCorrected)

	// Only the principal and the admin read those rows.
	seen := func(tok string) bool {
		for _, r := range e.must(200, "GET", base+"/audit-logs?action="+ActionMarksChanged, tok, nil).list() {
			if r["entityId"] == resultID {
				return true
			}
		}
		return false
	}
	require.True(t, seen(w.PrincipalTok))
	require.True(t, seen(e.admin))
	for _, tok := range []string{w.Teacher1Tok, w.Teacher2Tok, w.Student1Tok, w.Parent1Tok} {
		require.True(t, forbiddenByRole(e.req("GET", base+"/audit-logs", tok, nil)))
	}
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/audit-logs", other.PrincipalTok, nil).Code, "another school's principal")

	// Final: nothing changes, for anyone; it cannot be reopened.
	require.Equal(t, http.StatusNotFound, e.req("POST", "/v1/schools/"+other.SchoolID+"/exams/"+w.Exam1+"/finalise", other.PrincipalTok, nil).Code)
	fin := e.must(200, "POST", finalise, w.PrincipalTok, nil).m()
	require.Equal(t, model.MarksFinal, fin["marksStage"])
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ?", ActionMarksFinalised))
	for _, tok := range []string{w.Teacher1Tok, w.PrincipalTok, e.admin} {
		require.Equal(t, http.StatusConflict, e.req("PUT", results+"/"+resultID, tok, map[string]interface{}{"marksObtained": 40, "reason": "late"}).Code)
		require.Equal(t, http.StatusConflict, e.req("POST", results, tok, map[string]interface{}{"studentId": w.Student1, "marksObtained": 40, "reason": "late"}).Code)
		require.Equal(t, http.StatusConflict, e.req("DELETE", results+"/"+resultID+"?reason=late", tok, nil).Code)
	}
	for _, tok := range []string{w.PrincipalTok, e.admin} {
		require.Equal(t, http.StatusConflict, e.req("POST", base+"/exams/"+w.Exam1+"/unpublish", tok, nil).Code)
		require.Equal(t, http.StatusConflict, e.req("POST", finalise, tok, nil).Code)
	}
	var got model.ExamResult
	require.NoError(t, e.a.DB.Where("id = ?", resultID).First(&got).Error)
	require.EqualValues(t, 35, got.MarksObtained, "the final mark")
}
