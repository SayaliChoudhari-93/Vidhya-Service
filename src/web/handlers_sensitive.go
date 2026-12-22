package web

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/services/sensitive"
	"vidhya-service/src/util"
)

// Aadhaar, social category and medical details (DATA-08). Who sees what:
//
//	section        ADMIN PRINCIPAL  class   other      ACCOUNTANT  student /
//	                                teacher teachers*              parent
//	aadhaar        masked (XXXX-XXXX-1234); full number only via reveal,
//	               ADMIN/PRINCIPAL, with a reason, audited    -   masked
//	category, RTE  yes   yes        -       -          yes         yes
//	healthAlerts   yes   yes        yes     yes        -           yes
//	medicalNotes   yes   yes        yes     -          -           yes
//	accommodations yes   yes        yes     yes        -           yes
//
// * teachers of a division the student is in (studentScope already refuses
// the rest). healthAlerts are allergies and emergency conditions: every
// teacher of the child needs them, on trips and on the sports field too.
// accommodations are what a child with a disability needs in class and in
// exams (RPwD Act 2016 s.16), so every teacher of the child sees them too.
// STAFF (custom roles) sees none of it.
const (
	sectionAadhaar        = "aadhaar"
	sectionCategory       = "category"
	sectionHealthAlerts   = "healthAlerts"
	sectionMedicalNotes   = "medicalNotes"
	sectionAccommodations = "accommodations"
)

// sensitiveProfileView is what a caller receives. Sections lists what the
// caller may see, so a client can tell "nothing recorded" from "hidden".
type sensitiveProfileView struct {
	StudentID           string     `json:"studentId"`
	Sections            []string   `json:"sections"`
	Aadhaar             string     `json:"aadhaar,omitempty"`
	Category            string     `json:"category,omitempty"`
	RTEQuota            *bool      `json:"rteQuota,omitempty"`
	Allergies           string     `json:"allergies,omitempty"`
	EmergencyConditions string     `json:"emergencyConditions,omitempty"`
	MedicalNotes        string     `json:"medicalNotes,omitempty"`
	Accommodations      string     `json:"accommodations,omitempty"`
	UpdatedAt           *time.Time `json:"updatedAt,omitempty"`
}

// sensitiveSections returns the sections the caller may read for a student
// who has already passed studentScope.
func sensitiveSections(r *http.Request, a *app.App, studentID string) ([]string, error) {
	claims := ClaimsFromContext(r.Context())
	switch claims.Role {
	case model.RoleAdmin, model.RolePrincipal, model.RoleStudent, model.RoleParent:
		return []string{sectionAadhaar, sectionCategory, sectionHealthAlerts, sectionMedicalNotes, sectionAccommodations}, nil
	case model.RoleAccountant:
		return []string{sectionCategory}, nil
	case model.RoleTeacher:
		d, err := newDOBReaders(r.Context(), a)
		if err != nil {
			return nil, err
		}
		classID, err := a.Tenant.ClassOfStudent(r.Context(), studentID)
		if err != nil {
			return nil, err
		}
		if classID != "" && d.classTeach[classID] {
			return []string{sectionHealthAlerts, sectionMedicalNotes, sectionAccommodations}, nil
		}
		return []string{sectionHealthAlerts, sectionAccommodations}, nil
	}
	return []string{}, nil
}

