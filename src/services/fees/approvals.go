package fees

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
)

// Fee approval and lock (DATA-13). Under the Delhi School Education
// (Transparency in Fixation and Regulation of Fees) Act 2025, a school's
// fees are approved by its fee regulation committee and may not be raised
// without approval. Recording the approval of a year locks that year's
// fees: no new fee item or plan, no change to an item's amount, no deleted
// plan and no change to the late-fee policy. Billing students from the
// approved plans, concessions and waivers go on as before. Only ADMIN can
// unlock a year, with a written reason, and every step is in the audit log.

// ApproveRequest records the committee's approval.
type ApproveRequest struct {
	ApprovedOn string `json:"approvedOn"` // YYYY-MM-DD
	ApprovedBy string `json:"approvedBy"` // e.g. "School Level Fee Regulation Committee"
	Reference  string `json:"reference,omitempty"`
}

// UnlockRequest unlocks a year's fees.
type UnlockRequest struct {
	Reason string `json:"reason"`
}

// Approval returns a year's fee approval.
func (s *Service) Approval(ctx context.Context, schoolID, yearID string) (*model.FeeApproval, error) {
	a, err := s.fees.Approval(ctx, schoolID, yearID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "the fees of this academic year have not been approved yet")
	}
	return a, err
}

// Approve records the approval of a year's fees and locks them. The caller
// has checked the year belongs to the school.
func (s *Service) Approve(ctx context.Context, schoolID, yearID, actorID string, req ApproveRequest) (*model.FeeApproval, error) {
	on, err := time.Parse("2006-01-02", strings.TrimSpace(req.ApprovedOn))
	if err != nil {
		return nil, invalid("approvedOn must be a date (YYYY-MM-DD)")
	}
	if on.After(s.now()) {
		return nil, invalid("approvedOn must not be in the future")
	}
	by := strings.TrimSpace(req.ApprovedBy)
	if n := utf8.RuneCountInString(by); n < 3 || n > 200 {
		return nil, invalid("approvedBy must be 3 to 200 characters")
	}
	ref := strings.TrimSpace(req.Reference)
	if utf8.RuneCountInString(ref) > 200 {
		return nil, invalid("reference must be at most 200 characters")
	}
	cur, err := s.fees.Approval(ctx, schoolID, yearID)
	if err == nil && cur.Locked {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the fees of this academic year are already approved and locked")
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("fees.Approve: %w", err)
	}
	actor := actorID
	a := &model.FeeApproval{
		AcademicYearID: yearID, SchoolID: schoolID, ApprovedOn: on, ApprovedBy: by, Reference: ref,
		Locked: true, RecordedBy: &actor, RecordedAt: s.now().UTC(),
	}
	if err := s.fees.SaveApproval(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

// Unlock unlocks a year's fees so they can be changed, e.g. after the
// committee approves a revision. The approval stays on record.
func (s *Service) Unlock(ctx context.Context, schoolID, yearID, actorID string, req UnlockRequest) (*model.FeeApproval, error) {
	reason := strings.TrimSpace(req.Reason)
	if n := utf8.RuneCountInString(reason); n < 10 || n > 500 {
		return nil, invalid("reason must be 10 to 500 characters")
	}
	a, err := s.Approval(ctx, schoolID, yearID)
	if err != nil {
		return nil, err
	}
	if !a.Locked {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the fees of this academic year are not locked")
	}
	now := s.now().UTC()
	actor := actorID
	a.Locked, a.UnlockedBy, a.UnlockedAt, a.UnlockReason = false, &actor, &now, reason
	if err := s.fees.SaveApproval(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

// checkUnlocked refuses a change to the fees of a locked year. yearID ""
// (an item for no particular year) is never locked.
func (s *Service) checkUnlocked(ctx context.Context, schoolID, yearID string) error {
	if yearID == "" {
		return nil
	}
	a, err := s.fees.Approval(ctx, schoolID, yearID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("fees.checkUnlocked: %w", err)
	}
	if !a.Locked {
		return nil
	}
	return apperrors.WithMessage(apperrors.ErrConflict, fmt.Sprintf(
		"the fees of this academic year were approved on %s by %s and are locked; an administrator must unlock them first",
		a.ApprovedOn.Format("2006-01-02"), a.ApprovedBy))
}

func yearOf(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
