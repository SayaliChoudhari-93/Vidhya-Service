package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/people"
	"vidhya-service/src/util"
)

// handleListParents handles GET .../parents?q=: the school's parents with
// their children, for the office.
func handleListParents(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		rows, err := a.PeopleService.ListParents(r.Context(), schoolID, r.URL.Query().Get("q"), divisionsOf(r.Context()), page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if !staffMay(r.Context(), model.PermParentsContact) {
			for i := range rows {
				rows[i].Email, rows[i].Phone = "", ""
			}
		}
		util.WriteOK(w, rows)
	}
}

// handleGetParent handles GET .../parents/{parent_id}.
func handleGetParent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["parent_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResParent, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.PeopleService.GetParent(r.Context(), schoolID, id, divisionsOf(r.Context()))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if !staffMay(r.Context(), model.PermParentsContact) {
			v.Email, v.Phone = "", ""
		}
		util.WriteOK(w, v)
	}
}

// handleUpdateParent handles PUT .../parents/{parent_id}: correct a
// parent's name or phone.
func handleUpdateParent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["parent_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResParent, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req people.ContactUpdate
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.PeopleService.UpdateContact(r.Context(), schoolID, ClaimsFromContext(r.Context()).Role, id, model.RoleParent, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "CONTACT_UPDATED", "user", id)
		util.WriteOK(w, v)
	}
}

// handleUpdateUserContact handles PUT .../users/{user_id}: correct the name
// or phone of a parent, accountant, STAFF member or (platform admin only)
// principal.
func handleUpdateUserContact(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := targetUser(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req people.ContactUpdate
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := a.PeopleService.UpdateContact(r.Context(), *u.SchoolID, ClaimsFromContext(r.Context()).Role, u.ID, "", req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "CONTACT_UPDATED", "user", u.ID)
		util.WriteOK(w, v)
	}
}

// handleRequestProfileChange handles POST .../me/profile-changes.
func handleRequestProfileChange(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req people.ChangeRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c := ClaimsFromContext(r.Context())
		row, err := a.PeopleService.RequestChange(r.Context(), schoolID, c.UserID, c.Role, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "PROFILE_CHANGE_REQUESTED", "profile_change", row.ID)
		util.WriteCreated(w, row)
	}
}

// handleMyProfileChanges handles GET .../me/profile-changes.
func handleMyProfileChanges(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.PeopleService.MyChanges(r.Context(), schoolID, ClaimsFromContext(r.Context()).UserID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleListProfileChanges handles GET .../profile-changes?status=.
func handleListProfileChanges(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		rows, err := a.PeopleService.ListChanges(r.Context(), schoolID, r.URL.Query().Get("status"), page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		nameProfileChanges(r, a, schoolID, rows)
		util.WriteOK(w, rows)
	}
}

// handleReviewProfileChange handles POST .../profile-changes/{change_id}/
// approve and /reject.
func handleReviewProfileChange(a *app.App, approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req people.ReviewRequest
		if r.ContentLength != 0 {
			if err := util.DecodeJSON(r, &req); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		row, err := a.PeopleService.Review(r.Context(), schoolID, mux.Vars(r)["change_id"], ClaimsFromContext(r.Context()).UserID, approve, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "PROFILE_CHANGE_"+row.Status, "profile_change", row.ID)
		util.WriteOK(w, row)
	}
}

func nameProfileChanges(r *http.Request, a *app.App, schoolID string, rows []model.ProfileChangeRequest) {
	ids := make([]string, 0, 2*len(rows))
	for _, x := range rows {
		ids = append(ids, x.RequestedBy, x.SubjectID)
	}
	names, err := a.Tenant.UserNames(r.Context(), schoolID, ids)
	if err != nil {
		return
	}
	for i := range rows {
		rows[i].RequestedByName, rows[i].SubjectName = names[rows[i].RequestedBy], names[rows[i].SubjectID]
	}
}
