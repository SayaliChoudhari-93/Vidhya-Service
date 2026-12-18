package web

import (
	"net/http"

	"vidhya-service/src/app"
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
		st, err := a.SettingsService.Update(r.Context(), schoolID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "UPDATE_SETTINGS", "school", schoolID)
		util.WriteOK(w, st)
	}
}
