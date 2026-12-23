package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/familyconcern"
	"vidhya-service/src/util"
)

// Family concerns: a two-way thread about one child between the child's
// parents and the school. Who may see which concern is decided in
// services/familyconcern; a concern the caller may not see is 404.

func concernViewer(r *http.Request) familyconcern.Viewer {
	c := ClaimsFromContext(r.Context())
	return familyconcern.Viewer{UserID: c.UserID, Role: c.Role}
}

// handleRaiseFamilyConcern handles POST .../students/{student_id}/family-concerns.
func handleRaiseFamilyConcern(a *app.App) http.HandlerFunc {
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
		var req familyconcern.RaiseRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.FamilyConcernService.Raise(r.Context(), schoolID, studentID, concernViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, c)
	}
}

// handleListFamilyConcerns handles GET .../family-concerns?status=&studentId=.
func handleListFamilyConcerns(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := r.URL.Query().Get("studentId")
		if studentID != "" {
			if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, studentID)); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		list, err := a.FamilyConcernService.List(r.Context(), schoolID, concernViewer(r), r.URL.Query().Get("status"), studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, list)
	}
}

// handleGetFamilyConcern handles GET .../family-concerns/{family_concern_id}. The
// messages are about a child, so the read is audited.
func handleGetFamilyConcern(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["family_concern_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResFamilyConcern, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.FamilyConcernService.Get(r.Context(), schoolID, id, concernViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordRead(r, a, "family_concern", id, sensitiveRead{Fields: []string{"familyConcern"}, StudentIDs: []string{c.StudentUserID}, Count: 1})
		util.WriteOK(w, c)
	}
}

// handleReplyFamilyConcern handles POST .../family-concerns/{family_concern_id}/messages.
func handleReplyFamilyConcern(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["family_concern_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResFamilyConcern, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req familyconcern.MessageRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.FamilyConcernService.Reply(r.Context(), schoolID, id, concernViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, c)
	}
}

// handleCloseFamilyConcern handles POST .../family-concerns/{family_concern_id}/close.
func handleCloseFamilyConcern(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["family_concern_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResFamilyConcern, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req familyconcern.MessageRequest
		if r.ContentLength != 0 {
			if err := util.DecodeJSON(r, &req); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		c, err := a.FamilyConcernService.Close(r.Context(), schoolID, id, concernViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, c)
	}
}
