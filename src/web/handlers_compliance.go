package web

import (
	"fmt"
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/metrics"
	"vidhya-service/src/services/compliance"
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
		c, err := a.ComplianceService.RecordConsent(r.Context(), schoolID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, c)
	}
}

func handleListConsents(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := resolveSchoolID(r); err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		if err := ensureSelfOrParentOrStaff(r, a, studentID); err != nil {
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
		if _, err := resolveSchoolID(r); err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		if err := ensureSelfOrParentOrStaff(r, a, studentID); err != nil {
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
		if _, err := resolveSchoolID(r); err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		if err := ensureSelfOrParentOrStaff(r, a, studentID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		csv, err := a.ComplianceService.ExportMarksCSV(r.Context(), studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(csv))
	}
}

func handleExportStudentData(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := resolveSchoolID(r); err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		if err := ensureSelfOrParentOrStaff(r, a, studentID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		data, err := a.ComplianceService.ExportStudentData(r.Context(), studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, data)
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
		if _, err := resolveSchoolID(r); err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		if err := ensureSelfOrParentOrStaff(r, a, studentID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		marksheet, err := a.ExamService.Marksheet(r.Context(), studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		metrics.Global().IncMarksheet()
		body := fmt.Sprintf("%%PDF-1.1\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\nMarksheet for student %s entries=%d\n",
			studentID, len(marksheet.Entries))
		w.Header().Set("Content-Type", "application/pdf")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}
}

func handleGetMarksheetReport(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := resolveSchoolID(r); err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		if err := ensureSelfOrParentOrStaff(r, a, studentID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		marksheet, err := a.ExamService.Marksheet(r.Context(), studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, marksheet)
	}
}
