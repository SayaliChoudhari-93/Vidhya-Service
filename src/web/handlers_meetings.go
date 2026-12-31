package web

// Parent-teacher meetings and the in-app notification inbox.
//
// Who may do what (frozen in expectedRBAC, router_security_test.go):
//
//   - Schedule, edit, cancel, record outcome: ADMIN, PRINCIPAL, and a TEACHER
//     who teaches the division (class teacher or subject teacher). A teacher
//     of another division gets 403, exactly as for attendance and marks.
//   - School-wide meeting list: ADMIN and PRINCIPAL see every division,
//     a TEACHER only the divisions they teach.
//   - One meeting: the office and the division's teachers see every invite;
//     a PARENT only their own (unblocked) children's invites, a STUDENT only
//     their own. A family whose child is not invited gets 404, so they do
//     not even learn the meeting exists.
//   - Accept or decline: the PARENT of the invited child only.
//   - A student's meetings (GET /students/{id}/meetings): whoever may see
//     the student (studentScope), with that student's invite only.
//   - Inbox (/me/notifications): every signed-in person, their own only.
//     Another person's notification id gives 404.
//
// Every meeting and notification query names the school, so an id from
// another school is "not found" (cross-school isolation, TEN-01).

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/meeting"
	"vidhya-service/src/util"
)

// meetingViewer decides whose invites the caller may see: nil (all) for
// the office and teachers, otherwise the caller's children or themself.
func meetingViewer(r *http.Request, a *app.App, schoolID string) (meeting.Viewer, error) {
	claims := ClaimsFromContext(r.Context())
	switch claims.Role {
	case model.RoleAdmin, model.RolePrincipal, model.RoleTeacher:
		return meeting.Viewer{}, nil
	case model.RoleStudent:
		return meeting.Viewer{StudentIDs: []string{claims.UserID}}, nil
	case model.RoleParent:
		children, err := a.ParentService.ListChildren(r.Context(), schoolID, claims.UserID)
		if err != nil {
			return meeting.Viewer{}, err
		}
		ids := make([]string, 0, len(children))
		for _, c := range children {
			ids = append(ids, c.UserID)
		}
		return meeting.Viewer{StudentIDs: ids}, nil
	}
	return meeting.Viewer{}, apperrors.ErrForbidden
}

// requireTeachesMeeting checks, for a TEACHER, that they teach the
// meeting's division (class teacher or subject teacher). Other roles pass:
// RequireRoles has already limited them. Used by every route that changes
// a meeting, after own() has proved the meeting is of the school.
func requireTeachesMeeting(r *http.Request, a *app.App, schoolID, meetingID string) error {
	classID, err := a.MeetingService.ClassOf(r.Context(), schoolID, meetingID)
	if err != nil {
		return err
	}
	return requireTeachesClass(r.Context(), a, classID)
}

// handleCreateMeeting handles POST /v1/schools/{school_id}/meetings.
// Named audit entries for meetings, with the meeting before and after, so
// the trail says what changed (a new time, place, a cancellation and why),
// not only that a request was made.
const (
	ActionMeetingScheduled   = "MEETING_SCHEDULED"
	ActionMeetingRescheduled = "MEETING_RESCHEDULED"
	ActionMeetingEdited      = "MEETING_EDITED"
	ActionMeetingCancelled   = "MEETING_CANCELLED"
	ActionMeetingOutcome     = "MEETING_OUTCOME_RECORDED"
	ActionMeetingResponse    = "MEETING_RESPONSE_RECORDED"
)

// meetingAudit is what the audit log keeps of a meeting: its schedule and
// counts, never what was said about a child.
type meetingAudit struct {
	Title       string   `json:"title"`
	ClassID     string   `json:"classId"`
	Mode        string   `json:"mode"`
	Location    string   `json:"location,omitempty"`
	StartsAt    string   `json:"startsAt"`
	EndsAt      string   `json:"endsAt"`
	SlotMinutes int      `json:"slotMinutes"`
	Status      string   `json:"status"`
	Agenda      []string `json:"agenda,omitempty"`
	Invited     int      `json:"invited"`
	Accepted    int      `json:"accepted"`
	Declined    int      `json:"declined"`
	Attended    int      `json:"attended,omitempty"`
	Reason      string   `json:"reason,omitempty"`
}

