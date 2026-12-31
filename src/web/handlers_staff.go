package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	staffsvc "vidhya-service/src/services/staff"
	"vidhya-service/src/util"
)

// Custom roles and STAFF users. Every route here is ADMIN-only: a custom
// role hands out access to children's data, so only the administrator may
// define one or give it to someone. Every change is audited.

// handlePermissionCatalogue handles GET .../custom-roles/permissions: the
// fixed list of permissions a custom role may hold.
func handlePermissionCatalogue(_ *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := resolveSchoolID(r); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, model.Catalogue)
	}
}

func handleCreateCustomRole(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req staffsvc.RoleRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		role, err := a.StaffService.CreateRole(r.Context(), schoolID, actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "CUSTOM_ROLE_CREATED", "custom_role", role.ID)
		util.WriteCreated(w, role)
	}
}

func handleListCustomRoles(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.StaffService.ListRoles(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleGetCustomRole(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		role, err := a.StaffService.GetRole(r.Context(), schoolID, mux.Vars(r)["role_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, role)
	}
}

func handleUpdateCustomRole(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req staffsvc.UpdateRoleRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		role, err := a.StaffService.UpdateRole(r.Context(), schoolID, mux.Vars(r)["role_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "CUSTOM_ROLE_UPDATED", "custom_role", role.ID)
		util.WriteOK(w, role)
	}
}

func handleCreateStaff(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req staffsvc.CreateStaffRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		sch, err := a.SchoolService.Get(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		u, err := a.StaffService.CreateStaff(r.Context(), schoolID, sch.Name, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "STAFF_CREATED", "user", u.ID)
		util.WriteCreated(w, u)
	}
}

func handleListStaff(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		rows, err := a.StaffService.ListStaff(r.Context(), schoolID, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if !staffMay(r.Context(), model.PermStaffContact) {
			for i := range rows {
				rows[i].Email, rows[i].Phone = "", ""
			}
		}
		util.WriteOK(w, rows)
	}
}

func handleAssignCustomRole(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		userID := mux.Vars(r)["user_id"]
		var req staffsvc.AssignRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		refs := []ref{refOf(repository.ResUser, userID)}
		for _, c := range req.ClassIDs {
			refs = append(refs, refOf(repository.ResClass, c))
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		as, err := a.StaffService.Assign(r.Context(), schoolID, userID, actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "CUSTOM_ROLE_ASSIGNED", "staff_assignment", as.ID)
		util.WriteCreated(w, as)
	}
}

func handleListAssignments(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		userID := mux.Vars(r)["user_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResUser, userID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.StaffService.Assignments(r.Context(), schoolID, userID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		nameAssignments(r.Context(), a, schoolID, rows)
		util.WriteOK(w, rows)
	}
}

func handleRevokeAssignment(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		vars := mux.Vars(r)
		if err := own(r.Context(), a, schoolID, refOf(repository.ResUser, vars["user_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.StaffService.Revoke(r.Context(), schoolID, vars["user_id"], vars["assignment_id"], actorID(r)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "CUSTOM_ROLE_REVOKED", "staff_assignment", vars["assignment_id"])
		util.WriteNoContent(w)
	}
}

// myPermission is one permission a STAFF user holds today.
type myPermission struct {
	Permission   model.Permission `json:"permission"`
	AllDivisions bool             `json:"allDivisions"`
	ClassIDs     []string         `json:"classIds"`
}

// handleMyPermissions handles GET .../me/permissions: what a STAFF user's
// custom roles let them do today, and where. Other roles get an empty list.
func handleMyPermissions(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := resolveSchoolID(r); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out := []myPermission{}
		claims := ClaimsFromContext(r.Context())
		if claims.Role == model.RoleStaff {
			grants, err := a.StaffService.Grants(r.Context(), claims.UserID)
			if err != nil {
				util.WriteError(w, r, err)
				return
			}
			for _, p := range model.Catalogue {
				if g, ok := grants[p.Key]; ok {
					ids := g.ClassIDs
					if ids == nil || g.All {
						ids = []string{}
					}
					out = append(out, myPermission{Permission: p.Key, AllDivisions: g.All, ClassIDs: ids})
				}
			}
		}
		util.WriteOK(w, out)
	}
}
