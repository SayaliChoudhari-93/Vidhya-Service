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
		if claims.Role == model.RoleTeacher {
			// A teacher sees a parent only through children they teach.
			mine := children[:0]
			for _, c := range children {
				ok, err := a.Tenant.TeacherTeachesStudent(r.Context(), claims.UserID, c.UserID)
				if err != nil {
					util.WriteError(w, r, err)
					return
				}
				if ok {
					mine = append(mine, c)
				}
			}
			if len(mine) == 0 {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden, "teachers may only view parents of students they teach"))
				return
			}
			children = mine
		}
		if err := limitStudentList(r, a, children); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, children)
	}
}