func auditOfMeeting(m *meeting.Meeting) *meetingAudit {
	if m == nil {
		return nil
	}
	out := &meetingAudit{Title: m.Title, ClassID: m.ClassID, Mode: m.Mode, Location: m.Location,
		StartsAt: m.StartsAt.UTC().Format(time.RFC3339), EndsAt: m.EndsAt.UTC().Format(time.RFC3339),
		SlotMinutes: m.SlotMinutes, Status: m.Status, Agenda: m.Agenda, Invited: len(m.Invites), Reason: m.CancelReason}
	for _, inv := range m.Invites {
		switch inv.Response {
		case model.InviteAccepted:
			out.Accepted++
		case model.InviteDeclined:
			out.Declined++
		}
		if inv.Attended != nil && *inv.Attended {
			out.Attended++
		}
	}
	return out
}

// meetingNow reads a meeting for the audit trail (staff view: every invite).
func meetingNow(r *http.Request, a *app.App, schoolID, id string) *meeting.Meeting {
	m, err := a.MeetingService.Get(r.Context(), schoolID, id, meeting.Viewer{})
	if err != nil {
		return nil
	}
	return m
}

func handleCreateMeeting(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req meeting.CreateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, req.ClassID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesClass(r.Context(), a, req.ClassID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		for _, id := range req.StudentIDs {
			if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, id)); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		m, err := a.MeetingService.Create(r.Context(), schoolID, caller(r).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAuditChange(r, a, ActionMeetingScheduled, "meeting", m.ID, nil, auditOfMeeting(m))
		util.WriteCreated(w, m)
	}
}

