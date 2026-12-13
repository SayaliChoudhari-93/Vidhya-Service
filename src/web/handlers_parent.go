package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/parent"
	"vidhya-service/src/util"
)

func handleCreateParent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req parent.CreateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		created, err := a.ParentService.Create(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, created)
	}
}

func handleLinkParentChild(a *app.App) http.HandlerFunc {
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
		if err := a.ParentService.LinkChild(r.Context(), schoolID, vars["parent_id"], vars["student_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, map[string]string{"status": "linked"})
	}
}

func handleListParentChildren(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		parentID := mux.Vars(r)["parent_id"]
		if claims.Role == model.RoleParent && claims.UserID != parentID {
			util.WriteError(w, r, apperrors.ErrForbidden)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResParent, parentID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		children, err := a.ParentService.ListChildren(r.Context(), schoolID, parentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, children)
	}
}
