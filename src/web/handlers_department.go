package web

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/department"
	"vidhya-service/src/services/operations"
	"vidhya-service/src/util"
)

// requireHead lets ADMIN and PRINCIPAL act on any department of their
// school, and a TEACHER only on the department they head. Every other
// role never reaches a department route (RequireRoles).
func requireHead(ctx context.Context, a *app.App, schoolID, subjectID string) error {
	c := ClaimsFromContext(ctx)
	if c.Role != model.RoleTeacher {
		return nil
	}
	ok, err := a.Departments.IsHOD(ctx, schoolID, c.UserID, subjectID)
	if err != nil {
		return err
	}
	if !ok {
		return apperrors.WithMessage(apperrors.ErrForbidden, "only the head of this department may do this")
	}
	return nil
}

// requireMember refuses a teacher outside the department, and an HOD
// acting on their own record (their own leave or attendance goes to the
// principal).
func requireMember(ctx context.Context, a *app.App, schoolID, subjectID, userID string) error {
	c := ClaimsFromContext(ctx)
	if c.Role == model.RoleTeacher && c.UserID == userID {
		return apperrors.WithMessage(apperrors.ErrForbidden, "your own leave and attendance are reviewed by the principal")
	}
	in, err := a.Departments.InDepartment(ctx, schoolID, subjectID, userID)
	if err != nil {
		return err
	}
	if !in {
		return apperrors.WithMessage(apperrors.ErrForbidden, "this teacher is not in this department")
	}
	return nil
}

// handleListDepartments handles GET .../departments: every subject with its
// head and teachers for ADMIN and PRINCIPAL; for a teacher, only the
// departments they head (none for a teacher who heads none).
func handleListDepartments(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		headedBy := ""
		if c := ClaimsFromContext(r.Context()); c.Role == model.RoleTeacher {
			headedBy = c.UserID
		}
		deps, err := a.Departments.Departments(r.Context(), schoolID, headedBy)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, deps)
	}
}

// handleSetHOD handles PUT .../subjects/{subject_id}/hod.
func handleSetHOD(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		subjectID := mux.Vars(r)["subject_id"]
		var req department.SetHODRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		refs := []ref{refOf(repository.ResSubject, subjectID)}
		if req.TeacherID = strings.TrimSpace(req.TeacherID); req.TeacherID != "" {
			refs = append(refs, refOf(repository.ResTeacher, req.TeacherID))
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		d, err := a.Departments.SetHOD(r.Context(), schoolID, subjectID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		action := "HOD_APPOINTED"
		if req.TeacherID == "" {
			action = "HOD_REMOVED"
		}
		recordAudit(r, a, action, "subject", subjectID)
		util.WriteOK(w, d)
	}
}

// handleGetExpertise handles GET .../teachers/{teacher_id}/expertise.
func handleGetExpertise(a *app.App) http.HandlerFunc {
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
		out, err := a.Departments.Expertise(r.Context(), schoolID, id)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleSetExpertise handles PUT .../teachers/{teacher_id}/expertise.
func handleSetExpertise(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["teacher_id"]
		var req department.SetExpertiseRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		refs := []ref{refOf(repository.ResTeacher, id)}
		for _, s := range req.SubjectIDs {
			if s = strings.TrimSpace(s); s != "" {
				refs = append(refs, refOf(repository.ResSubject, s))
			}
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.Departments.SetExpertise(r.Context(), schoolID, id, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "TEACHER_EXPERTISE_SET", "teacher", id)
		util.WriteOK(w, out)
	}
}

// handleDepartmentAttendance handles GET .../departments/{subject_id}/teacher-attendance.
func handleDepartmentAttendance(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		subjectID := mux.Vars(r)["subject_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResSubject, subjectID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireHead(r.Context(), a, schoolID, subjectID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		// This month up to today, in India (how attendance dates are kept).
		to := daily.Today(time.Now())
		from := time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, time.UTC)
		q := r.URL.Query()
		if v := q.Get("from"); v != "" {
			if from, err = time.Parse("2006-01-02", v); err != nil {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "from must be YYYY-MM-DD"))
				return
			}
		}
		if v := q.Get("to"); v != "" {
			if to, err = time.Parse("2006-01-02", v); err != nil {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "to must be YYYY-MM-DD"))
				return
			}
		}
		if to.Before(from) || to.Sub(from) > 366*24*time.Hour {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "to must be on or after from, at most a year later"))
			return
		}
		rows, err := a.Departments.Attendance(r.Context(), schoolID, subjectID, from, to)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleDepartmentMarkAttendance handles POST .../departments/{subject_id}/teacher-attendance.
func handleDepartmentMarkAttendance(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		subjectID := mux.Vars(r)["subject_id"]
		var req operations.TeacherAttendanceRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResSubject, subjectID), refOf(repository.ResTeacher, req.TeacherUserID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireHead(r.Context(), a, schoolID, subjectID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireMember(r.Context(), a, schoolID, subjectID, req.TeacherUserID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		ta, err := a.OperationsService.MarkTeacherAttendance(r.Context(), schoolID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, ta)
	}
}

// handleDepartmentLeave handles GET .../departments/{subject_id}/leave-requests.
func handleDepartmentLeave(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		subjectID := mux.Vars(r)["subject_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResSubject, subjectID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireHead(r.Context(), a, schoolID, subjectID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var status *model.LeaveStatus
		if v := r.URL.Query().Get("status"); v != "" {
			s := model.LeaveStatus(v)
			status = &s
		}
		page := util.ParsePagination(r)
		rows, err := a.Departments.Leave(r.Context(), schoolID, subjectID, status, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		nameLeaveRequests(r.Context(), a, schoolID, rows)
		util.WriteOK(w, rows)
	}
}

// handleDepartmentReviewLeave handles POST
// .../departments/{subject_id}/leave-requests/{leave_id}/review: the HOD
// approves or rejects a department teacher's leave (never their own).
func handleDepartmentReviewLeave(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		subjectID, leaveID := mux.Vars(r)["subject_id"], mux.Vars(r)["leave_id"]
		var req operations.ReviewLeaveRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResSubject, subjectID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireHead(r.Context(), a, schoolID, subjectID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		owner, err := a.Departments.LeaveOwner(r.Context(), schoolID, leaveID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireMember(r.Context(), a, schoolID, subjectID, owner); err != nil {
			util.WriteError(w, r, err)
			return
		}
		lr, err := a.Departments.ReviewPending(r.Context(), schoolID, leaveID, ClaimsFromContext(r.Context()).UserID, req.Status)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "LEAVE_REVIEWED_BY_HOD", "leave_request", leaveID)
		util.WriteOK(w, lr)
	}
}