// handleListMeetings handles GET /v1/schools/{school_id}/meetings
// ?classId=&from=&to=&status= (office: every division; teacher: theirs).
func handleListMeetings(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		scope, err := visibleDivisions(r.Context(), a, ClaimsFromContext(r.Context()))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		f, err := meetingFilter(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		classID, err := divisionFilter(r, scope)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		switch {
		case classID != nil:
			f.ClassIDs = []string{*classID}
		case !scope.All:
			f.ClassIDs = append([]string{}, scope.ClassIDs...)
		}
		out, err := a.MeetingService.List(r.Context(), schoolID, f, meeting.Viewer{})
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleGetMeeting handles GET .../meetings/{meeting_id}.
func handleGetMeeting(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["meeting_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResMeeting, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesMeeting(r, a, schoolID, id); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := meetingViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		m, err := a.MeetingService.Get(r.Context(), schoolID, id, v)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, m)
	}
}

// handleUpdateMeeting handles PUT .../meetings/{meeting_id}: edit or
// reschedule; families are told when the time, place or mode changes.
func handleUpdateMeeting(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["meeting_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResMeeting, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesMeeting(r, a, schoolID, id); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req meeting.UpdateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		before := auditOfMeeting(meetingNow(r, a, schoolID, id))
		m, err := a.MeetingService.Update(r.Context(), schoolID, id, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		after := auditOfMeeting(m)
		action := ActionMeetingEdited
		if before != nil && (before.StartsAt != after.StartsAt || before.EndsAt != after.EndsAt) {
			action = ActionMeetingRescheduled
		}
		if req.Reason != nil {
			after.Reason = strings.TrimSpace(*req.Reason)
		}
		recordAuditChange(r, a, action, "meeting", id, before, after)
		util.WriteOK(w, m)
	}
}

// handleCancelMeeting handles POST .../meetings/{meeting_id}/cancel.
func handleCancelMeeting(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["meeting_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResMeeting, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesMeeting(r, a, schoolID, id); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req meeting.CancelRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		before := auditOfMeeting(meetingNow(r, a, schoolID, id))
		m, err := a.MeetingService.Cancel(r.Context(), schoolID, id, req.Reason)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAuditChange(r, a, ActionMeetingCancelled, "meeting", id, before, auditOfMeeting(m))
		util.WriteOK(w, m)
	}
}

// handleRecordMeetingOutcome handles PUT .../meetings/{meeting_id}/outcome:
// attendance and per-child summaries; completes the meeting.
func handleRecordMeetingOutcome(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["meeting_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResMeeting, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesMeeting(r, a, schoolID, id); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req meeting.OutcomeRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		before := auditOfMeeting(meetingNow(r, a, schoolID, id))
		m, err := a.MeetingService.RecordOutcome(r.Context(), schoolID, id, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAuditChange(r, a, ActionMeetingOutcome, "meeting", id, before, auditOfMeeting(m))
		util.WriteOK(w, m)
	}
}

// handleRespondToMeeting handles POST
// .../meetings/{meeting_id}/invites/{student_id}/response (PARENT).
func handleRespondToMeeting(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// studentScope: the student is of this school and the parent is
		// linked to them with no court-order block.
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req meeting.RespondRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		m, err := a.MeetingService.Respond(r.Context(), schoolID, mux.Vars(r)["meeting_id"], studentID, caller(r).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAuditChange(r, a, ActionMeetingResponse, "meeting", mux.Vars(r)["meeting_id"], nil,
			map[string]string{"studentId": studentID, "response": strings.ToUpper(strings.TrimSpace(req.Response))})
		util.WriteOK(w, m)
	}
}

// handleMyMeetings handles GET .../me/meetings?from=&to=&status=: a parent's
// (all their children's) or a student's meetings, upcoming by default.
func handleMyMeetings(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := meetingViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		f, err := meetingFilter(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if f.From == nil && r.URL.Query().Get("all") != "true" {
			today := time.Now().Add(-24 * time.Hour)
			f.From = &today
		}
		out, err := a.MeetingService.List(r.Context(), schoolID, f, v)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleStudentMeetings handles GET .../students/{student_id}/meetings:
// the meeting dates of one student, with that student's invite only.
func handleStudentMeetings(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		f, err := meetingFilter(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.MeetingService.List(r.Context(), schoolID, f, meeting.Viewer{StudentIDs: []string{studentID}})
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// meetingFilter reads ?from=&to= (RFC 3339 or YYYY-MM-DD) and ?status=.
func meetingFilter(r *http.Request) (repository.MeetingFilter, error) {
	q := r.URL.Query()
	var f repository.MeetingFilter
	for _, p := range []struct {
		name string
		dst  **time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		v := q.Get(p.name)
		if v == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			if t, err = time.Parse("2006-01-02", v); err != nil {
				return f, apperrors.WithMessage(apperrors.ErrInvalidPayload, p.name+" must be a date (YYYY-MM-DD) or an RFC 3339 time")
			}
		}
		*p.dst = &t
	}
	switch s := q.Get("status"); s {
	case "", model.MeetingScheduled, model.MeetingCancelled, model.MeetingCompleted:
		f.Status = s
	default:
		return f, apperrors.WithMessage(apperrors.ErrInvalidPayload, "status must be SCHEDULED, CANCELLED or COMPLETED")
	}
	return f, nil
}

// ---------------------------------------------------------------- inbox ---

// handleMyNotifications handles GET .../me/notifications?unread=true.
func handleMyNotifications(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		unread, _ := strconv.ParseBool(r.URL.Query().Get("unread"))
		out, err := a.MeetingService.ListInbox(r.Context(), schoolID, caller(r).UserID, unread)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleUnreadNotifications handles GET .../me/notifications/unread-count
// (the badge on the bell icon).
func handleUnreadNotifications(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		n, err := a.MeetingService.UnreadCount(r.Context(), schoolID, caller(r).UserID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, map[string]int64{"unread": n})
	}
}

// handleReadNotification handles POST .../me/notifications/{notification_id}/read.
func handleReadNotification(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["notification_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResNotification, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.MeetingService.MarkRead(r.Context(), schoolID, caller(r).UserID, id); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, map[string]bool{"read": true})
	}
}

// handleReadAllNotifications handles POST .../me/notifications/read-all.
func handleReadAllNotifications(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		n, err := a.MeetingService.MarkAllRead(r.Context(), schoolID, caller(r).UserID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, map[string]int64{"marked": n})
	}
}
