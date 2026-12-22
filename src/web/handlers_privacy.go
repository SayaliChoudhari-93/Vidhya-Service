package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/privacy"
	"vidhya-service/src/util"
)

// Privacy notices, grievances and data-rights requests, and breach
// incidents (DATA-10, DATA-11; docs/architecture/legal-compliance.md).

// handlePublishPrivacyNotice handles POST .../privacy-notices: a new
// version of the notice, in English and any other languages.
func handlePublishPrivacyNotice(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		g, err := a.PrivacyService.Grievance(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if g.Name == "" || g.Email == "" {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrConflict,
				"set the grievance officer's name and email in the school settings first: the notice must say how to reach them"))
			return
		}
		var req privacy.PublishNoticeRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.PrivacyService.PublishNotice(r.Context(), schoolID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, v)
	}
}

// handleListPrivacyNotices handles GET .../privacy-notices: every version.
func handleListPrivacyNotices(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.PrivacyService.Notices(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleCurrentPrivacyNotice handles GET .../privacy-notice?language=hi:
// the notice every signed-in user can read, with the grievance contact.
func handleCurrentPrivacyNotice(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		n, err := a.PrivacyService.CurrentNotice(r.Context(), schoolID, r.URL.Query().Get("language"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, n)
	}
}

// handleSubmitDataRequest handles POST .../data-requests. Anyone signed in
// may complain or ask about their own data; a parent may also act for a
// child (subjectUserId), as the DPDP Act lets parents exercise a child's
// rights.
func handleSubmitDataRequest(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req privacy.SubmitRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		subject := claims.UserID
		if req.SubjectUserID != "" && req.SubjectUserID != claims.UserID {
			if claims.Role != model.RoleParent {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden,
					"you may make a request about your own data; a parent may also make one for a child"))
				return
			}
			if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, req.SubjectUserID)); err != nil {
				util.WriteError(w, r, err)
				return
			}
			if err := CanAccessStudent(r.Context(), a, claims, req.SubjectUserID); err != nil {
				util.WriteError(w, r, err)
				return
			}
			subject = req.SubjectUserID
		} else if claims.SchoolID != schoolID {
			// A platform ADMIN has no data in the school to ask about.
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden, "you are not a member of this school"))
			return
		}
		d, err := a.PrivacyService.Submit(r.Context(), schoolID, claims.UserID, claims.Role, subject, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, d)
	}
}

// handleListDataRequests handles GET .../data-requests?status=&open=true:
// the office's queue, oldest due first, with overdue ones flagged.
func handleListDataRequests(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		q := r.URL.Query()
		rows, err := a.PrivacyService.Requests(r.Context(), schoolID,
			privacy.RequestFilter{Status: q.Get("status"), OpenOnly: q.Get("open") == "true"})
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleMyDataRequests handles GET .../me/data-requests.
func handleMyDataRequests(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.PrivacyService.Requests(r.Context(), schoolID,
			privacy.RequestFilter{RequesterID: ClaimsFromContext(r.Context()).UserID})
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleGetDataRequest handles GET .../data-requests/{request_id}: the
// office sees any; others only their own.
func handleGetDataRequest(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		d, err := a.PrivacyService.Request(r.Context(), schoolID, mux.Vars(r)["request_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		if !isOffice(claims.Role) && (d.RequesterID == nil || *d.RequesterID != claims.UserID) {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrNotFound, "request not found"))
			return
		}
		util.WriteOK(w, d)
	}
}

// handleUpdateDataRequest handles POST .../data-requests/{request_id}/status.
func handleUpdateDataRequest(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req privacy.UpdateRequestStatus
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		d, err := a.PrivacyService.UpdateRequest(r.Context(), schoolID, mux.Vars(r)["request_id"], ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, d)
	}
}

func isOffice(role model.Role) bool { return role == model.RoleAdmin || role == model.RolePrincipal }

// handleCreateIncident handles POST .../security-incidents.
func handleCreateIncident(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req privacy.IncidentRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.PrivacyService.CreateIncident(r.Context(), schoolID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, v)
	}
}

// handleListIncidents handles GET .../security-incidents.
func handleListIncidents(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.PrivacyService.Incidents(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleGetIncident handles GET .../security-incidents/{incident_id}.
func handleGetIncident(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.PrivacyService.Incident(r.Context(), schoolID, mux.Vars(r)["incident_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, v)
	}
}

// handleUpdateIncident handles PUT .../security-incidents/{incident_id}.
func handleUpdateIncident(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req privacy.UpdateIncidentRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.PrivacyService.UpdateIncident(r.Context(), schoolID, mux.Vars(r)["incident_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, v)
	}
}

// handleNotifyFamilies handles POST .../security-incidents/{incident_id}/notify-families.
func handleNotifyFamilies(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req privacy.NotifyFamiliesRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		for _, c := range req.ClassIDs {
			if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, c)); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		res, err := a.PrivacyService.NotifyFamilies(r.Context(), schoolID, mux.Vars(r)["incident_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, res)
	}
}
