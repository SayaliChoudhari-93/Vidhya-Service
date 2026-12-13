// Package auth implements local login (email + password) and JWT issuance.
// There is no external identity provider in Vidhya - every user (admin,
// principal, teacher, student, parent) has a row in the users table with a
// bcrypt password hash.
package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// LoginRequest is the login API payload.
type LoginRequest struct {
	Email          string `json:"email"`
	Password       string `json:"password"`
	RememberDevice bool   `json:"rememberDevice"`
	DeviceLabel    string `json:"deviceLabel,omitempty"`
}

// LoginResponse is the login API response: a bearer token plus enough user
// context for the frontend to render the right dashboard immediately.
type LoginResponse struct {
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	ExpiresAt    time.Time `json:"expiresAt"`
	User         UserView  `json:"user"`
}

// RefreshRequest is the refresh token payload.
type RefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

// PasswordResetRequestRequest requests a password reset email.
type PasswordResetRequestRequest struct {
	Email string `json:"email"`
}

// PasswordResetConfirmRequest confirms a password reset.
type PasswordResetConfirmRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"newPassword"`
}

// ChangePasswordRequest changes the password for the authenticated user.
type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

// MFAStatusResponse is the MFA status stub response.
type MFAStatusResponse struct {
	Enabled bool   `json:"enabled"`
	Message string `json:"message"`
}

// UserView is the safe-to-return subset of a user's profile.
type UserView struct {
	ID        string     `json:"id"`
	SchoolID  string     `json:"schoolId,omitempty"`
	Role      model.Role `json:"role"`
	FirstName string     `json:"firstName"`
	LastName  string     `json:"lastName"`
	Email     string     `json:"email"`
}

// Service implements login and (self-service) password change.
type Service struct {
	userRepo         *repository.UserRepository
	tokenRepo        *repository.TokenRepository
	issuer           *util.JWTIssuer
	outbox           *notify.Outbox
	refreshDuration  time.Duration
	mfaEnabled       bool
}

// NewService creates an auth Service.
func NewService(
	userRepo *repository.UserRepository,
	tokenRepo *repository.TokenRepository,
	issuer *util.JWTIssuer,
	outbox *notify.Outbox,
	refreshDuration time.Duration,
	mfaEnabled bool,
) *Service {
	return &Service{
		userRepo:        userRepo,
		tokenRepo:       tokenRepo,
		issuer:          issuer,
		outbox:          outbox,
		refreshDuration: refreshDuration,
		mfaEnabled:      mfaEnabled,
	}
}

// Login validates credentials and, on success, issues an access token.
func (s *Service) Login(ctx context.Context, req LoginRequest) (*LoginResponse, error) {
	if util.IsStrEmpty(req.Email) || util.IsStrEmpty(req.Password) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "email and password are required")
	}

	user, err := s.userRepo.GetByEmail(ctx, req.Email)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid email or password")
		}
		return nil, fmt.Errorf("auth.Login: lookup user: %w", err)
	}

	if !user.IsActive {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "this account has been deactivated")
	}

	if !util.ComparePassword(user.PasswordHash, req.Password) {
		return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid email or password")
	}

	schoolID := ""
	if user.SchoolID != nil {
		schoolID = *user.SchoolID
	}

	token, expiresAt, err := s.issuer.GenerateAccessToken(user.ID, schoolID, user.Email, user.Role)
	if err != nil {
		return nil, fmt.Errorf("auth.Login: generate token: %w", err)
	}

	resp := &LoginResponse{
		AccessToken: token,
		ExpiresAt:   expiresAt,
		User: UserView{
			ID:        user.ID,
			SchoolID:  schoolID,
			Role:      user.Role,
			FirstName: user.FirstName,
			LastName:  user.LastName,
			Email:     user.Email,
		},
	}

	if req.RememberDevice {
		refreshToken, err := s.issueRefreshToken(ctx, user.ID, req.DeviceLabel)
		if err != nil {
			return nil, err
		}
		resp.RefreshToken = refreshToken
	}

	return resp, nil
}

func (s *Service) issueRefreshToken(ctx context.Context, userID, deviceLabel string) (string, error) {
	raw, err := util.RandomToken(32)
	if err != nil {
		return "", fmt.Errorf("auth.issueRefreshToken: %w", err)
	}
	row := &model.RefreshToken{
		ID:          uuid.NewString(),
		UserID:      userID,
		TokenHash:   util.HashToken(raw),
		DeviceLabel: deviceLabel,
		ExpiresAt:   time.Now().Add(s.refreshDuration),
	}
	if err := s.tokenRepo.CreateRefreshToken(ctx, row); err != nil {
		return "", fmt.Errorf("auth.issueRefreshToken: store: %w", err)
	}
	return raw, nil
}

// Refresh exchanges a valid refresh token for a new access token.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (*LoginResponse, error) {
	if util.IsStrEmpty(refreshToken) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "refreshToken is required")
	}
	row, err := s.tokenRepo.GetRefreshTokenByHash(ctx, util.HashToken(refreshToken))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid refresh token")
		}
		return nil, fmt.Errorf("auth.Refresh: %w", err)
	}
	if time.Now().After(row.ExpiresAt) {
		_ = s.tokenRepo.DeleteRefreshToken(ctx, row.ID)
		return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "refresh token expired")
	}

	user, err := s.userRepo.GetByID(ctx, row.UserID)
	if err != nil {
		return nil, fmt.Errorf("auth.Refresh: user: %w", err)
	}
	if !user.IsActive {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "this account has been deactivated")
	}

	schoolID := ""
	if user.SchoolID != nil {
		schoolID = *user.SchoolID
	}
	token, expiresAt, err := s.issuer.GenerateAccessToken(user.ID, schoolID, user.Email, user.Role)
	if err != nil {
		return nil, fmt.Errorf("auth.Refresh: generate token: %w", err)
	}

	return &LoginResponse{
		AccessToken:  token,
		RefreshToken: refreshToken,
		ExpiresAt:    expiresAt,
		User: UserView{
			ID: user.ID, SchoolID: schoolID, Role: user.Role,
			FirstName: user.FirstName, LastName: user.LastName, Email: user.Email,
		},
	}, nil
}

// RequestPasswordReset queues a password reset notification.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	if !util.IsValidEmail(email) {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "a valid email is required")
	}
	user, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// Do not reveal whether the email exists.
			return nil
		}
		return fmt.Errorf("auth.RequestPasswordReset: %w", err)
	}
	raw, err := util.RandomToken(32)
	if err != nil {
		return fmt.Errorf("auth.RequestPasswordReset: token: %w", err)
	}
	row := &model.PasswordResetToken{
		ID:        uuid.NewString(),
		UserID:    user.ID,
		TokenHash: util.HashToken(raw),
		ExpiresAt: time.Now().Add(1 * time.Hour),
	}
	if err := s.tokenRepo.CreatePasswordResetToken(ctx, row); err != nil {
		return fmt.Errorf("auth.RequestPasswordReset: store: %w", err)
	}
	if s.outbox != nil {
		schoolID := user.SchoolID
		_ = s.outbox.Enqueue(ctx, schoolID, "EMAIL", user.Email,
			"Password reset", "Use this token to reset your password: "+raw, "")
	}
	return nil
}

// ResetPassword validates a reset token and sets a new password.
func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) error {
	if util.IsStrEmpty(token) || util.IsStrEmpty(newPassword) {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "token and newPassword are required")
	}
	row, err := s.tokenRepo.GetPasswordResetTokenByHash(ctx, util.HashToken(token))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid or expired reset token")
		}
		return fmt.Errorf("auth.ResetPassword: %w", err)
	}
	if row.UsedAt != nil || time.Now().After(row.ExpiresAt) {
		return apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid or expired reset token")
	}
	user, err := s.userRepo.GetByID(ctx, row.UserID)
	if err != nil {
		return fmt.Errorf("auth.ResetPassword: user: %w", err)
	}
	hash, err := util.HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("auth.ResetPassword: hash: %w", err)
	}
	user.PasswordHash = hash
	if err := s.userRepo.Update(ctx, user); err != nil {
		return fmt.Errorf("auth.ResetPassword: update: %w", err)
	}
	if err := s.tokenRepo.MarkPasswordResetUsed(ctx, row.ID); err != nil {
		return fmt.Errorf("auth.ResetPassword: mark used: %w", err)
	}
	_ = s.tokenRepo.DeleteRefreshTokensForUser(ctx, user.ID)
	return nil
}

// ChangePassword updates the password for the authenticated user.
func (s *Service) ChangePassword(ctx context.Context, userID string, req ChangePasswordRequest) error {
	if util.IsStrEmpty(req.CurrentPassword) || util.IsStrEmpty(req.NewPassword) {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "currentPassword and newPassword are required")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("auth.ChangePassword: %w", err)
	}
	if !util.ComparePassword(user.PasswordHash, req.CurrentPassword) {
		return apperrors.WithMessage(apperrors.ErrUnauthorized, "current password is incorrect")
	}
	hash, err := util.HashPassword(req.NewPassword)
	if err != nil {
		return fmt.Errorf("auth.ChangePassword: hash: %w", err)
	}
	user.PasswordHash = hash
	if err := s.userRepo.Update(ctx, user); err != nil {
		return fmt.Errorf("auth.ChangePassword: update: %w", err)
	}
	_ = s.tokenRepo.DeleteRefreshTokensForUser(ctx, user.ID)
	return nil
}

// MFAStatus returns whether MFA is enabled (stub for pilot).
func (s *Service) MFAStatus() *MFAStatusResponse {
	if s.mfaEnabled {
		return &MFAStatusResponse{Enabled: true, Message: "MFA is enabled"}
	}
	return &MFAStatusResponse{Enabled: false, Message: "MFA not configured"}
}

// Me returns the profile for the currently authenticated user.
func (s *Service) Me(ctx context.Context, userID string) (*UserView, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("auth.Me: %w", err)
	}
	schoolID := ""
	if user.SchoolID != nil {
		schoolID = *user.SchoolID
	}
	return &UserView{
		ID: user.ID, SchoolID: schoolID, Role: user.Role,
		FirstName: user.FirstName, LastName: user.LastName, Email: user.Email,
	}, nil
}

// CreateUserRequest is used internally by other services (school, student,
// teacher onboarding) to create a login for a new principal/teacher/etc.
type CreateUserRequest struct {
	SchoolID  *string
	Role      model.Role
	FirstName string
	LastName  string
	Email     string
	Phone     string
	Password  string
}

// CreateUser creates a new login for any role. Used by the school service
// (principal), and by the student/teacher services (to create the
// underlying login before writing the role-specific enrollment row).
func (s *Service) CreateUser(ctx context.Context, req CreateUserRequest) (*model.User, error) {
	if util.IsStrEmpty(req.FirstName) || util.IsStrEmpty(req.LastName) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "firstName and lastName are required")
	}
	if !util.IsValidEmail(req.Email) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "a valid email is required")
	}
	if !req.Role.IsValid() {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "role is invalid")
	}
	if util.IsStrEmpty(req.Password) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "password is required")
	}
	if !util.IsValidPhone(req.Phone) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "a valid phone number is required")
	}
	phone := util.NormalizePhone(req.Phone)

	emailExists, err := s.userRepo.ExistsByEmail(ctx, req.Email)
	if err != nil {
		return nil, fmt.Errorf("auth.CreateUser: check existing email: %w", err)
	}
	if emailExists {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "a user with this email already exists")
	}

	dupExists, err := s.userRepo.ExistsByNamePhone(ctx, req.SchoolID, req.FirstName, req.LastName, phone)
	if err != nil {
		return nil, fmt.Errorf("auth.CreateUser: check existing name/phone: %w", err)
	}
	if dupExists {
		return nil, apperrors.WithMessage(apperrors.ErrConflict,
			"a user with the same first name, last name, and phone number already exists")
	}

	hash, err := util.HashPassword(req.Password)
	if err != nil {
		return nil, fmt.Errorf("auth.CreateUser: hash password: %w", err)
	}

	user := &model.User{
		ID:           uuid.NewString(),
		SchoolID:     req.SchoolID,
		Role:         req.Role,
		FirstName:    req.FirstName,
		LastName:     req.LastName,
		Email:        req.Email,
		Phone:        phone,
		PasswordHash: hash,
		IsActive:     true,
	}

	if err := s.userRepo.Create(ctx, user); err != nil {
		return nil, fmt.Errorf("auth.CreateUser: %w", err)
	}
	return user, nil
}
