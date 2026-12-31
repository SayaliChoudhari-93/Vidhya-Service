package web

import (
	"net/http"
	"strings"
	"time"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/audit"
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
		q := r.URL.Query()
		f := audit.Filter{Action: strings.ToUpper(q.Get("action")), ActorID: q.Get("actorId"),
			ActorRole: strings.ToUpper(q.Get("actorRole")), StudentID: q.Get("studentId")}
		if len(f.StudentID) > 64 || strings.ContainsAny(f.StudentID, `%_"\`) {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentId is not a valid id"))
			return
		}
		for _, d := range []struct {
			name string
			dst  **time.Time
			next bool
		}{{"from", &f.From, false}, {"to", &f.To, true}} {
			if v := q.Get(d.name); v != "" {
				day, err := time.Parse("2006-01-02", v)
				if err != nil {
					util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, d.name+" must be YYYY-MM-DD"))
					return
				}
				if d.next {
					day = day.AddDate(0, 0, 1) // "to" includes the whole day
				}
				*d.dst = &day
			}
		}
		// The platform admin sees everything. The principal sees everything
		// in their school except what touches a complaint hidden from them
		// (one about the principal): who filed it, who read or handled it.
		if claims := ClaimsFromContext(r.Context()); claims.Role != model.RoleAdmin {
			hidden, err := a.ComplaintService.HiddenFrom(r.Context(), schoolID, claims.UserID, claims.Role)
			if err != nil {
				util.WriteError(w, r, err)
				return
			}
			f.HideComplaints = hidden
		}
		rows, err := a.AuditRecorder.Find(r.Context(), schoolID, f, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}
