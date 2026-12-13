// Package fees implements fee items, student fee assignment, and payments.
package fees

import (
	"context"
	"errors"
	"fmt"
	"time"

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

// RecordPaymentRequest records a payment against a student fee.
type RecordPaymentRequest struct {
	Amount float64 `json:"amount"`
}

// Service implements fee management.
type Service struct {
	repo *repository.PilotRepository
}

// NewService creates a fees Service.
func NewService(repo *repository.PilotRepository) *Service {
	return &Service{repo: repo}
}

// CreateFeeItem defines a new fee category.
func (s *Service) CreateFeeItem(ctx context.Context, schoolID string, req CreateFeeItemRequest) (*model.FeeItem, error) {
	if req.Name == "" || req.Amount <= 0 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name and positive amount are required")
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

// ListStudentFees returns fees assigned to a student.
func (s *Service) ListStudentFees(ctx context.Context, studentUserID string) ([]model.StudentFee, error) {
	return s.repo.ListStudentFees(ctx, studentUserID)
}

// RecordPayment applies a payment to a student fee row.
func (s *Service) RecordPayment(ctx context.Context, schoolID, studentFeeID string, req RecordPaymentRequest) (*model.StudentFee, error) {
	if req.Amount <= 0 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "amount must be positive")
	}
	sf, err := s.repo.GetStudentFee(ctx, studentFeeID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("fees.RecordPayment: %w", err)
	}
	if sf.SchoolID != schoolID {
		return nil, apperrors.ErrNotFound
	}
	sf.AmountPaid += req.Amount
	switch {
	case sf.AmountPaid >= sf.AmountDue:
		sf.Status = "PAID"
	case sf.AmountPaid > 0:
		sf.Status = "PARTIAL"
	}
	if err := s.repo.UpdateStudentFee(ctx, sf); err != nil {
		return nil, fmt.Errorf("fees.RecordPayment: %w", err)
	}
	return sf, nil
}
