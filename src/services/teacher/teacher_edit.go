package teacher

import (
	"context"
	"fmt"
	"strings"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/util"
)

// UpdateRequest changes a teacher's profile. Email (the sign-in name)
// cannot be changed here. Omitted fields keep their value.
type UpdateRequest struct {
	FirstName      *string `json:"firstName,omitempty"`
	LastName       *string `json:"lastName,omitempty"`
	Phone          *string `json:"phone,omitempty"`
	EmployeeNumber *string `json:"employeeNumber,omitempty"`
	// Designation: TEACHER or VICE_PRINCIPAL (a title, never access).
	Designation *string `json:"designation,omitempty"`
}

// Update changes a teacher of the school. The caller must already have
// proved the teacher belongs to schoolID.
func (s *Service) Update(ctx context.Context, schoolID, userID string, req UpdateRequest) (*TeacherView, error) {
	if _, err := s.Get(ctx, userID); err != nil {
		return nil, err
	}
	cols := map[string]interface{}{}
	for field, v := range map[string]*string{"first_name": req.FirstName, "last_name": req.LastName} {
		if v == nil {
			continue
		}
		name := strings.TrimSpace(*v)
		if name == "" || len(name) > 100 {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "names must be 1 to 100 characters")
		}
		cols[field] = name
	}
	if req.Phone != nil {
		if !util.IsValidPhone(*req.Phone) {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "phone is not a valid phone number")
		}
		cols["phone"] = util.NormalizePhone(*req.Phone)
	}
	if req.EmployeeNumber != nil {
		num := strings.TrimSpace(*req.EmployeeNumber)
		if num == "" {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "employeeNumber must not be empty")
		}
		dup, err := s.teacherRepo.ExistsOtherEmployeeNumber(ctx, schoolID, num, userID)
		if err != nil {
			return nil, fmt.Errorf("teacher.Update: %w", err)
		}
		if dup {
			return nil, apperrors.WithMessage(apperrors.ErrConflict, "a teacher with this employee number already exists")
		}
		if err := s.teacherRepo.SetEmployeeNumber(ctx, userID, num); err != nil {
			return nil, fmt.Errorf("teacher.Update: %w", err)
		}
	}
	if req.Designation != nil {
		if !model.ValidDesignation(*req.Designation) {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "designation must be TEACHER or VICE_PRINCIPAL")
		}
		if err := s.teacherRepo.SetDesignation(ctx, userID, *req.Designation); err != nil {
			return nil, fmt.Errorf("teacher.Update: %w", err)
		}
	}
	if len(cols) > 0 {
		if err := s.userRepo.UpdateColumns(ctx, userID, cols); err != nil {
			return nil, fmt.Errorf("teacher.Update: %w", err)
		}
	}
	return s.Get(ctx, userID)
}
