package web

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/services/rolepolicy"
	"vidhya-service/src/util"
)

// capabilityIndex maps "METHOD /v1/..." to the capability each role needs
// for it (built once from model.RoleCapabilities).
var capabilityIndex = func() map[string]map[model.Role]model.RoleCapability {
	idx := map[string]map[model.Role]model.RoleCapability{}
	for _, c := range model.RoleCapabilities {
		for _, r := range c.Routes {
			if idx[r] == nil {
				idx[r] = map[model.Role]model.RoleCapability{}
			}
			idx[r][c.Role] = c
		}
	}
	return idx
}()

var roleNoun = map[model.Role]string{
	model.RoleTeacher: "teachers", model.RoleAccountant: "accountants", model.RoleParent: "parents",
	model.RoleStudent: "students", model.RolePrincipal: "the principal",
}

// RoleGate refuses a request whose route needs a role permission the
// caller's school has switched off for the caller's role. It runs after
// RequireRoles, so it only ever narrows the router's role list. ADMIN is
// never gated; STAFF follows its custom roles instead; a caller from
// another school is left to the handler's own refusal, so the gate never
// reveals another school's choices.
func RoleGate(svc *rolepolicy.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := ClaimsFromContext(r.Context())
			route := mux.CurrentRoute(r)
			if claims == nil || svc == nil || route == nil || claims.Role == model.RoleAdmin || claims.Role == model.RoleStaff {
				next.ServeHTTP(w, r)
				return
			}
			schoolID := mux.Vars(r)["school_id"]
			if schoolID == "" || schoolID != claims.SchoolID {
				next.ServeHTTP(w, r)
				return
			}
			tmpl, err := route.GetPathTemplate()
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			if i := strings.Index(tmpl, "/v1/"); i >= 0 {
				tmpl = tmpl[i:]
			}
			c, gated := capabilityIndex[r.Method+" "+tmpl][claims.Role]
			if !gated {
				next.ServeHTTP(w, r)
				return
			}
			ok, err := svc.Allowed(r.Context(), schoolID, claims.Role, c.Key)
			if err != nil {
				util.WriteError(w, r, err)
				return
			}
			if !ok {
				who := "your school"
				if claims.Role == model.RolePrincipal {
					who = "the platform administrator"
				}
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden,
					"\""+c.Label+"\" is switched off for "+roleNoun[claims.Role]+" by "+who+" (role permission "+c.Key+")"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
