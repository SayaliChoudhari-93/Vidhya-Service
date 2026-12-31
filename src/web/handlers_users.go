package web

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// userAdminView is what staff see when managing accounts.
type userAdminView struct {
	ID         string     `json:"id"`
	Role       model.Role `json:"role"`
	FirstName  string     `json:"firstName"`
	LastName   string     `json:"lastName"`
	Email      string     `json:"email"`
	Phone      string     `json:"phone,omitempty"`
	IsActive   bool       `json:"isActive"`
	MFAEnabled bool       `json:"mfaEnabled"`
	Locked     bool       `json:"locked"`
	Invited    bool       `json:"invitePending"`
}

// handleListUsers handles GET /v1/schools/{school_id}/users?role=
func handleListUsers(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var role *model.Role
		if v := r.URL.Query().Get("role"); v != "" {
			rv := model.Role(v)
			if !rv.IsValid() {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "invalid role"))
				return
			}
			role = &rv
		}
		page := util.ParsePagination(r)
		users, err := a.UserRepo.ListBySchool(r.Context(), schoolID, role, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out := make([]userAdminView, 0, len(users))
		for _, u := range users {
			out = append(out, userAdminView{
				ID: u.ID, Role: u.Role, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email,
				Phone: u.Phone, IsActive: u.IsActive, MFAEnabled: u.MFAEnabled,
				Locked:  u.LockedUntil != nil && u.LockedUntil.After(timeNow()),
				Invited: u.PasswordHash == util.UnusablePasswordHash,
			})
		}
		util.WriteOK(w, out)
	}
}

// targetUser loads {user_id} and checks the caller may administer them:
// the user must belong to the school; a PRINCIPAL may not manage ADMIN or
// PRINCIPAL accounts; nobody may lock themselves out via these endpoints.
func targetUser(r *http.Request, a *app.App) (*model.User, error) {
	schoolID, err := resolveSchoolID(r)
	if err != nil {
		return nil, err
	}
	userID := mux.Vars(r)["user_id"]
	if err := own(r.Context(), a, schoolID, refOf(repository.ResUser, userID)); err != nil {
		return nil, err
	}
	claims := ClaimsFromContext(r.Context())
	if claims.UserID == userID {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "use the self-service /auth endpoints for your own account")
	}
	u, err := a.UserRepo.GetByID(r.Context(), userID)
	if err != nil {
		return nil, apperrors.ErrNotFound
	}
	if claims.Role != model.RoleAdmin && (u.Role == model.RoleAdmin || u.Role == model.RolePrincipal) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only a platform admin can manage principal accounts")
	}
	return u, nil
}

func recordAudit(r *http.Request, a *app.App, action, entityType, entityID string) {
	recordAuditChange(r, a, action, entityType, entityID, nil, nil)
}

// recordAuditChange is recordAudit with what the record looked like before
// and after (nil for none). Keep personal data out of both: the audit log
// is read by the principal and the admin.
func recordAuditChange(r *http.Request, a *app.App, action, entityType, entityID string, before, after interface{}) {
	claims := ClaimsFromContext(r.Context())
	row := &model.AuditLog{
		Action: action, EntityType: entityType, EntityID: entityID,
		RequestID: util.RequestIDFromContext(r.Context()), HTTPMethod: r.Method, Outcome: OutcomeSuccess,
	}
	if before != nil {
		if b, err := json.Marshal(before); err == nil {
			row.BeforeJSON = string(b)
		}
	}
	if after != nil {
		if b, err := json.Marshal(after); err == nil {
			row.AfterJSON = string(b)
		}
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

// handleSetUserActive handles POST .../users/{user_id}/activate|deactivate.
func handleSetUserActive(a *app.App, active bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := targetUser(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.UserRepo.SetActive(r.Context(), u.ID, active); err != nil {
			util.WriteError(w, r, err)
			return
		}
		action := "USER_DEACTIVATED"
		if active {
			action = "USER_ACTIVATED"
		}
		recordAudit(r, a, action, "user", u.ID)
		util.WriteNoContent(w)
	}
}

// handleResetUserMFA clears a user's second factor (lost phone).
func handleResetUserMFA(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := targetUser(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.AuthService.ResetMFA(r.Context(), u.ID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "USER_MFA_RESET", "user", u.ID)
		util.WriteNoContent(w)
	}
}

// handleUnlockUser clears a brute-force lockout.
func handleUnlockUser(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := targetUser(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.AuthService.Unlock(r.Context(), u.ID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "USER_UNLOCKED", "user", u.ID)
		util.WriteNoContent(w)
	}
}

// handleResendInvite re-sends the "set your password" email.
func handleResendInvite(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := targetUser(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if !u.IsActive {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "user is deactivated"))
			return
		}
		sch, err := a.SchoolService.Get(r.Context(), mux.Vars(r)["school_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.AuthService.SendInvite(r.Context(), u, sch.Name); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "USER_INVITE_SENT", "user", u.ID)
		util.WriteOK(w, map[string]string{"message": "invitation queued"})
	}
}
