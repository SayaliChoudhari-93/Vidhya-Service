package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/util"
)

// handleSchoolDashboard handles GET .../analytics/dashboard: school-wide
// totals for the office and for trustees (custom role with reports.read).
func handleSchoolDashboard(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		// A custom role (e.g. "Trustee") reaches the school-wide totals only
		// when it covers every division; one scoped to some divisions would
		// otherwise learn about divisions it does not cover.
		if caller(r).Role == model.RoleStaff && !staffScope(r.Context()).All {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden, "the school dashboard needs a custom role that covers all divisions"))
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
