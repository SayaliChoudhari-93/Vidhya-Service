package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/services/me"
	"vidhya-service/src/util"
)

func caller(r *http.Request) me.Caller {
	c := ClaimsFromContext(r.Context())
	out := me.Caller{UserID: c.UserID, Role: c.Role}
	if c.Role == model.RoleStaff {
		scope := staffScope(r.Context())
		out.Divisions = &scope
	}
	return out
}

// handleMyClasses handles GET .../me/classes: the classes a teacher teaches.
func handleMyClasses(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.MeService.MyClasses(r.Context(), schoolID, caller(r).UserID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleMyTimetable handles GET .../me/timetable: a teacher's week.
func handleMyTimetable(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.MeService.MyTimetable(r.Context(), schoolID, caller(r).UserID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleMyLeave handles GET .../me/leave-requests.
func handleMyLeave(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		rows, err := a.MeService.MyLeave(r.Context(), schoolID, caller(r), page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		nameLeaveRequests(r.Context(), a, schoolID, rows)
		util.WriteOK(w, rows)
	}
}

// handleMyChildren handles GET .../me/children: a parent's children at a
// glance.
func handleMyChildren(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.MeService.MyChildren(r.Context(), schoolID, caller(r).UserID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleSearchStudents handles GET .../students/search?q=.
func handleSearchStudents(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.MeService.SearchStudents(r.Context(), schoolID, r.URL.Query().Get("q"), caller(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}
