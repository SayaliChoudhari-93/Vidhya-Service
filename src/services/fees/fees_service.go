// Package fees implements fee items, student fee assignment, and payments.
package fees

import (
	"context"
	"errors"
	"fmt"
	"time"
	"vidhya-service/src/services/familynotify"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// CreateFeeItemRequest is the payload for defining a fee item.
type CreateFeeItemRequest struct {
	AcademicYearID *string `json:"academicYearId,omitempty"`
	Name           string  `json:"name"`
	Amount         float64 `json:"amount"`
}

// AssignStudentFeeRequest assigns a fee to a student.
type AssignStudentFeeRequest struct {
	StudentUserID string  `json:"studentUserId"`
	FeeItemID     string  `json:"feeItemId"`
	AmountDue     float64 `json:"amountDue,omitempty"`
	DueDate       *string `json:"dueDate,omitempty"`
}

// RecordPaymentRequest records a payment against one student fee row. It is
// kept for existing clients; new clients use Collect, which can pay several
// rows with one receipt.
type RecordPaymentRequest struct {
	Amount    float64 `json:"amount"`
	Mode      string  `json:"mode,omitempty"`
	Reference string  `json:"reference,omitempty"`
	PaidOn    string  `json:"paidOn,omitempty"`
	Note      string  `json:"note,omitempty"`
}

type feeRepo = repository.FeeRepository

// Service implements fee management.
type Service struct {
	repo    *repository.PilotRepository
	fees    *repository.FeeRepository
	now     func() time.Time
	notices *familynotify.Notifier // nil: families are not told (tests)
}

// NewService creates a fees Service.
func NewService(repo *repository.PilotRepository, fees *repository.FeeRepository) *Service {
	return &Service{repo: repo, fees: fees, now: time.Now}
}

// in returns a copy of the service that reads and writes through tx, so
// helpers called inside a transaction do not use a second connection.
func (s *Service) in(tx *feeRepo) *Service {
	c := *s
	c.fees = tx
	return &c
}

// SetClock replaces the clock; for tests.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// CreateFeeItem defines a new fee category.
func (s *Service) CreateFeeItem(ctx context.Context, schoolID string, req CreateFeeItemRequest) (*model.FeeItem, error) {
	if req.Name == "" || req.Amount <= 0 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name and positive amount are required")
	}
	if err := s.checkUnlocked(ctx, schoolID, yearOf(req.AcademicYearID)); err != nil {
		return nil, err
	}
	item := &model.FeeItem{
		ID:             uuid.NewString(),
		SchoolID:       schoolID,
		AcademicYearID: req.AcademicYearID,
		Name:           req.Name,
		Amount:         req.Amount,
	}
	if err := s.repo.CreateFeeItem(ctx, item); err != nil {
		return nil, fmt.Errorf("fees.CreateFeeItem: %w", err)
	}
	return item, nil
}

// ListFeeItems returns fee items for a school.
func (s *Service) ListFeeItems(ctx context.Context, schoolID string) ([]model.FeeItem, error) {
	return s.repo.ListFeeItems(ctx, schoolID)
}

// AssignStudentFee assigns a fee item to a student.
func (s *Service) AssignStudentFee(ctx context.Context, schoolID string, req AssignStudentFeeRequest) (*model.StudentFee, error) {
	if req.StudentUserID == "" || req.FeeItemID == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentUserId and feeItemId are required")
	}
	amountDue := req.AmountDue
	if amountDue <= 0 {
		items, err := s.repo.ListFeeItems(ctx, schoolID)
		if err != nil {
			return nil, fmt.Errorf("fees.AssignStudentFee: %w", err)
		}
		for _, it := range items {
			if it.ID == req.FeeItemID {
				amountDue = it.Amount
				break
			}
		}
		if amountDue <= 0 {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "amountDue is required when fee item not found")
		}
	}
	sf := &model.StudentFee{
		ID:            uuid.NewString(),
		SchoolID:      schoolID,
		StudentUserID: req.StudentUserID,
		FeeItemID:     req.FeeItemID,
		AmountDue:     amountDue,
		AmountPaid:    0,
		Status:        "DUE",
	}
	if req.DueDate != nil {
		d, err := time.Parse("2006-01-02", *req.DueDate)
		if err != nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "dueDate must be YYYY-MM-DD")
		}
		sf.DueDate = &d
	}
	if err := s.repo.CreateStudentFee(ctx, sf); err != nil {
		return nil, fmt.Errorf("fees.AssignStudentFee: %w", err)
	}
	return sf, nil
}

// ListStudentFees returns the fees of a student of the school, oldest due
// first, with what is still outstanding on each.
func (s *Service) ListStudentFees(ctx context.Context, schoolID, studentUserID string) ([]model.StudentFee, error) {
	rows, err := s.fees.StudentFees(ctx, schoolID, studentUserID, nil, false)
	if err != nil {
		return nil, fmt.Errorf("fees.ListStudentFees: %w", err)
	}
	for i := range rows {
		rows[i].Outstanding = rupees(outstanding(&rows[i]))
	}
	return rows, nil
}

// RecordPayment pays one student fee row. It goes through the same ledger as
// Collect, so it issues a receipt and refuses overpayment.
func (s *Service) RecordPayment(ctx context.Context, schoolID, studentFeeID, actorID string, req RecordPaymentRequest) (*model.StudentFee, error) {
	var sf model.StudentFee
	if err := s.fees.GetInSchool(ctx, &sf, studentFeeID, schoolID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("fees.RecordPayment: %w", err)
	}
	if _, err := s.Collect(ctx, schoolID, sf.StudentUserID, actorID, CollectRequest{
		Amount: req.Amount, Mode: req.Mode, Reference: req.Reference, PaidOn: req.PaidOn,
		Note: req.Note, StudentFeeIDs: []string{studentFeeID}}); err != nil {
		return nil, err
	}
	if err := s.fees.GetInSchool(ctx, &sf, studentFeeID, schoolID); err != nil {
		return nil, fmt.Errorf("fees.RecordPayment: %w", err)
	}
	sf.Outstanding = rupees(outstanding(&sf))
	return &sf, nil
}

// HasDues reports whether the student owes the school money now.
func (s *Service) HasDues(ctx context.Context, schoolID, studentUserID string) (bool, error) {
	rows, err := s.fees.StudentFees(ctx, schoolID, studentUserID, nil, true)
	if err != nil {
		return false, fmt.Errorf("fees.HasDues: %w", err)
	}
	for i := range rows {
		if outstanding(&rows[i]) > 0 {
			return true, nil
		}
	}
	return false, nil
}
