package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/util"
)

func handleListAuditLogs(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		rows, err := a.AuditRecorder.List(r.Context(), schoolID, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}
