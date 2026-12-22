package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/retention"
	"vidhya-service/src/util"
)

// handleStudentExit handles POST .../students/{student_id}/exit: the
// student left (Transfer Certificate issued, passed out, withdrawn). The
// login is switched off now; personal data is erased a year later.
func handleStudentExit(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, studentID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req retention.ExitRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.RetentionService.RecordStudentExit(r.Context(), schoolID, studentID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleUndoStudentExit handles DELETE .../students/{student_id}/exit: the
// student is re-admitted before their data was erased.
func handleUndoStudentExit(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, studentID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.RetentionService.UndoExit(r.Context(), schoolID, studentID, true); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}

// handleStaffExit handles POST .../users/{user_id}/exit for a teacher,
// accountant, STAFF user or (platform admin only) the principal.
func handleStaffExit(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		userID := mux.Vars(r)["user_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResUser, userID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if _, err := targetUser(r, a); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req retention.ExitRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.RetentionService.RecordStaffExit(r.Context(), schoolID, userID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleUndoStaffExit handles DELETE .../users/{user_id}/exit.
func handleUndoStaffExit(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		userID := mux.Vars(r)["user_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResUser, userID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if _, err := targetUser(r, a); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.RetentionService.UndoExit(r.Context(), schoolID, userID, false); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}

// handleListLeavers handles GET .../departures: who left and when their
// personal data will be erased.
func handleListLeavers(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.RetentionService.Leavers(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}
