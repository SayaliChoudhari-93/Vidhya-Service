package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/operations"
	"vidhya-service/src/util"
)

func handleUpsertTimetable(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req operations.TimetableSlotRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, req.ClassID),
			refOf(repository.ResSubject, req.SubjectID), refPtr(repository.ResTeacher, req.TeacherID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		slot, err := a.OperationsService.UpsertTimetableSlot(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, slot)
	}
}

func handleListTimetable(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, mux.Vars(r)["class_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireClassVisible(r.Context(), a, mux.Vars(r)["class_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		slots, err := a.OperationsService.ListTimetable(r.Context(), mux.Vars(r)["class_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, slots)
	}
}

func handleCreateHomework(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req operations.HomeworkRequest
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
		hw, err := a.OperationsService.CreateHomework(r.Context(), schoolID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, hw)
	}
}

func handleListHomework(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, mux.Vars(r)["class_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireClassVisible(r.Context(), a, mux.Vars(r)["class_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		hw, err := a.OperationsService.ListHomework(r.Context(), mux.Vars(r)["class_id"], page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, hw)
	}
}

func handleSubmitLeave(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req operations.LeaveRequestPayload
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := authorizeLeaveFor(r, a, schoolID, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		lr, err := a.OperationsService.SubmitLeave(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, lr)
	}
}

func handleListLeave(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var status *model.LeaveStatus
		if v := r.URL.Query().Get("status"); v != "" {
			s := model.LeaveStatus(v)
			status = &s
		}
		page := util.ParsePagination(r)
		rows, err := a.OperationsService.ListLeave(r.Context(), schoolID, status, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		nameLeaveRequests(r.Context(), a, schoolID, rows)
		util.WriteOK(w, rows)
	}
}

func handleReviewLeave(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req operations.ReviewLeaveRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		lr, err := a.OperationsService.ReviewLeave(r.Context(), schoolID, mux.Vars(r)["leave_id"], claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, lr)
	}
}

func handlePublishAnnouncement(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req operations.AnnouncementRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refPtr(repository.ResClass, req.ClassID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		ann, err := a.OperationsService.PublishAnnouncement(r.Context(), schoolID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, ann)
	}
}

func handleListAnnouncements(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		scope, err := visibleDivisions(r.Context(), a, ClaimsFromContext(r.Context()))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		classID, err := divisionFilter(r, scope)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		rows, err := a.OperationsService.ListAnnouncements(r.Context(), schoolID, classID, scope, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleMarkTeacherAttendance(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req operations.TeacherAttendanceRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResTeacher, req.TeacherUserID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		ta, err := a.OperationsService.MarkTeacherAttendance(r.Context(), schoolID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, ta)
	}
}

func handleListTeacherAttendance(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		q := r.URL.Query()
		rows, err := a.OperationsService.ListTeacherAttendance(r.Context(), schoolID, q.Get("from"), q.Get("to"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleRecordPromotion(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req operations.PromotionRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, req.StudentUserID),
			refPtr(repository.ResClass, req.FromClassID), refPtr(repository.ResClass, req.ToClassID),
			refPtr(repository.ResAcademicYear, req.FromAcademicYearID), refPtr(repository.ResAcademicYear, req.ToAcademicYearID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		p, err := a.OperationsService.RecordPromotion(r.Context(), schoolID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, p)
	}
}

// handleMoveStudents handles POST .../students/moves: re-divide students
// between divisions, all or nothing, with new roll numbers.
func handleMoveStudents(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req operations.BulkMoveRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if len(req.Moves) > operations.MaxBulkMoves {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "moves lists too many students"))
			return
		}
		refs := []ref{refPtr(repository.ResAcademicYear, req.FromAcademicYearID), refPtr(repository.ResAcademicYear, req.ToAcademicYearID)}
		classes := map[string]bool{}
		for _, m := range req.Moves {
			refs = append(refs, refOf(repository.ResStudent, m.StudentID))
			if !classes[m.ToClassID] {
				classes[m.ToClassID] = true
				refs = append(refs, refOf(repository.ResClass, m.ToClassID))
			}
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		res, err := a.OperationsService.MoveStudents(r.Context(), schoolID, actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		for _, m := range req.Moves {
			recordAudit(r, a, "STUDENT_MOVED", "student", m.StudentID)
		}
		util.WriteOK(w, res)
	}
}

func handlePromoteClass(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req operations.BulkPromotionRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if len(req.HoldBack) > 500 {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "holdBack lists too many students"))
			return
		}
		refs := []ref{refOf(repository.ResClass, req.FromClassID), refPtr(repository.ResClass, req.ToClassID),
			refPtr(repository.ResAcademicYear, req.FromAcademicYearID), refPtr(repository.ResAcademicYear, req.ToAcademicYearID)}
		for _, id := range req.HoldBack {
			refs = append(refs, refOf(repository.ResStudent, id))
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		res, err := a.OperationsService.PromoteClass(r.Context(), schoolID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "PROMOTE_CLASS", "class", req.FromClassID)
		util.WriteOK(w, res)
	}
}

func handleListPromotions(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		rows, err := a.OperationsService.ListPromotions(r.Context(), schoolID, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleBulkImportStudents(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		result, err := a.OperationsService.BulkImportStudents(r.Context(), schoolID, r.Body)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, result)
	}
}

// authorizeLeaveFor enforces who may file leave for whom: students and
// teachers only for themselves, parents only for a linked child, staff for
// any user of the school. userType is derived from the target's role.
func authorizeLeaveFor(r *http.Request, a *app.App, schoolID string, req *operations.LeaveRequestPayload) error {
	claims := ClaimsFromContext(r.Context())
	if req.UserID == "" {
		req.UserID = claims.UserID
	}
	switch claims.Role {
	case model.RoleStudent, model.RoleTeacher:
		if req.UserID != claims.UserID {
			return apperrors.WithMessage(apperrors.ErrForbidden, "you may only request leave for yourself")
		}
	case model.RoleParent:
		if err := CanAccessStudent(r.Context(), a, claims, req.UserID); err != nil {
			return err
		}
	}
	target, err := a.UserRepo.GetByID(r.Context(), req.UserID)
	if err != nil || target.SchoolID == nil || *target.SchoolID != schoolID {
		return apperrors.WithMessage(apperrors.ErrNotFound, "user not found")
	}
	// The leave register is kept for students and teachers (the table
	// allows only those): say so, rather than fail on the constraint.
	if target.Role != model.RoleStudent && target.Role != model.RoleTeacher {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "leave is recorded for students and teachers only")
	}
	req.UserType = string(target.Role)
	return nil
}

// handleClassLeave handles GET .../me/class-leave-requests: the leave
// requests of the students in the divisions the teacher is class teacher of.
func handleClassLeave(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var status *model.LeaveStatus
		if v := r.URL.Query().Get("status"); v != "" {
			s := model.LeaveStatus(v)
			status = &s
		}
		page := util.ParsePagination(r)
		rows, err := a.OperationsService.ListClassLeave(r.Context(), schoolID, ClaimsFromContext(r.Context()).UserID, status, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		nameLeaveRequests(r.Context(), a, schoolID, rows)
		util.WriteOK(w, rows)
	}
}

// handleReviewClassLeave handles POST
// .../me/class-leave-requests/{leave_id}/review: the class teacher approves
// or rejects a student's leave; approved days read LEAVE in the register.
func handleReviewClassLeave(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req operations.ReviewLeaveRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		lr, err := a.OperationsService.ReviewClassLeave(r.Context(), schoolID, mux.Vars(r)["leave_id"], ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, lr)
	}
}
