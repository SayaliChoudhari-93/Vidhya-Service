package web

import (
	"net/http"
	"strconv"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/schoolview"
	"vidhya-service/src/util"
)

// handleUpdateTimetableSlot handles PUT .../timetable/{slot_id}.
func handleUpdateTimetableSlot(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req schoolview.SlotUpdate
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var refs []ref
		if req.SubjectID != nil && *req.SubjectID != "" {
			refs = append(refs, refOf(repository.ResSubject, *req.SubjectID))
		}
		if req.TeacherID != nil && *req.TeacherID != "" {
			refs = append(refs, refOf(repository.ResTeacher, *req.TeacherID))
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		slot, err := a.SchoolView.UpdateSlot(r.Context(), schoolID, mux.Vars(r)["slot_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "TIMETABLE_PERIOD_UPDATED", "timetable_slot", slot.ID)
		util.WriteOK(w, slot)
	}
}

// handleDeleteTimetableSlot handles DELETE .../timetable/{slot_id}.
func handleDeleteTimetableSlot(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["slot_id"]
		if err := a.SchoolView.DeleteSlot(r.Context(), schoolID, mux.Vars(r)["slot_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "TIMETABLE_PERIOD_DELETED", "timetable_slot", id)
		util.WriteNoContent(w)
	}
}

// handleSchoolTimetable handles GET .../timetable?dayOfWeek=&teacherId=.
func handleSchoolTimetable(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		q := r.URL.Query()
		day := -1
		if v := q.Get("dayOfWeek"); v != "" {
			if day, err = strconv.Atoi(v); err != nil || day < 0 || day > 6 {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "dayOfWeek must be 0 (Sunday) to 6 (Saturday)"))
				return
			}
		}
		teacherID := q.Get("teacherId")
		if teacherID != "" {
			if err := own(r.Context(), a, schoolID, refOf(repository.ResTeacher, teacherID)); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		rows, err := a.SchoolView.SchoolTimetable(r.Context(), schoolID, day, teacherID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleSchoolExams handles GET .../exams?from=&to=&classId=.
func handleSchoolExams(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		q := r.URL.Query()
		from, err := schoolview.ParseDate("from", q.Get("from"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		to, err := schoolview.ParseDate("to", q.Get("to"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		classID := q.Get("classId")
		if classID != "" {
			if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, classID)); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		page := util.ParsePagination(r)
		rows, err := a.SchoolView.SchoolExams(r.Context(), schoolID, from, to, classID, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleAttendanceRegister handles GET .../classes/{class_id}/
// attendance-register?month=YYYY-MM.
func handleAttendanceRegister(a *app.App) http.HandlerFunc {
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
		month := r.URL.Query().Get("month")
		if month == "" {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "month query parameter is required (YYYY-MM)"))
			return
		}
		reg, err := a.SchoolView.MonthlyRegister(r.Context(), schoolID, classID, month)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, reg)
	}
}

// handleSchoolTrends handles GET .../analytics/trends?months=.
func handleSchoolTrends(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		// As for the dashboard: school-wide figures only for a custom role
		// that covers every division.
		if caller(r).Role == model.RoleStaff && !staffScope(r.Context()).All {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden, "school trends need a custom role that covers all divisions"))
			return
		}
		months := 6
		if v := r.URL.Query().Get("months"); v != "" {
			if months, err = strconv.Atoi(v); err != nil {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "months must be 1 to 12"))
				return
			}
		}
		rows, err := a.SchoolView.Trends(r.Context(), schoolID, months)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}
