package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/services/onboarding"
	"vidhya-service/src/util"
)

// handleOnboardSchool handles POST /v1/onboarding/schools (ADMIN only):
// provisions a whole school atomically and emails invitations.
func handleOnboardSchool(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req onboarding.Request
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		res, err := a.OnboardingService.Onboard(r.Context(), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		_ = a.AuditRecorder.Record(r.Context(), res.SchoolID, claims.UserID, "SCHOOL_ONBOARDED", "school",
			res.SchoolID, "", "", util.RequestIDFromContext(r.Context()))
		util.WriteCreated(w, res)
	}
}
