package web

import (
	"context"
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

const (
	staffScopeKey contextKey = "staffScope"
	staffGrantKey contextKey = "staffGrants"
)

// StaffGrants loads a STAFF caller's custom-role grants on every request
// (so a revoked or expired assignment stops working at once) and, on a
// route that needs a permission, refuses the call unless some assignment in
// force grants it. The divisions that permission covers become the
// caller's scope for this request (see staffScope). Other roles pass
// through untouched.
func StaffGrants(a *app.App, perm model.Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := ClaimsFromContext(r.Context())
			if claims == nil || claims.Role != model.RoleStaff {
				next.ServeHTTP(w, r)
				return
			}
			grants, err := a.StaffService.Grants(r.Context(), claims.UserID)
			if err != nil {
				util.WriteError(w, r, err)
				return
			}
			var scope repository.DivisionScope
			if perm != "" {
				g, ok := grants[perm]
				if !ok || (!g.All && len(g.ClassIDs) == 0) {
					util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden,
						"role STAFF is not permitted to perform this action without the "+string(perm)+" permission"))
					return
				}
				scope = g
			} else {
				// A route without a permission (lists, announcements): the
				// union of everything the caller holds.
				for _, g := range grants {
					scope.All = scope.All || g.All
					scope.ClassIDs = append(scope.ClassIDs, g.ClassIDs...)
				}
			}
			ctx := context.WithValue(r.Context(), staffScopeKey, scope)
			ctx = context.WithValue(ctx, staffGrantKey, grants)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// staffScope is the divisions a STAFF caller may reach on this request.
// Outside StaffGrants it is empty, so a STAFF caller reaches nothing.
func staffScope(ctx context.Context) repository.DivisionScope {
	s, _ := ctx.Value(staffScopeKey).(repository.DivisionScope)
	return s
}

// staffHas reports whether a STAFF caller holds perm for the division
// (any division when classID is empty).
func staffHas(ctx context.Context, perm model.Permission, classID string) bool {
	grants, _ := ctx.Value(staffGrantKey).(map[model.Permission]repository.DivisionScope)
	g, ok := grants[perm]
	if !ok {
		return false
	}
	if classID == "" {
		return g.All || len(g.ClassIDs) > 0
	}
	return g.Has(classID)
}

// requireStaffClass refuses a STAFF caller outside the request's scope.
func requireStaffClass(ctx context.Context, classID string) error {
	if !staffScope(ctx).Has(classID) {
		return apperrors.WithMessage(apperrors.ErrForbidden, "your custom role does not cover this division")
	}
	return nil
}

// redactForStaff leaves a STAFF caller without students.profile for the
// student's division only the directory fields: name, admission and roll
// number, division. Contact details, date of birth, address, blood group
// and parent link are cleared. Other roles are untouched.
func redactForStaff(ctx context.Context, s *model.StudentWithUser) {
	claims := ClaimsFromContext(ctx)
	if s == nil || claims == nil || claims.Role != model.RoleStaff {
		return
	}
	classID := ""
	if s.ClassID != nil {
		classID = *s.ClassID
	}
	if classID != "" && staffHas(ctx, model.PermStudentsProfile, classID) {
		return
	}
	s.Email, s.Phone = "", ""
	s.DateOfBirth, s.ParentID, s.DOBProof = nil, nil, ""
	s.Gender, s.Address, s.BloodGroup = "", "", ""
}

// isStaffCaller reports whether the caller is a STAFF user.
func isStaffCaller(ctx context.Context) bool {
	c := ClaimsFromContext(ctx)
	return c != nil && c.Role == model.RoleStaff
}

// staffMay reports whether the caller may use perm anywhere in the school:
// always for the built-in roles the route lets in, and for STAFF only when
// an assignment in force grants it.
func staffMay(ctx context.Context, perm model.Permission) bool {
	return !isStaffCaller(ctx) || staffHas(ctx, perm, "")
}

// divisionsOf is the caller's division scope on this request: the whole
// school for the built-in roles the route lets in, the custom role's
// divisions for STAFF.
func divisionsOf(ctx context.Context) repository.DivisionScope {
	if isStaffCaller(ctx) {
		return staffScope(ctx)
	}
	return repository.AllDivisions
}
