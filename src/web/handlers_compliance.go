package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/metrics"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/compliance"
	"vidhya-service/src/services/exam"
	"vidhya-service/src/util"
)

func handleRecordConsent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		var req compliance.ConsentRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, req.StudentUserID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.ComplianceService.RecordConsent(r.Context(), schoolID, claims.UserID, claims.Role, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, c)
	}
}

func handleListConsents(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.ComplianceService.ListConsents(r.Context(), studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleExportAttendanceCSV(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		csv, err := a.ComplianceService.ExportAttendanceCSV(r.Context(), studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(csv))
	}
}

func handleExportMarksCSV(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		csv, err := a.ComplianceService.ExportMarksCSV(r.Context(), studentID, publishedOnly(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(csv))
	}
}

// handleExportStudentData handles GET .../students/{student_id}/export:
// everything the school holds about the student (DPDP s.11, right of
// access), for the office or a parent of the student. Aadhaar stays masked;
// a parent sees published marks only.
func handleExportStudentData(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		data, err := a.ComplianceService.ExportStudentData(r.Context(), schoolID, studentID, publishedOnly(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		sections, err := sensitiveSections(r, a, studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		p, err := a.SensitiveService.Get(r.Context(), schoolID, studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		data.Sensitive = buildSensitiveView(r, a, p, sections)
		// A download of the whole record is a read of every sensitive field.
		recordRead(r, a, "student", studentID, sensitiveRead{
			Fields:     []string{fieldAddress, fieldBloodGroup, fieldDateOfBirth},
			StudentIDs: []string{studentID}, Count: 1, Export: true})
		util.WriteOK(w, data)
	}
}

// handleGiveConsent handles POST .../students/{student_id}/consents/parent:
// a parent gives or withdraws a consent in the app, having been shown the
// newest privacy notice (DPDP s.6, s.9).
func handleGiveConsent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		if claims.Role != model.RoleParent {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden,
				"only a parent can give consent here; the office records paper consents at POST /consents"))
			return
		}
		var req compliance.ParentConsentRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.ComplianceService.GiveConsent(r.Context(), schoolID, studentID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, c)
	}
}

// handleConsentHistory handles GET .../students/{student_id}/consents/history.
func handleConsentHistory(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.ComplianceService.ConsentHistory(r.Context(), schoolID, studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleGetRetentionPolicy(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		p, err := a.ComplianceService.GetRetentionPolicy(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, p)
	}
}

func handleUpsertRetentionPolicy(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var p model.DataRetentionPolicy
		if err := util.DecodeJSON(r, &p); err != nil {
			util.WriteError(w, r, err)
			return
		}
		p.SchoolID = schoolID
		if err := a.ComplianceService.UpsertRetentionPolicy(r.Context(), &p); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, p)
	}
}

func handleGetMarksheetPDF(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rc, ok := reportCard(w, r, a, schoolID, studentID)
		if !ok {
			return
		}
		metrics.Global().IncMarksheet()
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `inline; filename="report-card.pdf"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(exam.ReportCardPDF(rc))
	}
}

func handleGetMarksheetReport(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if rc, ok := reportCard(w, r, a, schoolID, studentID); ok {
			util.WriteOK(w, rc)
		}
	}
}

// reportCard loads a student's report card for ?academicYearId= (default:
// the current year), writing any error. The caller has run studentScope.
func reportCard(w http.ResponseWriter, r *http.Request, a *app.App, schoolID, studentID string) (*exam.ReportCard, bool) {
	yearID, err := yearParam(r, a, schoolID, false)
	if err != nil {
		util.WriteError(w, r, err)
		return nil, false
	}
	rc, err := a.ExamService.ReportCard(r.Context(), schoolID, studentID, yearID, publishedOnly(r))
	if err != nil {
		util.WriteError(w, r, err)
		return nil, false
	}
	return rc, true
}

// handleStudentsWithoutConsent handles GET .../consents/missing?consentType=:
// current students with no granted consent of that type (default
// DATA_PROCESSING), for the office to follow up.
func handleStudentsWithoutConsent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.ComplianceService.StudentsWithoutConsent(r.Context(), schoolID, r.URL.Query().Get("consentType"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}
