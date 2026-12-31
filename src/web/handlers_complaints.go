package web

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/complaint"
	"vidhya-service/src/util"
)

// Complaint box: anyone at the school files in confidence (students and
// parents about a child; teachers, accountants and staff about anyone).
// Readable only by the filer, the principal, trustees (STAFF holding
// complaints.handle for all divisions) and the platform admin (read only);
// never by the person it is about. See services/complaint.

func complaintViewer(r *http.Request) complaint.Viewer {
	c := ClaimsFromContext(r.Context())
	return complaint.Viewer{UserID: c.UserID, Role: c.Role}
}

// handleFileComplaint handles POST .../complaints. A student files about
// themself; a parent about one of their linked children, unless a court
// order bars them from that child. Staff may name a student of the school,
// a person of the school (aboutUserId), or neither.
func handleFileComplaint(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req complaint.FileRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v := complaintViewer(r)
		if v.Role == model.RoleStudent {
			if req.StudentID != "" && req.StudentID != v.UserID {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden, "a student files a complaint about themself; a parent can file for their child"))
				return
			}
			req.StudentID = v.UserID
		}
		family := v.Role == model.RoleStudent || v.Role == model.RoleParent
		req.StudentID = strings.TrimSpace(req.StudentID)
		req.AboutUserID = strings.TrimSpace(req.AboutUserID)
		if family && req.StudentID == "" {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentId is required"))
			return
		}
		var refs []ref
		if req.StudentID != "" {
			refs = append(refs, refOf(repository.ResStudent, req.StudentID))
		}
		if req.AboutUserID != "" {
			refs = append(refs, refOf(repository.ResUser, req.AboutUserID))
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if v.Role == model.RoleParent {
			blocked, err := a.ParentRepo.ActiveBlockExists(r.Context(), schoolID, v.UserID, req.StudentID)
			if err != nil {
				util.WriteError(w, r, err)
				return
			}
			if blocked {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden, "a court order bars you from this child's records; please contact the police (112) or Childline (1098)"))
				return
			}
			if err := CanAccessStudent(r.Context(), a, ClaimsFromContext(r.Context()), req.StudentID); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		rec, err := a.ComplaintService.File(r.Context(), schoolID, v, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, rec)
	}
}

// handleComplaintPeople handles GET .../complaints/people?q=: whom a
// complaint can be about (names and roles only).
func handleComplaintPeople(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.ComplaintService.People(r.Context(), schoolID, complaintViewer(r), r.URL.Query().Get("q"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleMyComplaints handles GET .../me/complaints: what the caller filed.
func handleMyComplaints(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.ComplaintService.Mine(r.Context(), schoolID, complaintViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleListComplaints handles GET .../complaints?status= (principal,
// trustees). Each read is audited.
func handleListComplaints(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.ComplaintService.List(r.Context(), schoolID, r.URL.Query().Get("status"), complaintViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if len(rows) > 0 {
			det := sensitiveRead{Fields: []string{"complaint"}, Count: len(rows)}
			for _, c := range rows {
				det.ComplaintIDs = append(det.ComplaintIDs, c.ID)
				if c.StudentID != "" {
					det.StudentIDs = append(det.StudentIDs, c.StudentID)
				}
			}
			recordRead(r, a, "complaint", "", det)
		}
		util.WriteOK(w, rows)
	}
}

// handleComplaintSummary handles GET .../complaints/summary: numbers only.
func handleComplaintSummary(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		sum, err := a.ComplaintService.Summary(r.Context(), schoolID, complaintViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, sum)
	}
}

// handleGetComplaint handles GET .../complaints/{complaint_id}: the filer,
// the principal (unless it is about them) or a trustee. Anyone else gets
// "not found".
func handleGetComplaint(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["complaint_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResComplaint, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.ComplaintService.Get(r.Context(), schoolID, id, complaintViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		det := sensitiveRead{Fields: []string{"complaint"}, Count: 1}
		if c.StudentID != "" {
			det.StudentIDs = []string{c.StudentID}
		}
		recordRead(r, a, "complaint", id, det)
		util.WriteOK(w, c)
	}
}

// handleUpdateComplaint handles POST .../complaints/{complaint_id}/status.
func handleUpdateComplaint(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["complaint_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResComplaint, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req complaint.UpdateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.ComplaintService.Update(r.Context(), schoolID, id, complaintViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, c)
	}
}

// Audit actions for resolving and meetings. The entity is the complaint, so
// a complaint hidden from the viewer hides these rows too.
const (
	ActionComplaintResolvedByFiler = "COMPLAINT_RESOLVED_BY_FILER"
	ActionComplaintMeetingSet      = "COMPLAINT_MEETING_SCHEDULED"
	ActionComplaintMeetingCanceled = "COMPLAINT_MEETING_CANCELLED"
)

// handleResolveMyComplaint handles POST .../me/complaints/{complaint_id}/resolve:
// the person who filed a complaint closes it. Anyone else: not found.
func handleResolveMyComplaint(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req complaint.ResolveRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.ComplaintService.ResolveByFiler(r.Context(), schoolID, mux.Vars(r)["complaint_id"], complaintViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionComplaintResolvedByFiler, "complaint", c.ID)
		util.WriteOK(w, c)
	}
}

// handleComplaintInvitees handles GET .../complaints/invitees?q=: whom the
// principal or a trustee may invite to a meeting (names and roles only).
func handleComplaintInvitees(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.ComplaintService.Invitees(r.Context(), schoolID, complaintViewer(r), r.URL.Query().Get("q"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleScheduleComplaintMeeting handles POST .../complaints/{complaint_id}/meetings.
func handleScheduleComplaintMeeting(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["complaint_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResComplaint, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req complaint.MeetingRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		m, err := a.ComplaintService.ScheduleMeeting(r.Context(), schoolID, id, complaintViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionComplaintMeetingSet, "complaint", id)
		util.WriteCreated(w, m)
	}
}

// handleCancelComplaintMeeting handles POST .../complaints/{complaint_id}/meetings/{complaint_meeting_id}/cancel.
func handleCancelComplaintMeeting(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id, meetingID := mux.Vars(r)["complaint_id"], mux.Vars(r)["complaint_meeting_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResComplaint, id), refOf(repository.ResComplaintMeeting, meetingID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req complaint.CancelMeetingRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		m, err := a.ComplaintService.CancelMeeting(r.Context(), schoolID, id, meetingID, complaintViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionComplaintMeetingCanceled, "complaint", id)
		util.WriteOK(w, m)
	}
}
