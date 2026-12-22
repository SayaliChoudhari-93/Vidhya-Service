package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/settings"
	"vidhya-service/src/util"
)

func handleGetSettings(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		st, err := a.SettingsService.Get(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, st)
	}
}

func handleUpdateSettings(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req settings.UpdateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if req.ChildProtectionOfficerID != nil && *req.ChildProtectionOfficerID != "" {
			if err := checkProtectionOfficer(r, a, schoolID, *req.ChildProtectionOfficerID); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		st, err := a.SettingsService.Update(r.Context(), schoolID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "UPDATE_SETTINGS", "school", schoolID)
		util.WriteOK(w, st)
	}
}

// checkProtectionOfficer accepts a principal or teacher of the school as
// the designated child-protection officer.
func checkProtectionOfficer(r *http.Request, a *app.App, schoolID, userID string) error {
	if err := own(r.Context(), a, schoolID, refOf(repository.ResUser, userID)); err != nil {
		return err
	}
	u, err := a.UserRepo.GetByID(r.Context(), userID)
	if err != nil {
		return err
	}
	if !u.IsActive || (u.Role != model.RolePrincipal && u.Role != model.RoleTeacher) {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload,
			"the child-protection officer must be an active principal or teacher of the school")
	}
	return nil
}
