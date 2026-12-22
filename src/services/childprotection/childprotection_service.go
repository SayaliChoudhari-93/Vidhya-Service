// Package childprotection records concerns about a child's safety (POCSO
// Act 2012 s.19-21; NCPCR Manual on Safety and Security of Children in
// Schools). Any staff member can raise one; only ADMIN, PRINCIPAL and the
// school's designated child-protection officer can read them (the web layer
// decides). The account and the police reference are encrypted at rest
// under PII_ENCRYPTION_KEY, bound to the concern, so neither a database dump
// nor a backup discloses the child's identity with the account (POCSO
// s.23, JJ Act s.74). See DATA-08 and docs/architecture/legal-compliance.md.
package childprotection

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// PoliceReportWindow is how soon the school should report to the police or
// the Special Juvenile Police Unit. POCSO s.19 says "without delay"; the
// app flags a concern still unreported after a day.
const PoliceReportWindow = 24 * time.Hour

// Text limits, in characters.
const (
	MaxDescription = 4000
	MaxReference   = 200
	MaxClosureNote = 2000
)

// Field contexts: each ciphertext is bound to "<field>:<concern id>".
const (
	ctxDescription = "cp-description"
	ctxReference   = "cp-police-reference"
	ctxClosure     = "cp-closure-note"
)

// Service records and reads concerns.
type Service struct {
	repo *repository.ChildProtectionRepository
	box  *util.SecretBox
	now  func() time.Time
}

