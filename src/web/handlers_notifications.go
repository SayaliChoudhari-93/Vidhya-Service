package web

import (
	"net/http"
	"time"

	"vidhya-service/src/app"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/util"
)

var timeNow = time.Now

// notificationView omits the body (may contain one-time links) and masks
// the recipient.
type notificationView struct {
	ID        string     `json:"id"`
	Channel   string     `json:"channel"`
	Recipient string     `json:"recipient"`
	Subject   string     `json:"subject"`
	Status    string     `json:"status"`
	Attempts  int        `json:"attempts"`
	LastError string     `json:"lastError,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	SentAt    *time.Time `json:"sentAt,omitempty"`
}

// handleListNotifications handles GET /v1/schools/{school_id}/notifications
// so staff can see whether invitations/emails were delivered.
func handleListNotifications(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		rows, err := a.NotifyOutbox.ListBySchool(r.Context(), schoolID, r.URL.Query().Get("status"), page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out := make([]notificationView, 0, len(rows))
		for _, n := range rows {
			out = append(out, notificationView{
				ID: n.ID, Channel: n.Channel, Recipient: notify.MaskEmail(n.Recipient), Subject: n.Subject,
				Status: n.Status, Attempts: n.Attempts, LastError: n.LastError, CreatedAt: n.CreatedAt, SentAt: n.SentAt,
			})
		}
		util.WriteOK(w, out)
	}
}
