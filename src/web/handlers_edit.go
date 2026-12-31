package web

// Edit (PUT) and delete endpoints for records that could previously only be
// created: teachers, exams, exam results, parent links, holidays, terms,
// homework, announcements and fee items.
//
// Every handler: resolveSchoolID first; then proves each path ID belongs to
// the school (own(...), or a service call that filters by schoolID and
// answers 404); teachers are limited to classes they teach. Deletes and
// changes to marks, exams and fees are written to the audit log.

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/calendar"
	"vidhya-service/src/services/exam"
	"vidhya-service/src/services/fees"
	"vidhya-service/src/services/operations"
	"vidhya-service/src/services/teacher"
	"vidhya-service/src/util"
)

// ---------------------------------------------------------------- teachers ---

func handleUpdateTeacher(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["teacher_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResTeacher, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req teacher.UpdateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		view, err := a.TeacherService.Update(r.Context(), schoolID, id, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "TEACHER_UPDATED", "teacher", id)
		util.WriteOK(w, view)
	}
}

// ------------------------------------------------------------------- exams ---

func handleUpdateExam(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesExam(r.Context(), a, mux.Vars(r)["exam_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req exam.UpdateExamRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		updated, err := a.ExamService.UpdateExam(r.Context(), schoolID, mux.Vars(r)["exam_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "EXAM_UPDATED", "exam", updated.ID)
		util.WriteOK(w, updated)
	}
}

func handleUpdateExamResult(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		vars := mux.Vars(r)
		if err := requireTeachesExam(r.Context(), a, vars["exam_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req exam.UpdateResultRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		res, err := a.ExamService.UpdateResult(r.Context(), schoolID, vars["exam_id"], vars["result_id"],
			ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "EXAM_RESULT_UPDATED", "exam_result", res.ID)
		util.WriteOK(w, res)
	}
}

func handleDeleteExamResult(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		vars := mux.Vars(r)
		if err := requireTeachesExam(r.Context(), a, vars["exam_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.ExamService.DeleteResult(r.Context(), schoolID, vars["exam_id"], vars["result_id"], r.URL.Query().Get("reason")); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "EXAM_RESULT_DELETED", "exam_result", vars["result_id"])
		util.WriteNoContent(w)
	}
}

// ------------------------------------------------------------- parent links ---

func handleUnlinkParentChild(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		vars := mux.Vars(r)
		if err := own(r.Context(), a, schoolID, refOf(repository.ResParent, vars["parent_id"]),
			refOf(repository.ResStudent, vars["student_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.ParentService.UnlinkChild(r.Context(), schoolID, vars["parent_id"], vars["student_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		// entity_id holds one id (VARCHAR 64); the parent goes in before_json.
		before, _ := json.Marshal(map[string]string{"parentUserId": vars["parent_id"], "studentUserId": vars["student_id"]})
		_ = a.AuditRecorder.Record(r.Context(), schoolID, ClaimsFromContext(r.Context()).UserID, "PARENT_UNLINKED",
			"student", vars["student_id"], string(before), "", util.RequestIDFromContext(r.Context()))
		util.WriteNoContent(w)
	}
}

// ---------------------------------------------------------------- calendar ---

func handleUpdateHoliday(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req calendar.UpdateHolidayRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refPtr(repository.ResAcademicYear, req.AcademicYearID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		h, err := a.CalendarService.UpdateHoliday(r.Context(), schoolID, mux.Vars(r)["holiday_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, h)
	}
}

func handleDeleteHoliday(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.CalendarService.DeleteHoliday(r.Context(), schoolID, mux.Vars(r)["holiday_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "HOLIDAY_DELETED", "holiday", mux.Vars(r)["holiday_id"])
		util.WriteNoContent(w)
	}
}

func handleUpdateTerm(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		vars := mux.Vars(r)
		if err := own(r.Context(), a, schoolID, refOf(repository.ResAcademicYear, vars["year_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req calendar.UpdateTermRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		term, err := a.CalendarService.UpdateTerm(r.Context(), schoolID, vars["year_id"], vars["term_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, term)
	}
}

func handleDeleteTerm(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		vars := mux.Vars(r)
		if err := own(r.Context(), a, schoolID, refOf(repository.ResAcademicYear, vars["year_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.CalendarService.DeleteTerm(r.Context(), schoolID, vars["year_id"], vars["term_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "TERM_DELETED", "term", vars["term_id"])
		util.WriteNoContent(w)
	}
}

// ---------------------------------------------------------------- homework ---

func handleUpdateHomework(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		hw, err := a.OperationsService.GetHomework(r.Context(), schoolID, mux.Vars(r)["homework_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesClass(r.Context(), a, hw.ClassID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req operations.UpdateHomeworkRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refPtr(repository.ResSubject, req.SubjectID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		updated, err := a.OperationsService.UpdateHomework(r.Context(), schoolID, hw.ID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, updated)
	}
}

func handleDeleteHomework(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		hw, err := a.OperationsService.GetHomework(r.Context(), schoolID, mux.Vars(r)["homework_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesClass(r.Context(), a, hw.ClassID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.OperationsService.DeleteHomework(r.Context(), schoolID, hw.ID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "HOMEWORK_DELETED", "homework", hw.ID)
		util.WriteNoContent(w)
	}
}

// ----------------------------------------------------------- announcements ---

func handleUpdateAnnouncement(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req operations.UpdateAnnouncementRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		ann, err := a.OperationsService.UpdateAnnouncement(r.Context(), schoolID, mux.Vars(r)["announcement_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ANNOUNCEMENT_UPDATED", "announcement", ann.ID)
		util.WriteOK(w, ann)
	}
}

func handleDeleteAnnouncement(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.OperationsService.DeleteAnnouncement(r.Context(), schoolID, mux.Vars(r)["announcement_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ANNOUNCEMENT_DELETED", "announcement", mux.Vars(r)["announcement_id"])
		util.WriteNoContent(w)
	}
}

// ---------------------------------------------------------------- fee items ---

func handleUpdateFeeItem(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.UpdateFeeItemRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		item, err := a.FeesService.UpdateFeeItem(r.Context(), schoolID, mux.Vars(r)["fee_item_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "FEE_ITEM_UPDATED", "fee_item", item.ID)
		util.WriteOK(w, item)
	}
}

func handleDeleteFeeItem(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.FeesService.DeleteFeeItem(r.Context(), schoolID, mux.Vars(r)["fee_item_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "FEE_ITEM_DELETED", "fee_item", mux.Vars(r)["fee_item_id"])
		util.WriteNoContent(w)
	}
}
