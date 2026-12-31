package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/services/orgchart"
	"vidhya-service/src/util"
)

// handleOrgChart handles GET .../org-chart: the principal, vice
// principals, teachers, accountants and staff, and the divisions with
// their class teachers. Names and designations only, never contact
// details. A STAFF caller with staff.directory sees the teacher list only
// with teachers.directory, what teachers teach only with teachers.workload,
// and the class-wise head counts only with reports.read.
func handleOrgChart(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		ctx := r.Context()
		opt := orgchart.Everything
		if isStaffCaller(ctx) {
			opt = orgchart.Options{
				Teachers:  staffMay(ctx, model.PermTeachersDirectory),
				Workload:  staffMay(ctx, model.PermTeachersWorkload),
				Divisions: staffMay(ctx, model.PermReportsRead),
			}
		}
		ch, err := a.OrgChart.Build(ctx, schoolID, opt)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, ch)
	}
}

// handleSchoolInsights handles GET .../analytics/insights: the numbers
// behind the charts screen (students by standard, division and gender,
// staff, attendance). Aggregates only: nothing names a child.
func handleSchoolInsights(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		in, err := a.OrgChart.SchoolInsights(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, in)
	}
}
