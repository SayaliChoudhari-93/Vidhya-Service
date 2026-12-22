package web

import (
	"net/http"
	"strconv"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/childprotection"
	"vidhya-service/src/services/fees"
	"vidhya-service/src/services/records"
	"vidhya-service/src/util"
)

// Fee approval and lock (DATA-13), audit-log verification (DATA-12),
// child-protection concerns, staff police verification and the admission
// register (DATA-11). See docs/architecture/legal-compliance.md.

// handleGetFeeApproval handles GET .../fees/approvals/{year_id}.
func handleGetFeeApproval(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		yearID := mux.Vars(r)["year_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResAcademicYear, yearID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		ap, err := a.FeesService.Approval(r.Context(), schoolID, yearID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, ap)
	}
}

// handleApproveFees handles POST .../fees/approvals/{year_id}: the fee
// committee approved the year's fees; they are locked from now on.
func handleApproveFees(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		yearID := mux.Vars(r)["year_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResAcademicYear, yearID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.ApproveRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		ap, err := a.FeesService.Approve(r.Context(), schoolID, yearID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, ap)
	}
}

// handleUnlockFees handles POST .../fees/approvals/{year_id}/unlock (ADMIN).
func handleUnlockFees(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		yearID := mux.Vars(r)["year_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResAcademicYear, yearID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.UnlockRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		ap, err := a.FeesService.Unlock(r.Context(), schoolID, yearID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, ap)
	}
}

// handleVerifyAuditLog handles GET .../audit-logs/verify: recomputes every
// sealed day of the school's audit log and the chain between days.
func handleVerifyAuditLog(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		res, err := a.AuditRecorder.Verify(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, res)
	}
}

// mayReadConcerns: ADMIN, PRINCIPAL and the school's designated
// child-protection officer.
func mayReadConcerns(r *http.Request, a *app.App, schoolID string) error {
	claims := ClaimsFromContext(r.Context())
	if isOffice(claims.Role) {
		return nil
	}
	st, err := a.SettingsService.Get(r.Context(), schoolID)
	if err != nil {
		return err
	}
	if st.ChildProtectionOfficerID != nil && *st.ChildProtectionOfficerID == claims.UserID {
		return nil
	}
	return apperrors.WithMessage(apperrors.ErrForbidden,
		"child-protection concerns are read only by the principal and the designated child-protection officer")
}

// handleReportConcern handles POST .../child-protection-concerns: any
// member of staff raises a concern about a student. The reporter gets a
// receipt, not the text back.
func handleReportConcern(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req childprotection.ReportRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if req.StudentID == "" {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentId is required"))
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, req.StudentID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		rec, err := a.ChildProtectionService.Report(r.Context(), schoolID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, rec)
	}
}

// handleListConcerns handles GET .../child-protection-concerns?status=.
func handleListConcerns(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := mayReadConcerns(r, a, schoolID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.ChildProtectionService.List(r.Context(), schoolID, r.URL.Query().Get("status"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if len(rows) > 0 {
			det := sensitiveRead{Fields: []string{"childProtectionConcern"}, Count: len(rows)}
			for _, c := range rows {
				det.StudentIDs = append(det.StudentIDs, c.StudentID)
			}
			recordRead(r, a, "child_protection_concern", "", det)
		}
		util.WriteOK(w, rows)
	}
}

// handleGetConcern handles GET .../child-protection-concerns/{concern_id}.
func handleGetConcern(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := mayReadConcerns(r, a, schoolID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.ChildProtectionService.Get(r.Context(), schoolID, mux.Vars(r)["concern_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordRead(r, a, "child_protection_concern", c.ID,
			sensitiveRead{Fields: []string{"childProtectionConcern"}, StudentIDs: []string{c.StudentID}, Count: 1})
		util.WriteOK(w, c)
	}
}

// handleUpdateConcern handles POST .../child-protection-concerns/{concern_id}/status.
func handleUpdateConcern(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := mayReadConcerns(r, a, schoolID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req childprotection.UpdateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.ChildProtectionService.Update(r.Context(), schoolID, mux.Vars(r)["concern_id"], ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, c)
	}
}

// handleSetPoliceVerification handles PUT .../users/{user_id}/police-verification.
func handleSetPoliceVerification(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := targetUser(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req records.PoliceVerificationRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.RecordsService.SetPoliceVerification(r.Context(), derefOr(u.SchoolID, ""), u.ID, req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, map[string]string{"userId": u.ID, "verifiedOn": req.VerifiedOn})
	}
}

// handleUnverifiedStaff handles GET .../police-verifications/missing?olderThanYears=.
func handleUnverifiedStaff(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		years := 0
		if v := r.URL.Query().Get("olderThanYears"); v != "" {
			if years, err = strconv.Atoi(v); err != nil {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload, "olderThanYears must be a number"))
				return
			}
		}
		rows, err := a.RecordsService.UnverifiedStaff(r.Context(), schoolID, years)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleAdmissionRegister handles GET .../admission-register?from=&to=:
// every student admitted, with leaving date and TC number.
func handleAdmissionRegister(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		q := r.URL.Query()
		rows, err := a.RecordsService.AdmissionRegister(r.Context(), schoolID, q.Get("from"), q.Get("to"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		det := sensitiveRead{Fields: []string{fieldDateOfBirth}}
		for _, e := range rows {
			if e.DateOfBirth != nil {
				det.StudentIDs = append(det.StudentIDs, e.UserID)
			}
		}
		if det.Count = len(det.StudentIDs); det.Count > 0 {
			recordRead(r, a, "student", "", det)
		}
		util.WriteOK(w, rows)
	}
}
