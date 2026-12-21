package parent

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// BlockRequest bars a parent from a child, e.g. under a court order or a
// child-protection decision.
type BlockRequest struct {
	ParentUserID   string `json:"parentUserId"`
	Reason         string `json:"reason"`                   // 10-500 characters
	OrderReference string `json:"orderReference,omitempty"` // e.g. court and case number
}

// LiftRequest ends a block.
type LiftRequest struct {
	Reason string `json:"reason"` // 10-500 characters
}

func checkReason(r string) (string, error) {
	r = strings.TrimSpace(r)
	if n := utf8.RuneCountInString(r); n < 10 || n > 500 {
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "reason must be 10 to 500 characters")
	}
	return r, nil
}

// Block stops the parent from seeing the child, from getting the child's
// class notices and from being offered to teachers as a contact. It takes
// effect on the parent's next request. The caller has checked that both
// belong to the school.
func (s *Service) Block(ctx context.Context, schoolID, studentID, actorID string, req BlockRequest) (*model.ParentAccessBlock, error) {
	reason, err := checkReason(req.Reason)
	if err != nil {
		return nil, err
	}
	ref := strings.TrimSpace(req.OrderReference)
	if utf8.RuneCountInString(ref) > 200 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "orderReference must be at most 200 characters")
	}
	exists, err := s.parentRepo.ActiveBlockExists(ctx, schoolID, req.ParentUserID, studentID)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this parent is already blocked from this student")
	}
	actor := actorID
	b := &model.ParentAccessBlock{
		ID: uuid.NewString(), SchoolID: schoolID, ParentUserID: req.ParentUserID, StudentUserID: studentID,
		Reason: reason, OrderReference: ref, BlockedBy: &actor, CreatedAt: time.Now(),
	}
	if err := s.parentRepo.CreateBlock(ctx, b); err != nil {
		if t := apperrors.TranslateDBError(err); t != err {
			return nil, t
		}
		return nil, err
	}
	return b, nil
}

// Lift ends an active block (the order was set aside or expired).
func (s *Service) Lift(ctx context.Context, schoolID, studentID, blockID, actorID string, req LiftRequest) error {
	reason, err := checkReason(req.Reason)
	if err != nil {
		return err
	}
	ok, err := s.parentRepo.LiftBlock(ctx, schoolID, studentID, blockID, actorID, reason, time.Now())
	if err != nil {
		return err
	}
	if !ok {
		return apperrors.WithMessage(apperrors.ErrNotFound, "no active block with this id for this student")
	}
	return nil
}

// Blocks lists a student's blocks, newest first.
func (s *Service) Blocks(ctx context.Context, schoolID, studentID string, activeOnly bool) ([]repository.ParentBlockRow, error) {
	return s.parentRepo.BlocksOf(ctx, schoolID, studentID, activeOnly)
}
