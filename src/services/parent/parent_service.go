// Package parent implements parent account creation and child linking.
package parent

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/util"
)

// CreateRequest is the payload for creating a parent account.
type CreateRequest struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	Password  string `json:"password"`
}

// LinkChildRequest links a parent to a student (optional body for future fields).
type LinkChildRequest struct{}

// Service implements parent operations.
type Service struct {
	parentRepo *repository.ParentRepository
	userRepo   *repository.UserRepository
	authSvc    *auth.Service
}

// NewService creates a parent Service.
func NewService(parentRepo *repository.ParentRepository, userRepo *repository.UserRepository, authSvc *auth.Service) *Service {
	return &Service{parentRepo: parentRepo, userRepo: userRepo, authSvc: authSvc}
}

// Create provisions a parent login for a school.
func (s *Service) Create(ctx context.Context, schoolID string, req CreateRequest) (*model.User, error) {
	schoolIDPtr := &schoolID
	user, err := s.authSvc.CreateUser(ctx, auth.CreateUserRequest{
		SchoolID:  schoolIDPtr,
		Role:      model.RoleParent,
		FirstName: req.FirstName,
		LastName:  req.LastName,
		Email:     req.Email,
		Phone:     req.Phone,
		Password:  req.Password,
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

// LinkChild creates a parent_students link.
func (s *Service) LinkChild(ctx context.Context, schoolID, parentUserID, studentUserID string) error {
	if util.IsStrEmpty(parentUserID) || util.IsStrEmpty(studentUserID) {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "parent and student IDs are required")
	}
	parent, err := s.userRepo.GetByID(ctx, parentUserID)
	if err != nil {
		return apperrors.ErrNotFound
	}
	if parent.Role != model.RoleParent {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "user is not a parent")
	}
	exists, err := s.parentRepo.ExistsLink(ctx, parentUserID, studentUserID)
	if err != nil {
		return fmt.Errorf("parent.LinkChild: %w", err)
	}
	if exists {
		return apperrors.WithMessage(apperrors.ErrConflict, "parent is already linked to this student")
	}
	link := &model.ParentStudent{
		ParentUserID:  parentUserID,
		StudentUserID: studentUserID,
		SchoolID:      schoolID,
	}
	if err := s.parentRepo.CreateLink(ctx, link); err != nil {
		return fmt.Errorf("parent.LinkChild: %w", err)
	}
	return nil
}

// ListChildren returns students linked to a parent.
func (s *Service) ListChildren(ctx context.Context, schoolID, parentUserID string) ([]model.StudentWithUser, error) {
	children, err := s.parentRepo.ListChildren(ctx, parentUserID, schoolID)
	if err != nil {
		return nil, fmt.Errorf("parent.ListChildren: %w", err)
	}
	return children, nil
}

// EnsureParentID is a helper for tests/seeding.
func EnsureParentID() string { return uuid.NewString() }

// UnlinkChild removes a parent-student link. The parent immediately loses
// access to that child's records. Returns 404 if they were not linked.
func (s *Service) UnlinkChild(ctx context.Context, schoolID, parentUserID, studentUserID string) error {
	ok, err := s.parentRepo.DeleteLink(ctx, schoolID, parentUserID, studentUserID)
	if err != nil {
		return fmt.Errorf("parent.UnlinkChild: %w", err)
	}
	if !ok {
		return apperrors.WithMessage(apperrors.ErrNotFound, "this parent is not linked to this student")
	}
	return nil
}
