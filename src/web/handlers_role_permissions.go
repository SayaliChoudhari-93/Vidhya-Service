package web

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/services/rolepolicy"
	"vidhya-service/src/util"
)

// Role permissions: each fixed role's default permissions, switched on or
// off per school by the principal (teachers, accountants, parents,
// students) or the platform admin (those and the principal). See
// model/role_permission.go and role_gate.go.

// recordRolePermissionAudit writes one audit row with what changed.
func recordRolePermissionAudit(r *http.Request, a *app.App, action string, role model.Role, after interface{}) {
	claims := ClaimsFromContext(r.Context())
	body, _ := json.Marshal(after)
	row := &model.AuditLog{
		Action: action, EntityType: "role_permissions", EntityID: string(role), AfterJSON: string(body),
		RequestID: util.RequestIDFromContext(r.Context()), HTTPMethod: r.Method, Outcome: OutcomeSuccess,
	}
	if route := mux.CurrentRoute(r); route != nil {
		row.Route, _ = route.GetPathTemplate()
	}
	if schoolID := mux.Vars(r)["school_id"]; schoolID != "" {
		row.SchoolID = &schoolID
	}
	if claims != nil {
		actor := claims.UserID
		row.ActorID, row.ActorRole = &actor, string(claims.Role)
	}
	_ = a.AuditRecorder.RecordEntry(context.WithoutCancel(r.Context()), row)
}

// handleListRolePermissions handles GET .../role-permissions.
func handleListRolePermissions(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.RolePolicy.List(r.Context(), schoolID, ClaimsFromContext(r.Context()).Role)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleSetRolePermissions handles PUT .../role-permissions/{role}.
func handleSetRolePermissions(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req rolepolicy.SetRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		v, changes, err := a.RolePolicy.Set(r.Context(), schoolID, mux.Vars(r)["role"], claims.UserID, claims.Role, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if len(changes) > 0 {
			recordRolePermissionAudit(r, a, "ROLE_PERMISSIONS_CHANGED", v.Role, changes)
		}
		util.WriteOK(w, v)
	}
}

// handleResetRolePermissions handles POST .../role-permissions/{role}/reset.
func handleResetRolePermissions(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, n, err := a.RolePolicy.Reset(r.Context(), schoolID, mux.Vars(r)["role"], ClaimsFromContext(r.Context()).Role)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if n > 0 {
			recordRolePermissionAudit(r, a, "ROLE_PERMISSIONS_RESET", v.Role, map[string]int64{"reset": n})
		}
		util.WriteOK(w, v)
	}
}

// handleMyRolePermissions handles GET .../me/role-permissions: what the
// caller's role may not do at their school (the UI hides it).
func handleMyRolePermissions(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.RolePolicy.ForRole(r.Context(), schoolID, ClaimsFromContext(r.Context()).Role)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}
