package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/complaint"
	"vidhya-service/src/util"
)

// Complaint box: abuse and bullying reported by a student or a parent.
// Readable only by the filer, the principal and trustees (STAFF holding
// complaints.handle for all divisions); see services/complaint. Teachers,
// accountants and the platform admin are refused by the route's role list.

func complaintViewer(r *http.Request) complaint.Viewer {
	c := ClaimsFromContext(r.Context())
	return complaint.Viewer{UserID: c.UserID, Role: c.Role}
}

// handleFileComplaint handles POST .../complaints. A student files about
// themself; a parent about one of their linked children, unless a court
// order bars them from that child.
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
		if req.StudentID == "" {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentId is required"))
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, req.StudentID)); err != nil {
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
				det.StudentIDs = append(det.StudentIDs, c.StudentID)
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
		recordRead(r, a, "complaint", id, sensitiveRead{Fields: []string{"complaint"}, StudentIDs: []string{c.StudentID}, Count: 1})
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