// NewService builds the service; key is PII_ENCRYPTION_KEY.
func NewService(repo *repository.ChildProtectionRepository, key string) (*Service, error) {
	if len(key) < 16 {
		return nil, errors.New("childprotection.NewService: PII encryption key is missing or too short")
	}
	box, err := util.NewSecretBox("vidhya-child-protection:" + key)
	if err != nil {
		return nil, fmt.Errorf("childprotection.NewService: %w", err)
	}
	return &Service{repo: repo, box: box, now: time.Now}, nil
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Concern is a decrypted concern.
type Concern struct {
	ID                string     `json:"id"`
	StudentID         string     `json:"studentId"`
	StudentName       string     `json:"studentName"`
	ReportedBy        *string    `json:"reportedBy,omitempty"`
	ReportedAt        time.Time  `json:"reportedAt"`
	Description       string     `json:"description"`
	Status            string     `json:"status"`
	PoliceReportDueBy time.Time  `json:"policeReportDueBy"`
	PoliceOverdue     bool       `json:"policeOverdue"`
	PoliceReportedAt  *time.Time `json:"policeReportedAt,omitempty"`
	PoliceReference   string     `json:"policeReference,omitempty"`
	ClosedAt          *time.Time `json:"closedAt,omitempty"`
	ClosureNote       string     `json:"closureNote,omitempty"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

// Receipt is what the person who raised a concern gets back: no copy of
// the account, so it does not linger on their device.
type Receipt struct {
	ID         string    `json:"id"`
	ReportedAt time.Time `json:"reportedAt"`
	Status     string    `json:"status"`
}

// ReportRequest raises a concern.
type ReportRequest struct {
	StudentID   string `json:"studentId"`
	Description string `json:"description"`
}

func checkText(v *string, min, max int, name string) error {
	*v = strings.TrimSpace(*v)
	n := utf8.RuneCountInString(*v)
	if n < min || n > max {
		if min == 0 {
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("%s must be at most %d characters", name, max))
		}
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("%s must be %d to %d characters", name, min, max))
	}
	for _, r := range *v {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' {
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, name+" must not contain control characters")
		}
	}
	return nil
}

// Report stores a concern. The caller has checked the student belongs to
// the school.
func (s *Service) Report(ctx context.Context, schoolID, reporterID string, req ReportRequest) (*Receipt, error) {
	if err := checkText(&req.Description, 20, MaxDescription, "description"); err != nil {
		return nil, err
	}
	id := uuid.NewString()
	enc, err := s.box.SealFor(req.Description, ctxDescription+":"+id)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	reporter := reporterID
	c := &model.ChildProtectionConcern{
		ID: id, SchoolID: schoolID, StudentUserID: req.StudentID, ReportedBy: &reporter, ReportedAt: now,
		DescriptionEnc: enc, Status: model.ConcernOpen, UpdatedBy: &reporter, UpdatedAt: now,
	}
	if err := s.repo.Create(ctx, c); err != nil {
		return nil, apperrors.TranslateDBError(err)
	}
	return &Receipt{ID: id, ReportedAt: now, Status: c.Status}, nil
}

func (s *Service) open(enc *string, field, id string) (string, error) {
	if enc == nil {
		return "", nil
	}
	return s.box.OpenFor(*enc, field+":"+id)
}

func (s *Service) decrypt(row *repository.ConcernRow) (*Concern, error) {
	c := &Concern{
		ID: row.ID, StudentID: row.StudentUserID, StudentName: strings.TrimSpace(row.FirstName + " " + row.LastName),
		ReportedBy: row.ReportedBy, ReportedAt: row.ReportedAt, Status: row.Status,
		PoliceReportDueBy: row.ReportedAt.Add(PoliceReportWindow), PoliceReportedAt: row.PoliceReportedAt,
		ClosedAt: row.ClosedAt, UpdatedAt: row.UpdatedAt,
	}
	var err error
	desc := row.DescriptionEnc
	if c.Description, err = s.open(&desc, ctxDescription, row.ID); err != nil {
		return nil, err
	}
	if c.PoliceReference, err = s.open(row.PoliceReferenceEnc, ctxReference, row.ID); err != nil {
		return nil, err
	}
	if c.ClosureNote, err = s.open(row.ClosureNoteEnc, ctxClosure, row.ID); err != nil {
		return nil, err
	}
	c.PoliceOverdue = c.Status == model.ConcernOpen && s.now().After(c.PoliceReportDueBy)
	return c, nil
}

// List returns the school's concerns, decrypted; status "" for all.
func (s *Service) List(ctx context.Context, schoolID, status string) ([]Concern, error) {
	status = strings.ToUpper(strings.TrimSpace(status))
	if status != "" && status != model.ConcernOpen && status != model.ConcernReported && status != model.ConcernClosed {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "status must be OPEN, REPORTED or CLOSED")
	}
	rows, err := s.repo.List(ctx, schoolID, status)
	if err != nil {
		return nil, err
	}
	out := make([]Concern, 0, len(rows))
	for i := range rows {
		c, err := s.decrypt(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, nil
}

// Get returns one concern, decrypted.
func (s *Service) Get(ctx context.Context, schoolID, id string) (*Concern, error) {
	row, err := s.repo.Get(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "concern not found")
	}
	if err != nil {
		return nil, err
	}
	return s.decrypt(row)
}

// UpdateRequest records the report to the police, or closes the concern.
type UpdateRequest struct {
	Status           string     `json:"status"`
	PoliceReportedAt *time.Time `json:"policeReportedAt,omitempty"`
	PoliceReference  string     `json:"policeReference,omitempty"`
	ClosureNote      string     `json:"closureNote,omitempty"`
}

// Update moves a concern on: OPEN -> REPORTED (with when and the police
// reference) -> CLOSED (with a note). A concern can also be CLOSED from OPEN
// when the officer finds nothing to report, with a note saying why.
func (s *Service) Update(ctx context.Context, schoolID, id, actorID string, req UpdateRequest) (*Concern, error) {
	row, err := s.repo.Get(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "concern not found")
	}
	if err != nil {
		return nil, err
	}
	c := row.ChildProtectionConcern
	if c.Status == model.ConcernClosed {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this concern is closed")
	}
	now := s.now().UTC()
	switch strings.ToUpper(strings.TrimSpace(req.Status)) {
	case model.ConcernReported:
		if c.Status != model.ConcernOpen {
			return nil, apperrors.WithMessage(apperrors.ErrConflict, "this concern was already reported")
		}
		if req.PoliceReportedAt == nil || req.PoliceReportedAt.Before(c.ReportedAt.Add(-time.Minute)) || req.PoliceReportedAt.After(now.Add(5*time.Minute)) {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "policeReportedAt is required, after the concern was raised and not in the future")
		}
		if err := checkText(&req.PoliceReference, 3, MaxReference, "policeReference"); err != nil {
			return nil, err
		}
		enc, err := s.box.SealFor(req.PoliceReference, ctxReference+":"+id)
		if err != nil {
			return nil, err
		}
		t := req.PoliceReportedAt.UTC()
		c.Status, c.PoliceReportedAt, c.PoliceReferenceEnc = model.ConcernReported, &t, &enc
	case model.ConcernClosed:
		if err := checkText(&req.ClosureNote, 10, MaxClosureNote, "closureNote"); err != nil {
			return nil, err
		}
		enc, err := s.box.SealFor(req.ClosureNote, ctxClosure+":"+id)
		if err != nil {
			return nil, err
		}
		c.Status, c.ClosedAt, c.ClosureNoteEnc = model.ConcernClosed, &now, &enc
	default:
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "status must be REPORTED or CLOSED")
	}
	actor := actorID
	c.UpdatedBy, c.UpdatedAt = &actor, now
	if err := s.repo.Save(ctx, &c); err != nil {
		return nil, err
	}
	return s.Get(ctx, schoolID, id)
}
