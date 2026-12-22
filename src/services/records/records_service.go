// Package records keeps school registers the law asks for: police
// verification of staff (child-safety directions of NCPCR and the Delhi
// Directorate of Education) and the admission and withdrawal register
// (Delhi School Education Rules 1973), kept for good.
package records

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/repository"
)

// Service implements the registers.
type Service struct {
	repo *repository.RecordsRepository
	now  func() time.Time
}

// NewService creates a records Service.
func NewService(repo *repository.RecordsRepository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// MaxVerificationRef bounds the certificate reference.
const MaxVerificationRef = 100

// PoliceVerificationRequest records a verification; VerifiedOn "" clears it.
type PoliceVerificationRequest struct {
	VerifiedOn string `json:"verifiedOn"` // YYYY-MM-DD, the date on the certificate
	Reference  string `json:"reference"`  // e.g. the police station and certificate number
}

func invalid(msg string) error { return apperrors.WithMessage(apperrors.ErrInvalidPayload, msg) }

// SetPoliceVerification records a staff member's police verification.
func (s *Service) SetPoliceVerification(ctx context.Context, schoolID, userID string, req PoliceVerificationRequest) error {
	var on *time.Time
	ref := strings.TrimSpace(req.Reference)
	if v := strings.TrimSpace(req.VerifiedOn); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return invalid("verifiedOn must be a date (YYYY-MM-DD)")
		}
		if t.After(s.now()) {
			return invalid("verifiedOn must not be in the future")
		}
		if n := utf8.RuneCountInString(ref); n < 3 || n > MaxVerificationRef {
			return invalid("reference must be 3 to 100 characters")
		}
		on = &t
	} else {
		ref = ""
	}
	ok, err := s.repo.SetPoliceVerification(ctx, schoolID, userID, on, ref)
	if err != nil {
		return err
	}
	if !ok {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "police verification is recorded for current staff only")
	}
	return nil
}

// UnverifiedStaff lists current staff with no police verification or, with
// olderThanYears > 0, one older than that.
func (s *Service) UnverifiedStaff(ctx context.Context, schoolID string, olderThanYears int) ([]repository.StaffVerification, error) {
	if olderThanYears < 0 || olderThanYears > 20 {
		return nil, invalid("olderThanYears must be between 0 and 20")
	}
	var cutoff *time.Time
	if olderThanYears > 0 {
		t := s.now().AddDate(-olderThanYears, 0, 0)
		cutoff = &t
	}
	rows, err := s.repo.UnverifiedStaff(ctx, schoolID, cutoff)
	if rows == nil {
		rows = []repository.StaffVerification{}
	}
	return rows, err
}

// AdmissionRegister lists the register; from/to are optional YYYY-MM-DD
// admission dates (to inclusive).
func (s *Service) AdmissionRegister(ctx context.Context, schoolID, from, to string) ([]repository.RegisterEntry, error) {
	var f, t *time.Time
	for _, x := range []struct {
		v   string
		dst **time.Time
		add int
	}{{from, &f, 0}, {to, &t, 1}} {
		if x.v == "" {
			continue
		}
		d, err := time.Parse("2006-01-02", x.v)
		if err != nil {
			return nil, invalid("from and to must be dates (YYYY-MM-DD)")
		}
		d = d.AddDate(0, 0, x.add)
		*x.dst = &d
	}
	rows, err := s.repo.AdmissionRegister(ctx, schoolID, f, t)
	if rows == nil {
		rows = []repository.RegisterEntry{}
	}
	return rows, err
}