// buildSensitiveView keeps only the allowed sections and records the read
// of whatever non-empty value is returned.
func buildSensitiveView(r *http.Request, a *app.App, p sensitive.Profile, sections []string) sensitiveProfileView {
	v := sensitiveProfileView{StudentID: p.StudentID, Sections: sections, UpdatedAt: p.UpdatedAt}
	var fields []string
	for _, s := range sections {
		switch s {
		case sectionAadhaar:
			if v.Aadhaar = p.MaskedAadhaar(); v.Aadhaar != "" {
				fields = append(fields, "aadhaarMasked")
			}
		case sectionCategory:
			if p.Category != "" || p.RTEQuota {
				v.Category = p.Category
				rte := p.RTEQuota
				v.RTEQuota = &rte
				fields = append(fields, "category")
			}
		case sectionHealthAlerts:
			v.Allergies, v.EmergencyConditions = p.Allergies, p.EmergencyConditions
			if p.Allergies != "" {
				fields = append(fields, "allergies")
			}
			if p.EmergencyConditions != "" {
				fields = append(fields, "emergencyConditions")
			}
		case sectionMedicalNotes:
			if v.MedicalNotes = p.MedicalNotes; v.MedicalNotes != "" {
				fields = append(fields, "medicalNotes")
			}
		case sectionAccommodations:
			if v.Accommodations = p.Accommodations; v.Accommodations != "" {
				fields = append(fields, "accommodations")
			}
		}
	}
	if len(fields) > 0 {
		recordRead(r, a, "student", p.StudentID, sensitiveRead{Fields: fields, StudentIDs: []string{p.StudentID}, Count: 1})
	}
	return v
}

// handleGetSensitiveProfile handles GET .../students/{student_id}/sensitive-profile.
func handleGetSensitiveProfile(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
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
		util.WriteOK(w, buildSensitiveView(r, a, p, sections))
	}
}

// handleUpdateSensitiveProfile handles PUT .../students/{student_id}/sensitive-profile.
// ADMIN and PRINCIPAL may change everything; a PARENT of the student may
// change the medical details (allergies, emergency conditions, notes,
// accommodations) directly, without approval. A minority institution
// cannot record an RTE quota admission. Every change is in the audit log (the PUT
// row names the student; the values are never logged).
func handleUpdateSensitiveProfile(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req sensitive.Update
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		if claims.Role == model.RoleParent && req.OfficeFields() {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrForbidden,
				"parents may update medical details; Aadhaar and category are recorded by the school office"))
			return
		}
		if req.RTEQuota != nil && *req.RTEQuota {
			st, err := a.SettingsService.Get(r.Context(), schoolID)
			if err != nil {
				util.WriteError(w, r, err)
				return
			}
			if st.MinorityInstitution {
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload,
					"this school is a minority institution: the RTE 25% quota does not apply to it (Art. 30)"))
				return
			}
		}
		p, err := a.SensitiveService.Save(r.Context(), schoolID, studentID, claims.UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		sections, err := sensitiveSections(r, a, studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, buildSensitiveView(r, a, p, sections))
	}
}

// revealAadhaarRequest is the body of the reveal call.
type revealAadhaarRequest struct {
	Reason string `json:"reason"`
}

// Reason length for revealing an Aadhaar number, in characters.
const (
	minRevealReason = 10
	maxRevealReason = 300
)

// handleRevealAadhaar handles POST .../students/{student_id}/aadhaar/reveal:
// the full number, for ADMIN and PRINCIPAL only, with a written reason
// (e.g. "Board registration form for class X"). The reason, who asked and
// when are written to the audit log as a SENSITIVE_READ row.
func handleRevealAadhaar(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req revealAadhaarRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		req.Reason = strings.TrimSpace(req.Reason)
		if n := utf8.RuneCountInString(req.Reason); n < minRevealReason || n > maxRevealReason {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrInvalidPayload,
				"give a reason of 10 to 300 characters for revealing the Aadhaar number"))
			return
		}
		number, err := a.SensitiveService.RevealAadhaar(r.Context(), schoolID, studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordRead(r, a, "student", studentID, aadhaarReveal{
			sensitiveRead: sensitiveRead{Fields: []string{"aadhaarFull"}, StudentIDs: []string{studentID}, Count: 1},
			Reason:        req.Reason,
		})
		util.WriteOK(w, map[string]string{"studentId": studentID, "aadhaar": number})
	}
}

// aadhaarReveal is the details JSON of the audit row of a reveal.
type aadhaarReveal struct {
	sensitiveRead
	Reason string `json:"reason"`
}
