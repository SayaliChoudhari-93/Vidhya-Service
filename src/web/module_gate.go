package web

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/services/settings"
	"vidhya-service/src/util"
)

const schoolPrefix = "/v1/schools/{school_id}/"

// moduleByKey maps the route's feature segment to the module it belongs to.
var moduleByKey = map[string]string{
	"fee-items": model.ModuleFees, "fee-plans": model.ModuleFees, "fee-policy": model.ModuleFees,
	"fees": model.ModuleFees, "concession-types": model.ModuleFees, "concessions": model.ModuleFees,
	"student-fees": model.ModuleFees, "payments": model.ModuleFees,

	"exams": model.ModuleExams, "grading-bands": model.ModuleExams, "marksheet": model.ModuleExams,
	"marks": model.ModuleExams, "remarks": model.ModuleExams,

	"attendance": model.ModuleAttendance, "attendance-register": model.ModuleAttendance, "teacher-attendance": model.ModuleAttendance,
	"timetable":            model.ModuleTimetable,
	"homework":             model.ModuleHomework,
	"announcements":        model.ModuleAnnouncements,
	"leave-requests":       model.ModuleLeave,
	"class-leave-requests": model.ModuleLeave,
	"activities":           model.ModuleActivities,
	"learning":             model.ModuleLearning,
	"premium-package":      model.ModuleLearning,
	"syllabi":              model.ModuleLearning,
	"certificates":         model.ModuleLearning,
}

// moduleOfRoute returns the module a route template belongs to, or "" for
// routes that are always on (settings, people, classes, subjects, ...).
// The feature segment is the first one after the school, or the one after
// the ID in classes/{id}/x, students/{id}/x, departments/{id}/x and me/x.
func moduleOfRoute(tmpl string) string {
	i := strings.Index(tmpl, schoolPrefix)
	if i < 0 {
		return ""
	}
	parts := strings.Split(tmpl[i+len(schoolPrefix):], "/")
	key := parts[0]
	switch {
	case (key == "classes" || key == "students" || key == "departments") && len(parts) >= 3:
		key = parts[2]
	case key == "me" && len(parts) >= 2:
		key = parts[1]
	}
	return moduleByKey[key]
}

// ModuleGate refuses requests to a module the caller's school has switched
// off. ADMIN is never blocked (platform support), and a caller from another
// school is left to the handler's own 403 so the gate does not reveal
// another school's settings.
func ModuleGate(svc *settings.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := ClaimsFromContext(r.Context())
			route := mux.CurrentRoute(r)
			if claims == nil || claims.Role == model.RoleAdmin || route == nil || svc == nil {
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
			module := moduleOfRoute(tmpl)
			if module == "" {
				next.ServeHTTP(w, r)
				return
			}
			on, err := svc.ModuleOn(r.Context(), schoolID, module)
			if err != nil {
				util.WriteError(w, r, err)
				return
			}
			if !on {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden,
					"the "+strings.ToLower(module)+" module is switched off for this school"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
