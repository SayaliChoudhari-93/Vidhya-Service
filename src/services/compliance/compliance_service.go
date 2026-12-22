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

// ConsentRequest is the payload for recording consent at the office, e.g.
// from the signed admission form. NoticeVersion is the privacy notice the
// parent was given (default: the newest); Verification says how the office
// knew the person was the parent (e.g. IN_PERSON_ID_CHECK).
type ConsentRequest struct {
	StudentUserID string `json:"studentUserId"`
	ConsentType   string `json:"consentType"`
	Granted       bool   `json:"granted"`
	NoticeVersion *int   `json:"noticeVersion,omitempty"`
	Verification  string `json:"verification,omitempty"`
}

// ParentConsentRequest is a parent giving or withdrawing consent in the
// app. Withdrawing is the same call with granted=false (DPDP s.6(4)).
type ParentConsentRequest struct {
	ConsentType string `json:"consentType"`
	Granted     bool   `json:"granted"`
	// NoticeVersion is the version the parent was shown; it must be the
	// newest, so nobody consents to a notice that has been replaced.
	NoticeVersion int `json:"noticeVersion"`
}

// Ways the office or the app knew the person was the child's parent
// (DPDP Rules 2025, Rule 10).
const (
	// VerifiedSchoolAccount: the parent signed in with the account the
	// school created and linked to the child after checking identity at
	// admission.
	VerifiedSchoolAccount = "SCHOOL_ISSUED_ACCOUNT"
	VerifiedInPerson      = "IN_PERSON_ID_CHECK"
	VerifiedSignedForm    = "SIGNED_FORM"
	VerifiedDigiLocker    = "DIGILOCKER"
)

// OfficeVerifications are the values the office may record.
var OfficeVerifications = []string{VerifiedInPerson, VerifiedSignedForm, VerifiedDigiLocker, VerifiedSchoolAccount}

// Processor is an organisation that processes the data for the school.
type Processor struct {
	Name     string `json:"name"`
	Purpose  string `json:"purpose"`
	Location string `json:"location"`
}

// Processors are the data processors named in every access export (DPDP
// s.11(1)(b)).
var Processors = []Processor{
	{Name: "Vidhya School ERP", Purpose: "School management software, on behalf of the school", Location: "India"},
	{Name: "Amazon Web Services", Purpose: "Hosting, database and backups", Location: "Mumbai, India (ap-south-1)"},
	{Name: "Amazon Simple Email Service", Purpose: "Sending school emails", Location: "Mumbai, India (ap-south-1)"},
}

// AttendanceDay is one day of attendance in an export.
type AttendanceDay struct {
	Date    string `json:"date"`
	Status  string `json:"status"`
	ClassID string `json:"classId"`
}

// StudentDataExport is everything the school holds about a student (DPDP
// s.11, right of access). The web layer adds the sensitive profile, masked.
type StudentDataExport struct {
	StudentUserID  string                 `json:"studentUserId"`
	ExportedAt     time.Time              `json:"exportedAt"`
	Profile        *model.StudentWithUser `json:"profile"`
	Attendance     []AttendanceDay        `json:"attendance"`
	Marks          []model.MarksheetEntry `json:"marks"`
	Fees           []model.StudentFee     `json:"fees"`
	Consents       []model.ConsentRecord  `json:"consents"`
	ConsentHistory []model.ConsentHistory `json:"consentHistory"`
	Requests       []model.DataRequest    `json:"requests"`
	Processors     []Processor            `json:"processors"`
	Sensitive      interface{}            `json:"sensitiveProfile,omitempty"`
}

// Service implements compliance operations.
type Service struct {
	pilotRepo      *repository.PilotRepository
	attendanceRepo *repository.AttendanceRepository
	examRepo       *repository.ExamRepository
	studentRepo    *repository.StudentRepository
	privacyRepo    *repository.PrivacyRepository
	now            func() time.Time
}

// NewService creates a compliance Service.
func NewService(
	pilotRepo *repository.PilotRepository,
	attendanceRepo *repository.AttendanceRepository,
	examRepo *repository.ExamRepository,
	studentRepo *repository.StudentRepository,
	privacyRepo *repository.PrivacyRepository,
) *Service {
	return &Service{
		pilotRepo:      pilotRepo,
		attendanceRepo: attendanceRepo,
		examRepo:       examRepo,
		studentRepo:    studentRepo,
		privacyRepo:    privacyRepo,
		now:            time.Now,
	}
}

// ConsentTypes lists the consent types a parent can give or withdraw.
var ConsentTypes = []string{ConsentDataProcessing, ConsentPhoto, ConsentPublicity, ConsentThirdPartySharing}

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

// RecordConsent records a consent given at the office (e.g. the signed
// admission form), with the notice version and how the parent was verified,
// and keeps the change in the consent history.
func (s *Service) RecordConsent(ctx context.Context, schoolID, grantedBy string, role model.Role, req ConsentRequest) (*model.ConsentRecord, error) {
	req.ConsentType = strings.ToUpper(strings.TrimSpace(req.ConsentType))
	if req.StudentUserID == "" || req.ConsentType == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentUserId and consentType are required")
	}
	if len(req.ConsentType) > 50 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "consentType is too long")
	}
	req.Verification = strings.ToUpper(strings.TrimSpace(req.Verification))
	if req.Verification != "" && !containsStr(OfficeVerifications, req.Verification) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
			"verification must be one of "+strings.Join(OfficeVerifications, ", "))
	}
	version, err := s.noticeVersion(ctx, schoolID, req.NoticeVersion)
	if err != nil {
		return nil, err
	}
	return s.saveConsent(ctx, schoolID, req.StudentUserID, req.ConsentType, req.Granted, version,
		model.ConsentMethodOffice, req.Verification, grantedBy, role)
}

