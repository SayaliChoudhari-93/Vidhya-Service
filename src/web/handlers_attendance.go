package web

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/metrics"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/attendance"
	"vidhya-service/src/util"
)

// handleMarkAttendance handles POST /v1/schools/{school_id}/attendance - the
// core "fill attendance" API for a single student.
func handleMarkAttendance(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req attendance.MarkRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, req.StudentID),
			refOf(repository.ResClass, req.ClassID), refPtr(repository.ResSubject, req.SubjectID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesClass(r.Context(), a, req.ClassID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireStudentsInClass(r.Context(), a, req.ClassID, req.StudentID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		req.AnyDate = mayChangeAnyDate(claims)
		record, err := a.AttendanceService.Mark(r.Context(), schoolID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, record)
	}
}

// handleMarkAttendanceBulk handles POST /v1/schools/{school_id}/attendance/bulk
// - lets a teacher take a whole class's attendance in one call.
func handleMarkAttendanceBulk(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req attendance.BulkMarkRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if len(req.Entries) > 500 {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "at most 500 entries per request"))
			return
		}
		refs := []ref{refOf(repository.ResClass, req.ClassID), refPtr(repository.ResSubject, req.SubjectID)}
		for _, e := range req.Entries {
			refs = append(refs, refOf(repository.ResStudent, e.StudentID))
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesClass(r.Context(), a, req.ClassID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		ids := make([]string, 0, len(req.Entries))
		for _, e := range req.Entries {
			ids = append(ids, e.StudentID)
		}
		if err := requireStudentsInClass(r.Context(), a, req.ClassID, ids...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		metrics.Global().IncBulkAttendance()
		req.AnyDate = mayChangeAnyDate(claims)
		records, err := a.AttendanceService.MarkBulk(r.Context(), schoolID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, records)
	}
}

// handleGetStudentAttendance handles GET
// /v1/schools/{school_id}/students/{student_id}/attendance?from=&to=
func handleGetStudentAttendance(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}

		q := r.URL.Query()
		rows, err := a.AttendanceService.ListForStudent(r.Context(), studentID, q.Get("from"), q.Get("to"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleGetStudentAttendanceSummary handles GET
// /v1/schools/{school_id}/students/{student_id}/attendance/summary?from=&to=
func handleGetStudentAttendanceSummary(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}

		q := r.URL.Query()
		summary, err := a.AttendanceService.Summary(r.Context(), studentID, q.Get("from"), q.Get("to"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, summary)
	}
}

// handleGetClassAttendance handles GET
// /v1/schools/{school_id}/classes/{class_id}/attendance?date=YYYY-MM-DD
func handleGetClassAttendance(a *app.App) http.HandlerFunc {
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
		if err := requireTeachesClass(r.Context(), a, classID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		date := r.URL.Query().Get("date")
		if date == "" {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "date query parameter is required (YYYY-MM-DD)"))
			return
		}
		rows, err := a.AttendanceService.ListForClassOnDate(r.Context(), classID, date)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleDeleteAttendance(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		attendanceID := mux.Vars(r)["attendance_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResAttendance, attendanceID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if claims := ClaimsFromContext(r.Context()); claims.Role == model.RoleTeacher || claims.Role == model.RoleStaff {
			classID, err := a.Tenant.ClassOfAttendance(r.Context(), attendanceID)
			if err != nil {
				util.WriteError(w, r, err)
				return
			}
			if err := requireTeachesClass(r.Context(), a, classID); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		if err := a.AttendanceService.Delete(r.Context(), attendanceID, mayChangeAnyDate(ClaimsFromContext(r.Context()))); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}

// ActionAttendanceChanged records a change to a student's attendance that
// was already entered (or its deletion), with the old and new status.
const ActionAttendanceChanged = "ATTENDANCE_CHANGED"

// mayChangeAnyDate: the principal and the admin correct any date; teachers
// and staff only today and the 3 days before (attendance.EditWindowDays).
func mayChangeAnyDate(c *util.Claims) bool {
	return c != nil && (c.Role == model.RolePrincipal || c.Role == model.RoleAdmin)
}

// attendanceChangeAuditor writes an ATTENDANCE_CHANGED audit row (seen by
// the principal and the admin only) for each change.
func attendanceChangeAuditor(a *app.App) attendance.ChangeLog {
	return func(ctx context.Context, c attendance.Change) {
		status := func(s string) string {
			if s == "" {
				return ""
			}
			raw, _ := json.Marshal(map[string]string{"status": s})
			return string(raw)
		}
		det, _ := json.Marshal(c)
		school := c.SchoolID
		row := &model.AuditLog{
			SchoolID: &school, Action: ActionAttendanceChanged, EntityType: "attendance", EntityID: c.RecordID,
			BeforeJSON: status(c.Before), AfterJSON: status(c.After),
			RequestID: util.RequestIDFromContext(ctx), Outcome: OutcomeSuccess, Details: string(det),
		}
		if claims := ClaimsFromContext(ctx); claims != nil {
			actor := claims.UserID
			row.ActorID, row.ActorRole = &actor, string(claims.Role)
		}
		_ = a.AuditRecorder.RecordEntry(context.WithoutCancel(ctx), row)
	}
}
