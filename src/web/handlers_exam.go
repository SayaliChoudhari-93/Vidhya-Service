package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/exam"
	"vidhya-service/src/util"
)

func handleCreateExam(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req exam.CreateExamRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, req.ClassID),
			refOf(repository.ResSubject, req.SubjectID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesClass(r.Context(), a, req.ClassID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		created, err := a.ExamService.CreateExam(r.Context(), schoolID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, created)
	}
}

// handleCreateStandardExam handles POST .../exams/standard: one exam for
// every division of a standard that teaches the subject, all or nothing.
func handleCreateStandardExam(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req exam.StandardExamRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if req.SubjectID == "" {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "subjectId is required"))
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResSubject, req.SubjectID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		res, err := a.ExamService.CreateStandardExam(r.Context(), schoolID, actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		for _, e := range res.Exams {
			recordAudit(r, a, "EXAM_CREATED_FOR_STANDARD", "exam", e.ID)
		}
		util.WriteCreated(w, res)
	}
}

func handleListClassExams(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		classID := mux.Vars(r)["class_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, classID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireClassVisible(r.Context(), a, classID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		exams, err := a.ExamService.ListExamsByClass(r.Context(), classID, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, exams)
	}
}

func handleGetExam(a *app.App) http.HandlerFunc {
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
		e, err := a.ExamService.GetExam(r.Context(), schoolID, mux.Vars(r)["exam_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, e)
	}
}

func handleDeleteExam(a *app.App) http.HandlerFunc {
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
		if err := a.ExamService.DeleteExam(r.Context(), schoolID, mux.Vars(r)["exam_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}

// handleRecordExamResult handles POST
// /v1/schools/{school_id}/exams/{exam_id}/results - records one student's
// marks for that exam.
func handleRecordExamResult(a *app.App) http.HandlerFunc {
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
		claims := ClaimsFromContext(r.Context())
		var req exam.RecordMarksRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, req.StudentID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireStudentsInExamClass(r.Context(), a, mux.Vars(r)["exam_id"], req.StudentID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		result, err := a.ExamService.RecordMarks(r.Context(), schoolID, mux.Vars(r)["exam_id"], claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, result)
	}
}

// handleRecordExamResultsBulk handles POST
// /v1/schools/{school_id}/exams/{exam_id}/results/bulk
func handleRecordExamResultsBulk(a *app.App) http.HandlerFunc {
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
		claims := ClaimsFromContext(r.Context())
		var req exam.BulkRecordMarksRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if len(req.Results) > 500 {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "at most 500 results per request"))
			return
		}
		refs := make([]ref, 0, len(req.Results))
		for _, res := range req.Results {
			refs = append(refs, refOf(repository.ResStudent, res.StudentID))
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		ids := make([]string, 0, len(req.Results))
		for _, res := range req.Results {
			ids = append(ids, res.StudentID)
		}
		if err := requireStudentsInExamClass(r.Context(), a, mux.Vars(r)["exam_id"], ids...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		results, err := a.ExamService.RecordMarksBulk(r.Context(), schoolID, mux.Vars(r)["exam_id"], claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, results)
	}
}

func handleListExamResults(a *app.App) http.HandlerFunc {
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
		results, err := a.ExamService.ListResultsForExam(r.Context(), schoolID, mux.Vars(r)["exam_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		nameExamResults(r.Context(), a, schoolID, results)
		util.WriteOK(w, results)
	}
}

// handleGetMarksheet handles GET
// /v1/schools/{school_id}/students/{student_id}/marksheet - the core
// "student marksheet" API.
func handleGetMarksheet(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}

		marksheet, err := a.ExamService.Marksheet(r.Context(), studentID, publishedOnly(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, marksheet)
	}
}
