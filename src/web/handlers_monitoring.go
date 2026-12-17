package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/util"
)

func handleSchoolAlerts(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		day, err := queryDate(r, "date", today())
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.MonitoringService.SchoolAlerts(r.Context(), schoolID, day)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

func handlePlatformHealth(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := a.MonitoringService.PlatformHealth(r.Context())
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}
