package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/util"
)

func handleSchoolDashboard(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		stats, err := a.AnalyticsService.SchoolDashboard(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, stats)
	}
}
