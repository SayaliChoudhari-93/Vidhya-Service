// Package principal implements principal onboarding for a school.
package principal

import (
	"context"
	"fmt"

	"vidhya-service/src/model"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/services/school"
)

// CreateRequest is the payload for creating a principal.
type CreateRequest struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	Password  string `json:"password"`
}

// Service implements principal creation and school assignment.
type Service struct {
	schoolSvc *school.Service
	authSvc   *auth.Service
}

// NewService creates a principal Service.
func NewService(schoolSvc *school.Service, authSvc *auth.Service) *Service {
	return &Service{schoolSvc: schoolSvc, authSvc: authSvc}
}

// Create provisions a principal login and assigns them to the school.
func (s *Service) Create(ctx context.Context, schoolID string, req CreateRequest) (*model.User, error) {
	if _, err := s.schoolSvc.Get(ctx, schoolID); err != nil {
		return nil, err
	}
	schoolIDPtr := &schoolID
	user, err := s.authSvc.CreateUser(ctx, auth.CreateUserRequest{
		SchoolID:  schoolIDPtr,
		Role:      model.RolePrincipal,
		FirstName: req.FirstName,
		LastName:  req.LastName,
		Email:     req.Email,
		Phone:     req.Phone,
		Password:  req.Password,
	})
	if err != nil {
		return nil, err
	}
	if err := s.schoolSvc.SetPrincipal(ctx, schoolID, user.ID); err != nil {
		return nil, fmt.Errorf("principal.Create: set principal: %w", err)
	}
	return user, nil
}

// SetPrincipal links an existing principal user to a school.
func (s *Service) SetPrincipal(ctx context.Context, schoolID, principalUserID string) error {
	return s.schoolSvc.SetPrincipal(ctx, schoolID, principalUserID)
}

// CreateAccountant provisions an ACCOUNTANT login for the school. Without a
// password the user is sent an invitation, like teachers. Accountants always
// sign in with two-factor authentication.
func (s *Service) CreateAccountant(ctx context.Context, schoolID string, req CreateRequest) (*model.User, error) {
	sch, err := s.schoolSvc.Get(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	return s.authSvc.CreateUser(ctx, auth.CreateUserRequest{
		SchoolID:   &schoolID,
		SchoolName: sch.Name,
		Role:       model.RoleAccountant,
		FirstName:  req.FirstName,
		LastName:   req.LastName,
		Email:      req.Email,
		Phone:      req.Phone,
		Password:   req.Password,
	})
}
