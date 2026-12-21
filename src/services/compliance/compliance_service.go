// Package compliance implements consent records and data exports.
package compliance

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// ConsentRequest is the payload for recording consent.
type ConsentRequest struct {
	StudentUserID string `json:"studentUserId"`
	ConsentType   string `json:"consentType"`
	Granted       bool   `json:"granted"`
}

// StudentDataExport is a portable bundle of a student's records.
type StudentDataExport struct {
	StudentUserID string                `json:"studentUserId"`
	ExportedAt    time.Time             `json:"exportedAt"`
	Consents      []model.ConsentRecord `json:"consents"`
	Fees          []model.StudentFee    `json:"fees"`
}

// Service implements compliance operations.
type Service struct {
	pilotRepo      *repository.PilotRepository
	attendanceRepo *repository.AttendanceRepository
	examRepo       *repository.ExamRepository
	studentRepo    *repository.StudentRepository
}

// NewService creates a compliance Service.
func NewService(
	pilotRepo *repository.PilotRepository,
	attendanceRepo *repository.AttendanceRepository,
	examRepo *repository.ExamRepository,
	studentRepo *repository.StudentRepository,
) *Service {
	return &Service{
		pilotRepo:      pilotRepo,
		attendanceRepo: attendanceRepo,
		examRepo:       examRepo,
		studentRepo:    studentRepo,
	}
}

// Consent types the school records (DPDP Act 2023, s.9: verifiable consent
// of a parent for a child's data). Educational processing (admission,
// attendance, marks, fees, safety) is not held back for want of consent:
// the DPDP Rules exempt schools for those purposes, and refusing to mark
// attendance would break the school's own legal duties. Optional purposes
// (photos, publicity, sharing outside the school) need a granted consent.
const (
	ConsentDataProcessing    = "DATA_PROCESSING"     // the admission-time notice and consent
	ConsentPhoto             = "PHOTO"               // photos in school records and on notice boards
	ConsentPublicity         = "PUBLICITY"           // name/photo in newsletters, website, social media
	ConsentThirdPartySharing = "THIRD_PARTY_SHARING" // e.g. a transport or exam vendor
)

// StudentsWithoutConsent lists current students with no granted consent of
// the type, so the office can follow up with the families.
func (s *Service) StudentsWithoutConsent(ctx context.Context, schoolID, consentType string) ([]repository.StudentWithoutConsent, error) {
	consentType = strings.TrimSpace(consentType)
	if consentType == "" {
		consentType = ConsentDataProcessing
	}
	if len(consentType) > 50 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "consentType is too long")
	}
	rows, err := s.pilotRepo.StudentsWithoutConsent(ctx, schoolID, consentType)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []repository.StudentWithoutConsent{}
	}
	return rows, nil
}

// RecordConsent upserts a consent record.
func (s *Service) RecordConsent(ctx context.Context, schoolID, grantedBy string, req ConsentRequest) (*model.ConsentRecord, error) {
	if req.StudentUserID == "" || req.ConsentType == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentUserId and consentType are required")
	}
	c := &model.ConsentRecord{
		ID:            uuid.NewString(),
		SchoolID:      schoolID,
		StudentUserID: req.StudentUserID,
		ConsentType:   req.ConsentType,
		Granted:       req.Granted,
		GrantedBy:     &grantedBy,
		RecordedAt:    time.Now(),
	}
	if err := s.pilotRepo.UpsertConsent(ctx, c); err != nil {
		return nil, fmt.Errorf("compliance.RecordConsent: %w", err)
	}
	return c, nil
}

// GetConsent fetches a consent by student and type.
func (s *Service) GetConsent(ctx context.Context, studentUserID, consentType string) (*model.ConsentRecord, error) {
	c, err := s.pilotRepo.GetConsent(ctx, studentUserID, consentType)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("compliance.GetConsent: %w", err)
	}
	return c, nil
}

// ListConsents returns all consent records for a student.
func (s *Service) ListConsents(ctx context.Context, studentUserID string) ([]model.ConsentRecord, error) {
	return s.pilotRepo.ListConsents(ctx, studentUserID)
}