// GiveConsent records a parent giving or withdrawing consent in the app.
// The parent must have been shown the newest privacy notice. The caller has
// checked that the parent is linked to the student and not blocked.
func (s *Service) GiveConsent(ctx context.Context, schoolID, studentID, parentID string, req ParentConsentRequest) (*model.ConsentRecord, error) {
	t := strings.ToUpper(strings.TrimSpace(req.ConsentType))
	if !containsStr(ConsentTypes, t) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "consentType must be one of "+strings.Join(ConsentTypes, ", "))
	}
	latest, err := s.privacyRepo.LatestNoticeVersion(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	if latest == 0 {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the school has not published a privacy notice yet")
	}
	if req.NoticeVersion != latest {
		return nil, apperrors.WithMessage(apperrors.ErrConflict,
			fmt.Sprintf("the privacy notice has changed; read version %d and try again", latest))
	}
	v := latest
	return s.saveConsent(ctx, schoolID, studentID, t, req.Granted, &v,
		model.ConsentMethodParentOnline, VerifiedSchoolAccount, parentID, model.RoleParent)
}

// noticeVersion checks a given version, or returns the newest (nil when
// the school has none yet: paper consents may predate the app).
func (s *Service) noticeVersion(ctx context.Context, schoolID string, v *int) (*int, error) {
	if v != nil {
		n, err := s.privacyRepo.Notice(ctx, schoolID, *v, "en")
		if err != nil {
			return nil, err
		}
		if n == nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "noticeVersion was not published by this school")
		}
		return v, nil
	}
	latest, err := s.privacyRepo.LatestNoticeVersion(ctx, schoolID)
	if err != nil || latest == 0 {
		return nil, err
	}
	return &latest, nil
}

func (s *Service) saveConsent(ctx context.Context, schoolID, studentID, consentType string, granted bool,
	version *int, method, verification, actorID string, role model.Role) (*model.ConsentRecord, error) {
	now := s.now().UTC()
	actor := actorID
	c := &model.ConsentRecord{
		ID: uuid.NewString(), SchoolID: schoolID, StudentUserID: studentID, ConsentType: consentType,
		Granted: granted, GrantedBy: &actor, RecordedAt: now, NoticeVersion: version, Method: method, Verification: verification,
	}
	h := &model.ConsentHistory{
		ID: uuid.NewString(), SchoolID: schoolID, StudentUserID: studentID, ConsentType: consentType, Granted: granted,
		NoticeVersion: version, Method: method, Verification: verification, ActorID: &actor, ActorRole: string(role), RecordedAt: now,
	}
	if err := s.privacyRepo.SaveConsent(ctx, c, h); err != nil {
		return nil, fmt.Errorf("compliance.saveConsent: %w", err)
	}
	return c, nil
}

// ConsentHistory lists every grant and withdrawal for a student.
func (s *Service) ConsentHistory(ctx context.Context, schoolID, studentID string) ([]model.ConsentHistory, error) {
	rows, err := s.privacyRepo.ConsentHistory(ctx, schoolID, studentID)
	if rows == nil {
		rows = []model.ConsentHistory{}
	}
	return rows, err
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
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

// ExportStudentData returns everything held about a student: profile,
// attendance, marks (published only for a parent), fees, consents and their
// history, data requests about the student, and who processes the data
// (DPDP s.11). The caller has run studentScope.
func (s *Service) ExportStudentData(ctx context.Context, schoolID, studentUserID string, publishedOnly bool) (*StudentDataExport, error) {
	wrap := func(err error) error { return fmt.Errorf("compliance.ExportStudentData: %w", err) }
	out := &StudentDataExport{StudentUserID: studentUserID, ExportedAt: s.now().UTC(), Processors: Processors}
	var err error
	if out.Profile, err = s.studentRepo.GetByUserID(ctx, studentUserID); err != nil {
		return nil, wrap(err)
	}
	att, err := s.attendanceRepo.ListForStudent(ctx, studentUserID, s.now().AddDate(-20, 0, 0), s.now())
	if err != nil {
		return nil, wrap(err)
	}
	out.Attendance = make([]AttendanceDay, 0, len(att))
	for _, a := range att {
		out.Attendance = append(out.Attendance, AttendanceDay{Date: a.Date.Format("2006-01-02"), Status: string(a.Status), ClassID: a.ClassID})
	}
	if out.Marks, err = s.examRepo.ListResultsForStudent(ctx, studentUserID, publishedOnly); err != nil {
		return nil, wrap(err)
	}
	if out.Fees, err = s.pilotRepo.ListStudentFees(ctx, studentUserID); err != nil {
		return nil, wrap(err)
	}
	if out.Consents, err = s.pilotRepo.ListConsents(ctx, studentUserID); err != nil {
		return nil, wrap(err)
	}
	if out.ConsentHistory, err = s.privacyRepo.ConsentHistory(ctx, schoolID, studentUserID); err != nil {
		return nil, wrap(err)
	}
	reqs, err := s.privacyRepo.Requests(ctx, schoolID, repository.RequestFilter{})
	if err != nil {
		return nil, wrap(err)
	}
	out.Requests = []model.DataRequest{}
	for _, r := range reqs {
		if r.SubjectUserID == studentUserID {
			out.Requests = append(out.Requests, r)
		}
	}
	if out.Marks == nil {
		out.Marks = []model.MarksheetEntry{}
	}
	if out.Fees == nil {
		out.Fees = []model.StudentFee{}
	}
	if out.Consents == nil {
		out.Consents = []model.ConsentRecord{}
	}
	if out.ConsentHistory == nil {
		out.ConsentHistory = []model.ConsentHistory{}
	}
	return out, nil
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
