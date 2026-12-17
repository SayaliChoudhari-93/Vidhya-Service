package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/services/exam"
	"vidhya-service/src/util"
)

// publishedOnly is true for callers who may see only published results.
func publishedOnly(r *http.Request) bool {
	c := ClaimsFromContext(r.Context())
	return c == nil || c.Role == model.RoleStudent || c.Role == model.RoleParent
}

// handlePublishExam handles POST .../exams/{exam_id}/publish and
// .../unpublish.
func handlePublishExam(a *app.App, publish bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var e *model.Exam
		action := "EXAM_RESULTS_PUBLISHED"
		if publish {
			e, err = a.ExamService.Publish(r.Context(), schoolID, mux.Vars(r)["exam_id"], actorID(r))
		} else {
			action = "EXAM_RESULTS_UNPUBLISHED"
			e, err = a.ExamService.Unpublish(r.Context(), schoolID, mux.Vars(r)["exam_id"])
		}
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, action, "exam", e.ID)
		util.WriteOK(w, e)
	}
}

// handleSaveRemark handles PUT .../students/{student_id}/remarks: staff, or
// a teacher of the student's class.
func handleSaveRemark(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		yearID, err := yearParam(r, a, schoolID, true)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		classID, err := a.Tenant.ClassOfStudent(r.Context(), studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesClass(r.Context(), a, classID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req exam.RemarkRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		m, err := a.ExamService.SaveRemark(r.Context(), schoolID, studentID, yearID, actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "REPORT_CARD_REMARK_SAVED", "report_card_remark", m.ID)
		util.WriteOK(w, m)
	}
}