// DeleteConsent removes a consent record by ID.
func (s *Service) DeleteConsent(ctx context.Context, schoolID, id string) error {
	if err := s.pilotRepo.DeleteConsent(ctx, id); err != nil {
		return fmt.Errorf("compliance.DeleteConsent: %w", err)
	}
	return nil
}

// ExportAttendanceCSV returns attendance rows as CSV text for a student.
func (s *Service) ExportAttendanceCSV(ctx context.Context, studentUserID string) (string, error) {
	from := time.Now().AddDate(-10, 0, 0)
	to := time.Now()
	records, err := s.attendanceRepo.ListForStudent(ctx, studentUserID, from, to)
	if err != nil {
		return "", fmt.Errorf("compliance.ExportAttendanceCSV: %w", err)
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"date", "status", "classId"})
	for _, rec := range records {
		_ = w.Write([]string{
			rec.Date.Format("2006-01-02"),
			string(rec.Status),
			rec.ClassID,
		})
	}
	w.Flush()
	return b.String(), nil
}

// ExportMarksCSV returns exam results as CSV text for a student; with
// publishedOnly, only results of published exams.
func (s *Service) ExportMarksCSV(ctx context.Context, studentUserID string, publishedOnly bool) (string, error) {
	results, err := s.examRepo.ListResultsForStudent(ctx, studentUserID, publishedOnly)
	if err != nil {
		return "", fmt.Errorf("compliance.ExportMarksCSV: %w", err)
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"examId", "examName", "marksObtained", "grade", "maxMarks"})
	for _, res := range results {
		_ = w.Write([]string{
			res.ExamID,
			csvSafe(res.ExamName),
			fmt.Sprintf("%.2f", res.MarksObtained),
			res.Grade,
			fmt.Sprintf("%.2f", res.MaxMarks),
		})
	}
	w.Flush()
	return b.String(), nil
}

// ExportStudentData returns a JSON-friendly export bundle.
func (s *Service) ExportStudentData(ctx context.Context, studentUserID string) (*StudentDataExport, error) {
	consents, err := s.pilotRepo.ListConsents(ctx, studentUserID)
	if err != nil {
		return nil, fmt.Errorf("compliance.ExportStudentData: %w", err)
	}
	fees, err := s.pilotRepo.ListStudentFees(ctx, studentUserID)
	if err != nil {
		return nil, fmt.Errorf("compliance.ExportStudentData: %w", err)
	}
	return &StudentDataExport{
		StudentUserID: studentUserID,
		ExportedAt:    time.Now(),
		Consents:      consents,
		Fees:          fees,
	}, nil
}

// GetRetentionPolicy returns the school's data retention policy.
func (s *Service) GetRetentionPolicy(ctx context.Context, schoolID string) (*model.DataRetentionPolicy, error) {
	p, err := s.pilotRepo.GetRetentionPolicy(ctx, schoolID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &model.DataRetentionPolicy{
				SchoolID:         schoolID,
				AttendanceYears:  7,
				ExamResultsYears: 7,
				AuditLogYears:    3,
				UpdatedAt:        time.Now(),
			}, nil
		}
		return nil, fmt.Errorf("compliance.GetRetentionPolicy: %w", err)
	}
	return p, nil
}

// UpsertRetentionPolicy saves retention settings for a school.
func (s *Service) UpsertRetentionPolicy(ctx context.Context, p *model.DataRetentionPolicy) error {
	// Logs of processing must outlive the data they describe and be kept at
	// least a year (DPDP Rules); keeping them longer than 10 is not needed.
	if p.AuditLogYears < 1 || p.AuditLogYears > 10 {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "auditLogYears must be between 1 and 10")
	}
	p.UpdatedAt = time.Now()
	return s.pilotRepo.UpsertRetentionPolicy(ctx, p)
}

// csvSafe stops spreadsheet programs from running a cell typed by a user as
// a formula (CSV injection): such cells get a leading apostrophe.
func csvSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
