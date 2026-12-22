package fees

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
)

// UpdateFeeItemRequest changes a fee item. Changing the amount affects only
// fees assigned from now on; fees already assigned to students keep the
// amount they were given. Omitted fields keep their value.
type UpdateFeeItemRequest struct {
	Name   *string  `json:"name,omitempty"`
	Amount *float64 `json:"amount,omitempty"`
}

// UpdateFeeItem changes a fee item's name or amount.
func (s *Service) UpdateFeeItem(ctx context.Context, schoolID, id string, req UpdateFeeItemRequest) (*model.FeeItem, error) {
	var item model.FeeItem
	if err := s.repo.GetInSchool(ctx, &item, id, schoolID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, "fee item not found")
		}
		return nil, fmt.Errorf("fees.UpdateFeeItem: %w", err)
	}
	if req.Amount != nil && *req.Amount != item.Amount {
		if err := s.checkUnlocked(ctx, schoolID, yearOf(item.AcademicYearID)); err != nil {
			return nil, err
		}
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name must not be empty")
		}
		dup, err := s.repo.ExistsFeeItemName(ctx, schoolID, name, item.AcademicYearID, item.ID)
		if err != nil {
			return nil, fmt.Errorf("fees.UpdateFeeItem: %w", err)
		}
		if dup {
			return nil, apperrors.WithMessage(apperrors.ErrConflict, "a fee item with this name already exists for the academic year")
		}
		item.Name = name
	}
	if req.Amount != nil {
		if *req.Amount <= 0 {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "amount must be greater than 0")
		}
		item.Amount = *req.Amount
	}
	if err := s.repo.SaveRow(ctx, &item); err != nil {
		return nil, fmt.Errorf("fees.UpdateFeeItem: %w", err)
	}
	return &item, nil
}

// DeleteFeeItem deletes a fee item that no student has been charged yet.
// Deleting an assigned item would also delete the students' fee and payment
// records, so it is refused with 409.
func (s *Service) DeleteFeeItem(ctx context.Context, schoolID, id string) error {
	var item model.FeeItem
	if err := s.repo.GetInSchool(ctx, &item, id, schoolID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.WithMessage(apperrors.ErrNotFound, "fee item not found")
		}
		return fmt.Errorf("fees.DeleteFeeItem: %w", err)
	}
	if err := s.checkUnlocked(ctx, schoolID, yearOf(item.AcademicYearID)); err != nil {
		return err
	}
	n, err := s.repo.CountStudentFeesForItem(ctx, item.ID)
	if err != nil {
		return fmt.Errorf("fees.DeleteFeeItem: %w", err)
	}
	if n > 0 {
		return apperrors.WithMessage(apperrors.ErrConflict,
			fmt.Sprintf("this fee item is assigned to %d student(s); it cannot be deleted", n))
	}
	if _, err := s.repo.DeleteInSchool(ctx, &model.FeeItem{}, item.ID, schoolID); err != nil {
		return fmt.Errorf("fees.DeleteFeeItem: %w", err)
	}
	return nil
}
