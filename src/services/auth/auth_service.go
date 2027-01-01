// Package auth implements local login (email + password), optional TOTP
// two-factor sign-in, JWT issuance, refresh-token rotation, password
// reset/change, account lockout and user invitations. There is no external
// identity provider in Vidhya - every user (admin, principal, teacher,
// student, parent) has a row in the users table with a bcrypt password hash.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// passwordResetTTL bounds a self-service reset link.
const passwordResetTTL = time.Hour

// LoginRequest is the login API payload.
type LoginRequest struct {
	Email          string `json:"email"`
	Password       string `json:"password"`
	RememberDevice bool   `json:"rememberDevice"`
	DeviceLabel    string `json:"deviceLabel,omitempty"`
}

// LoginResponse is the login API response. When MFARequired is true no
// access token is returned: the client must POST MFAToken plus the 6-digit
// code to /auth/mfa/verify. When MFASetupRequired is true the access token
// only works for /auth/me and /auth/mfa/* until the user enrols.
type LoginResponse struct {
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	// RefreshInCookie is true when the refresh token was set as an
	// httpOnly cookie instead (request header X-Refresh-Transport: cookie).
	RefreshInCookie bool      `json:"refreshInCookie,omitempty"`
	ExpiresAt       time.Time `json:"expiresAt"`
	// SessionExpiresAt is when the session ends unless the user chooses to
	// continue it (POST /v1/auth/refresh with "extend": true). No access
	// token outlives it. Absent when no session was opened (two-factor set-up
	// still required).
	SessionExpiresAt *time.Time `json:"sessionExpiresAt,omitempty"`
	// SessionEndsAt is the hard end of the session: continuing never goes
	// past it, and the user must then sign in again.
	SessionEndsAt *time.Time `json:"sessionEndsAt,omitempty"`
	// Remember echoes the "keep me signed in on this device" choice.
	Remember         bool      `json:"-"`
	MFARequired      bool      `json:"mfaRequired,omitempty"`
	MFAToken         string    `json:"mfaToken,omitempty"`
	MFASetupRequired bool      `json:"mfaSetupRequired,omitempty"`
	User             *UserView `json:"user,omitempty"`
	// RecoveryCodes is returned once, when two-factor sign-in is enabled.
	// The client must show them to the user; they are never shown again.
	RecoveryCodes []string `json:"recoveryCodes,omitempty"`
	// RecoveryCodesRemaining is set when the login used a recovery code.
	RecoveryCodesRemaining *int `json:"recoveryCodesRemaining,omitempty"`
}

// RefreshRequest is the refresh token payload.
type RefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
	// Extend continues the session for another AUTH_SESSION_IDLE_TIMEOUT
	// (up to its hard end). Send it only when the user chose to continue;
	// a plain refresh renews the access token but keeps the session's end.
	Extend bool `json:"extend"`
}

// PasswordResetRequestRequest requests a password reset email.
type PasswordResetRequestRequest struct {
	Email string `json:"email"`
}

// PasswordResetConfirmRequest confirms a password reset (also used to
// accept an invitation and set the first password).
type PasswordResetConfirmRequest struct {
	Token       string `json:"token"`
	NewPassword string `json:"newPassword"`
}

// ChangePasswordRequest changes the password for the authenticated user.
type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

// MFAVerifyRequest completes a two-factor login. Send either Code (from the
// authenticator app) or RecoveryCode (a one-time backup code), not both.
type MFAVerifyRequest struct {
	MFAToken       string `json:"mfaToken"`
	Code           string `json:"code"`
	RecoveryCode   string `json:"recoveryCode,omitempty"`
	RememberDevice bool   `json:"rememberDevice"`
	DeviceLabel    string `json:"deviceLabel,omitempty"`
}

// MFACodeRequest carries a TOTP code (enable).
type MFACodeRequest struct {
	Code string `json:"code"`
}

// MFADisableRequest requires both the password and a current code.
type MFADisableRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// MFARecoveryCodesRequest regenerates recovery codes. It needs the password
// and a current authenticator code.
type MFARecoveryCodesRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// MFARecoveryCodesResponse returns new recovery codes, shown once.
type MFARecoveryCodesResponse struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

// MFASetupResponse returns the secret to load into an authenticator app.
type MFASetupResponse struct {
	Secret          string `json:"secret"`
	ProvisioningURI string `json:"provisioningUri"`
}

// MFAStatusResponse reports the caller's two-factor state.
type MFAStatusResponse struct {
	Enabled                bool   `json:"enabled"`
	Required               bool   `json:"required"`
	RecoveryCodesRemaining int    `json:"recoveryCodesRemaining"`
	Message                string `json:"message"`
}

// UserView is the safe-to-return subset of a user's profile.
type UserView struct {
	ID         string     `json:"id"`
	SchoolID   string     `json:"schoolId,omitempty"`
	Role       model.Role `json:"role"`
	FirstName  string     `json:"firstName"`
	LastName   string     `json:"lastName"`
	Email      string     `json:"email"`
	MFAEnabled bool       `json:"mfaEnabled"`
}

// Options configures security policy for the auth Service.
type Options struct {
	// SessionIdle is how long a session lasts without the user choosing to
	// continue it; SessionMax is the hard end after sign-in.
	SessionIdle      time.Duration
	SessionMax       time.Duration
	MFAKey           string   // AES key for TOTP secrets at rest
	MFARequiredRoles []string // roles that must enrol in two-factor sign-in
	MaxFailedLogins  int
	LockoutDuration  time.Duration
	InviteTTL        time.Duration
	PublicAppURL     string // used to build reset/invite links
	TOTPIssuer       string // label shown in authenticator apps
	// Now overrides the clock (tests only). Defaults to time.Now.
	Now func() time.Time
}

// Service implements authentication.
type Service struct {
	userRepo  *repository.UserRepository
	tokenRepo *repository.TokenRepository
	issuer    *util.JWTIssuer
	outbox    *notify.Outbox
	box       *util.SecretBox
	opts      Options
	mfaRoles  map[model.Role]bool
	now       func() time.Time
}

// NewService creates an auth Service.
func NewService(
	userRepo *repository.UserRepository,
	tokenRepo *repository.TokenRepository,
	issuer *util.JWTIssuer,
	outbox *notify.Outbox,
	opts Options,
) (*Service, error) {
	if opts.MaxFailedLogins <= 0 {
		opts.MaxFailedLogins = 5
	}
	if opts.LockoutDuration <= 0 {
		opts.LockoutDuration = 15 * time.Minute
	}
	if opts.InviteTTL <= 0 {
		opts.InviteTTL = 72 * time.Hour
	}
	if opts.SessionIdle <= 0 {
		opts.SessionIdle = time.Hour
	}
	if opts.SessionMax < opts.SessionIdle {
		opts.SessionMax = 12 * time.Hour
	}
	if opts.TOTPIssuer == "" {
		opts.TOTPIssuer = "Vidhya"
	}
	box, err := util.NewSecretBox(opts.MFAKey)
	if err != nil {
		return nil, fmt.Errorf("auth.NewService: %w", err)
	}
	roles := map[model.Role]bool{}
	for _, r := range opts.MFARequiredRoles {
		roles[model.Role(strings.ToUpper(strings.TrimSpace(r)))] = true
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Service{
		userRepo: userRepo, tokenRepo: tokenRepo, issuer: issuer, outbox: outbox,
		box: box, opts: opts, mfaRoles: roles, now: now,
	}, nil
}

// WithDB returns a copy of the service whose repositories use db (normally
// a transaction). Used by the school onboarding workflow.
func (s *Service) WithDB(db *gorm.DB) *Service {
	cp := *s
	cp.userRepo = repository.NewUserRepository(db)
	cp.tokenRepo = repository.NewTokenRepository(db)
	if s.outbox != nil {
		cp.outbox = s.outbox.WithDB(db)
	}
	return &cp
}

// MFARequiredFor reports whether the role must use two-factor sign-in.
func (s *Service) MFARequiredFor(role model.Role) bool { return s.mfaRoles[role] }

var errInvalidCredentials = apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid email or password")

// Login validates credentials. Defences: constant-ish time for unknown
// emails, per-account lockout after repeated failures, generic error
// messages, and a second factor when the user has enrolled.
func (s *Service) Login(ctx context.Context, req LoginRequest) (*LoginResponse, error) {
	if util.IsStrEmpty(req.Email) || util.IsStrEmpty(req.Password) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "email and password are required")
	}

	user, err := s.userRepo.GetByEmail(ctx, strings.TrimSpace(req.Email))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			util.BurnPasswordCompare(req.Password)
			return nil, errInvalidCredentials
		}
		return nil, fmt.Errorf("auth.Login: lookup user: %w", err)
	}

	if s.isLocked(user) {
		util.BurnPasswordCompare(req.Password)
		return nil, errInvalidCredentials
	}

	if !util.ComparePassword(user.PasswordHash, req.Password) {
		s.registerFailure(ctx, user)
		return nil, errInvalidCredentials
	}

	// Only reveal deactivation after a correct password.
	if !user.IsActive {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "this account has been deactivated")
	}
	if err := s.schoolOpen(ctx, user); err != nil {
		return nil, err
	}
	s.clearFailures(ctx, user)

	if user.MFAEnabled {
		tok, exp, err := s.issuer.GenerateMFAChallengeToken(subjectOf(user, false))
		if err != nil {
			return nil, fmt.Errorf("auth.Login: mfa token: %w", err)
		}
		return &LoginResponse{MFARequired: true, MFAToken: tok, ExpiresAt: exp}, nil
	}

	return s.issueSession(ctx, user, req.RememberDevice, req.DeviceLabel)
}

// VerifyMFA completes a login for a user with two-factor sign-in enabled,
// using either an authenticator code or a one-time recovery code.
func (s *Service) VerifyMFA(ctx context.Context, req MFAVerifyRequest) (*LoginResponse, error) {
	hasCode, hasRecovery := !util.IsStrEmpty(req.Code), !util.IsStrEmpty(req.RecoveryCode)
	if util.IsStrEmpty(req.MFAToken) || hasCode == hasRecovery {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "mfaToken and either code or recoveryCode are required")
	}
	claims, err := s.issuer.ParseMFAChallengeToken(req.MFAToken)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid or expired MFA session; sign in again")
	}
	user, err := s.userRepo.GetByID(ctx, claims.UserID)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid or expired MFA session; sign in again")
	}
	if !user.IsActive || user.TokenVersion != claims.Version || !user.MFAEnabled || s.isLocked(user) {
		return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid or expired MFA session; sign in again")
	}

	if hasRecovery {
		ok, err := s.consumeRecoveryCode(ctx, user, req.RecoveryCode)
		if err != nil {
			return nil, err
		}
		if !ok {
			s.registerFailure(ctx, user)
			return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid recovery code")
		}
		s.clearFailures(ctx, user)
		left, err := s.tokenRepo.CountUnusedRecoveryCodes(ctx, user.ID)
		if err != nil {
			return nil, err
		}
		s.notify(ctx, user, notify.RecoveryCodeUsedEmail(user.FirstName, left))
		resp, err := s.issueSession(ctx, user, req.RememberDevice, req.DeviceLabel)
		if err != nil {
			return nil, err
		}
		resp.RecoveryCodesRemaining = &left
		return resp, nil
	}

	ok, err := s.checkTOTP(ctx, user, user.MFASecret, req.Code)
	if err != nil {
		return nil, err
	}
	if !ok {
		s.registerFailure(ctx, user)
		return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid verification code")
	}
	s.clearFailures(ctx, user)
	return s.issueSession(ctx, user, req.RememberDevice, req.DeviceLabel)
}

// checkTOTP verifies a code against the user's sealed secret and claims its
// time step, so the same code (or an older one) is refused next time.
func (s *Service) checkTOTP(ctx context.Context, user *model.User, sealedSecret, code string) (bool, error) {
	secret, err := s.box.Open(sealedSecret)
	if err != nil {
		return false, fmt.Errorf("auth.checkTOTP: decrypt secret: %w", err)
	}
	step, ok := util.MatchTOTP(secret, code, s.now())
	if !ok {
		return false, nil
	}
	return s.userRepo.ClaimTOTPStep(ctx, user.ID, step)
}

func (s *Service) consumeRecoveryCode(ctx context.Context, user *model.User, code string) (bool, error) {
	norm := util.NormalizeRecoveryCode(code)
	if norm == "" {
		return false, nil
	}
	return s.tokenRepo.ConsumeRecoveryCode(ctx, user.ID, util.HashToken(norm))
}

// newRecoveryCodes replaces the user's recovery codes and returns the new
// plain codes. Only their hashes are stored.
func (s *Service) newRecoveryCodes(ctx context.Context, userID string) ([]string, error) {
	codes, err := util.NewRecoveryCodes(util.RecoveryCodeCount)
	if err != nil {
		return nil, err
	}
	now := s.now()
	rows := make([]model.MFARecoveryCode, len(codes))
	for i, c := range codes {
		rows[i] = model.MFARecoveryCode{
			ID: uuid.NewString(), UserID: userID,
			CodeHash: util.HashToken(util.NormalizeRecoveryCode(c)), CreatedAt: now,
		}
	}
	if err := s.tokenRepo.ReplaceRecoveryCodes(ctx, userID, rows); err != nil {
		return nil, err
	}
	return codes, nil
}

// errSchoolInactive is returned when the user's school has been deactivated.
var errSchoolInactive = apperrors.WithMessage(apperrors.ErrForbidden, "this school's account is not active; contact the Vidhya team")

// schoolOpen refuses users of a deactivated school. Platform users have no
// school and are not affected.
func (s *Service) schoolOpen(ctx context.Context, user *model.User) error {
	if user.SchoolID == nil || *user.SchoolID == "" {
		return nil
	}
	ok, err := s.userRepo.SchoolActive(ctx, *user.SchoolID)
	if err != nil {
		return fmt.Errorf("auth: school status: %w", err)
	}
	if !ok {
		return errSchoolInactive
	}
	return nil
}

func (s *Service) issueSession(ctx context.Context, user *model.User, remember bool, deviceLabel string) (*LoginResponse, error) {
	// Every sign-in (password, two-factor) opens a new session here; a
	// refresh continues one through openSession.
	now := s.now()
	return s.openSession(ctx, user, session{started: now, expires: now.Add(s.opts.SessionIdle), remember: remember, label: deviceLabel})
}

// session is a sign-in session: when it began, when it ends unless
// continued, and the device choice. It is carried from one refresh token to
// the next.
type session struct {
	started, expires time.Time
	remember         bool
	label            string
}

// openSession issues an access token that ends no later than the session,
// and a refresh token for the session (none until mandatory two-factor
// sign-in is set up: that user only gets a short access token).
func (s *Service) openSession(ctx context.Context, user *model.User, ss session) (*LoginResponse, error) {
	if err := s.schoolOpen(ctx, user); err != nil {
		return nil, err
	}
	setupRequired := s.mfaRoles[user.Role] && !user.MFAEnabled
	token, expiresAt, err := s.issuer.GenerateAccessTokenUntil(subjectOf(user, setupRequired), ss.expires)
	if err != nil {
		return nil, fmt.Errorf("auth.openSession: generate token: %w", err)
	}
	view := toView(user)
	resp := &LoginResponse{
		AccessToken:      token,
		ExpiresAt:        expiresAt,
		MFASetupRequired: setupRequired,
		User:             &view,
	}
	if !setupRequired {
		refreshToken, err := s.issueRefreshToken(ctx, user.ID, ss)
		if err != nil {
			return nil, err
		}
		end := ss.started.Add(s.opts.SessionMax)
		resp.RefreshToken, resp.SessionExpiresAt, resp.SessionEndsAt, resp.Remember = refreshToken, &ss.expires, &end, ss.remember
	}
	return resp, nil
}

func (s *Service) isLocked(u *model.User) bool {
	return u.LockedUntil != nil && u.LockedUntil.After(s.now())
}

func (s *Service) registerFailure(ctx context.Context, u *model.User) {
	count, err := s.userRepo.RegisterFailedLogin(ctx, u.ID)
	if err != nil || count < s.opts.MaxFailedLogins {
		return
	}
	until := s.now().Add(s.opts.LockoutDuration)
	_ = s.userRepo.UpdateColumns(ctx, u.ID, map[string]interface{}{
		"locked_until": until, "failed_login_count": 0,
	})
	s.notify(ctx, u, notify.AccountLockedEmail(u.FirstName, s.opts.LockoutDuration.String()))
}

func (s *Service) clearFailures(ctx context.Context, u *model.User) {
	if u.FailedLoginCount == 0 && u.LockedUntil == nil {
		return
	}
	_ = s.userRepo.UpdateColumns(ctx, u.ID, map[string]interface{}{
		"failed_login_count": 0, "locked_until": nil,
	})
}

func (s *Service) issueRefreshToken(ctx context.Context, userID string, ss session) (string, error) {
	deviceLabel := ss.label
	raw, err := util.RandomToken(32)
	if err != nil {
		return "", fmt.Errorf("auth.issueRefreshToken: %w", err)
	}
	if len(deviceLabel) > 100 {
		deviceLabel = deviceLabel[:100]
	}
	row := &model.RefreshToken{
		ID:          uuid.NewString(),
		UserID:      userID,
		TokenHash:   util.HashToken(raw),
		DeviceLabel: deviceLabel,
		ExpiresAt:   ss.expires,
		// The hard end is enforced from this, carried across rotations.
		SessionStartedAt: &ss.started,
		Remember:         ss.remember,
	}
	if err := s.tokenRepo.CreateRefreshToken(ctx, row); err != nil {
		return "", fmt.Errorf("auth.issueRefreshToken: store: %w", err)
	}
	return raw, nil
}

// Refresh exchanges a valid refresh token for a new access token AND a new
// refresh token (rotation). The presented token is consumed atomically, so
// a stolen token can be used at most once and concurrent replays fail.
//
// A plain refresh keeps the session's end: background calls never keep an
// unattended session alive. With extend (the user chose to continue) the
// session runs for another SessionIdle, never past SessionMax after sign-in.
func (s *Service) Refresh(ctx context.Context, refreshToken string, extend bool) (*LoginResponse, error) {
	invalid := apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid refresh token")
	if util.IsStrEmpty(refreshToken) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "refreshToken is required")
	}
	row, err := s.tokenRepo.GetRefreshTokenByHash(ctx, util.HashToken(refreshToken))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, invalid
		}
		return nil, fmt.Errorf("auth.Refresh: %w", err)
	}
	consumed, err := s.tokenRepo.ConsumeRefreshToken(ctx, row.ID)
	if err != nil {
		return nil, fmt.Errorf("auth.Refresh: %w", err)
	}
	if !consumed {
		return nil, invalid
	}
	now := s.now()
	expired := apperrors.WithMessage(apperrors.ErrUnauthorized, "your session has ended; sign in again")
	if !now.Before(row.ExpiresAt) {
		return nil, expired
	}
	started := row.CreatedAt
	if row.SessionStartedAt != nil {
		started = *row.SessionStartedAt
	}
	end := started.Add(s.opts.SessionMax)
	if !now.Before(end) {
		return nil, expired
	}
	ss := session{started: started, expires: row.ExpiresAt, remember: row.Remember, label: row.DeviceLabel}
	if extend {
		ss.expires = now.Add(s.opts.SessionIdle)
	}
	if ss.expires.After(end) {
		ss.expires = end
	}

	user, err := s.userRepo.GetByID(ctx, row.UserID)
	if err != nil {
		return nil, invalid
	}
	if !user.IsActive {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "this account has been deactivated")
	}
	return s.openSession(ctx, user, ss)
}

// EndAllSessions signs every user out: every access token stops working at
// once (token versions move on) and every refresh token is deleted. The API
// calls it when it starts, so a restart or a deploy never leaves anyone
// signed in. It returns how many saved sessions were ended.
func (s *Service) EndAllSessions(ctx context.Context) (int64, error) {
	n, err := s.userRepo.RevokeAllSessions(ctx)
	if err != nil {
		return 0, fmt.Errorf("auth.EndAllSessions: %w", err)
	}
	return n, nil
}

// Logout revokes every session of the user (all devices).
func (s *Service) Logout(ctx context.Context, userID string) error {
	return s.userRepo.RevokeSessions(ctx, userID)
}

// LogoutDevice ends one session of the user: the one the refresh token
// belongs to. A token of another user, or none, changes nothing.
func (s *Service) LogoutDevice(ctx context.Context, userID, refreshToken string) error {
	if util.IsStrEmpty(refreshToken) {
		return nil
	}
	row, err := s.tokenRepo.GetRefreshTokenByHash(ctx, util.HashToken(refreshToken))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return fmt.Errorf("auth.LogoutDevice: %w", err)
	}
	if row.UserID != userID {
		return nil
	}
	if err := s.tokenRepo.DeleteRefreshToken(ctx, row.ID); err != nil {
		return fmt.Errorf("auth.LogoutDevice: %w", err)
	}
	return nil
}

// RequestPasswordReset emails a one-time reset link. It always succeeds
// from the caller's perspective so it cannot be used to discover accounts.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	if !util.IsValidEmail(email) {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "a valid email is required")
	}
	user, err := s.userRepo.GetByEmail(ctx, strings.TrimSpace(email))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return fmt.Errorf("auth.RequestPasswordReset: %w", err)
	}
	if !user.IsActive {
		return nil
	}
	raw, err := s.newResetToken(ctx, user.ID, passwordResetTTL)
	if err != nil {
		return err
	}
	s.notify(ctx, user, notify.PasswordResetEmail(user.FirstName, s.link("/reset-password", raw)))
	return nil
}

// newResetToken replaces any outstanding reset/invite token for the user.
func (s *Service) newResetToken(ctx context.Context, userID string, ttl time.Duration) (string, error) {
	if err := s.tokenRepo.DeletePasswordResetTokensForUser(ctx, userID); err != nil {
		return "", err
	}
	raw, err := util.RandomToken(32)
	if err != nil {
		return "", fmt.Errorf("auth.newResetToken: %w", err)
	}
	row := &model.PasswordResetToken{
		ID:        uuid.NewString(),
		UserID:    userID,
		TokenHash: util.HashToken(raw),
		ExpiresAt: s.now().Add(ttl),
	}
	if err := s.tokenRepo.CreatePasswordResetToken(ctx, row); err != nil {
		return "", fmt.Errorf("auth.newResetToken: store: %w", err)
	}
	return raw, nil
}

func (s *Service) link(path, token string) string {
	return s.opts.PublicAppURL + path + "?token=" + url.QueryEscape(token)
}

// ResetPassword validates a reset/invite token and sets a new password.
func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) error {
	invalid := apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid or expired reset token")
	if util.IsStrEmpty(token) || util.IsStrEmpty(newPassword) {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "token and newPassword are required")
	}
	row, err := s.tokenRepo.GetPasswordResetTokenByHash(ctx, util.HashToken(token))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return invalid
		}
		return fmt.Errorf("auth.ResetPassword: %w", err)
	}
	if row.UsedAt != nil || s.now().After(row.ExpiresAt) {
		return invalid
	}
	user, err := s.userRepo.GetByID(ctx, row.UserID)
	if err != nil || !user.IsActive {
		return invalid
	}
	if reason := util.ValidatePasswordPolicy(newPassword, user.Email); reason != "" {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, reason)
	}
	consumed, err := s.tokenRepo.ConsumePasswordResetToken(ctx, row.ID)
	if err != nil {
		return fmt.Errorf("auth.ResetPassword: %w", err)
	}
	if !consumed {
		return invalid
	}
	if err := s.setPassword(ctx, user, newPassword); err != nil {
		return err
	}
	return nil
}

// ChangePassword updates the password for the authenticated user and signs
// out every other session.
func (s *Service) ChangePassword(ctx context.Context, userID string, req ChangePasswordRequest) error {
	if util.IsStrEmpty(req.CurrentPassword) || util.IsStrEmpty(req.NewPassword) {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "currentPassword and newPassword are required")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("auth.ChangePassword: %w", err)
	}
	if !util.ComparePassword(user.PasswordHash, req.CurrentPassword) {
		s.registerFailure(ctx, user)
		return apperrors.WithMessage(apperrors.ErrUnauthorized, "current password is incorrect")
	}
	if req.CurrentPassword == req.NewPassword {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "new password must differ from the current password")
	}
	if reason := util.ValidatePasswordPolicy(req.NewPassword, user.Email); reason != "" {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, reason)
	}
	return s.setPassword(ctx, user, req.NewPassword)
}

func (s *Service) setPassword(ctx context.Context, user *model.User, plain string) error {
	hash, err := util.HashPassword(plain)
	if err != nil {
		return fmt.Errorf("auth.setPassword: hash: %w", err)
	}
	if err := s.userRepo.UpdateColumns(ctx, user.ID, map[string]interface{}{
		"password_hash": hash, "failed_login_count": 0, "locked_until": nil,
	}); err != nil {
		return fmt.Errorf("auth.setPassword: %w", err)
	}
	if err := s.userRepo.RevokeSessions(ctx, user.ID); err != nil {
		return fmt.Errorf("auth.setPassword: revoke: %w", err)
	}
	s.notify(ctx, user, notify.PasswordChangedEmail(user.FirstName))
	return nil
}

// ------------------------------------------------------------------ MFA ---

// MFAStatus returns whether two-factor sign-in is enabled for the caller.
func (s *Service) MFAStatus(ctx context.Context, userID string) (*MFAStatusResponse, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, apperrors.ErrNotFound
	}
	resp := &MFAStatusResponse{Enabled: user.MFAEnabled, Required: s.mfaRoles[user.Role]}
	if user.MFAEnabled {
		if resp.RecoveryCodesRemaining, err = s.tokenRepo.CountUnusedRecoveryCodes(ctx, user.ID); err != nil {
			return nil, err
		}
	}
	switch {
	case user.MFAEnabled:
		resp.Message = "two-factor sign-in is enabled"
	case resp.Required:
		resp.Message = "two-factor sign-in is required for your role; call /auth/mfa/setup"
	default:
		resp.Message = "two-factor sign-in is not enabled"
	}
	return resp, nil
}

// SetupMFA generates a new TOTP secret and stores it as pending until the
// user proves possession via EnableMFA.
func (s *Service) SetupMFA(ctx context.Context, userID string) (*MFASetupResponse, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, apperrors.ErrNotFound
	}
	if user.MFAEnabled {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "two-factor sign-in is already enabled")
	}
	secret, err := util.NewTOTPSecret()
	if err != nil {
		return nil, err
	}
	sealed, err := s.box.Seal(secret)
	if err != nil {
		return nil, err
	}
	if err := s.userRepo.UpdateColumns(ctx, user.ID, map[string]interface{}{"mfa_pending_secret": sealed}); err != nil {
		return nil, err
	}
	return &MFASetupResponse{
		Secret:          secret,
		ProvisioningURI: util.TOTPProvisioningURI(secret, user.Email, s.opts.TOTPIssuer),
	}, nil
}

// EnableMFA confirms enrolment with a code from the authenticator app. All
// existing sessions are revoked and a fresh full session is returned.
func (s *Service) EnableMFA(ctx context.Context, userID, code string) (*LoginResponse, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, apperrors.ErrNotFound
	}
	if user.MFAEnabled {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "two-factor sign-in is already enabled")
	}
	if user.MFAPendingSecret == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "call /auth/mfa/setup first")
	}
	// A half-finished enrolment sealed under an earlier MFA_ENCRYPTION_KEY
	// cannot be read. Nothing is lost (it was never switched on), so ask
	// the user to start again rather than fail with a 500.
	if _, err := s.box.Open(user.MFAPendingSecret); err != nil {
		logger.Log.WarnCtx(ctx, "MFA_PENDING_UNREADABLE: pending two-factor secret cannot be decrypted (was MFA_ENCRYPTION_KEY changed?); user asked to set up again")
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "this enrolment has expired; call /auth/mfa/setup again")
	}
	ok, err := s.checkTOTP(ctx, user, user.MFAPendingSecret, code)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "invalid verification code")
	}
	codes, err := s.newRecoveryCodes(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if err := s.userRepo.UpdateColumns(ctx, user.ID, map[string]interface{}{
		"mfa_enabled": true, "mfa_secret": user.MFAPendingSecret, "mfa_pending_secret": "",
	}); err != nil {
		return nil, err
	}
	if err := s.userRepo.RevokeSessions(ctx, user.ID); err != nil {
		return nil, err
	}
	s.notify(ctx, user, notify.MFAChangedEmail(user.FirstName, true))
	fresh, err := s.userRepo.GetByID(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	resp, err := s.issueSession(ctx, fresh, false, "")
	if err != nil {
		return nil, err
	}
	resp.RecoveryCodes = codes
	return resp, nil
}

// DisableMFA turns two-factor sign-in off (requires password + code). Not
// allowed for roles where MFA is mandatory.
func (s *Service) DisableMFA(ctx context.Context, userID string, req MFADisableRequest) error {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return apperrors.ErrNotFound
	}
	if !user.MFAEnabled {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "two-factor sign-in is not enabled")
	}
	if s.mfaRoles[user.Role] {
		return apperrors.WithMessage(apperrors.ErrForbidden, "two-factor sign-in is mandatory for your role")
	}
	if !util.ComparePassword(user.PasswordHash, req.Password) {
		s.registerFailure(ctx, user)
		return apperrors.WithMessage(apperrors.ErrUnauthorized, "password is incorrect")
	}
	ok, err := s.checkTOTP(ctx, user, user.MFASecret, req.Code)
	if err != nil {
		return err
	}
	if !ok {
		return apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid verification code")
	}
	return s.clearMFA(ctx, user)
}

// RegenerateRecoveryCodes replaces all of the caller's recovery codes. It
// needs the password and a current authenticator code; old codes stop
// working at once.
func (s *Service) RegenerateRecoveryCodes(ctx context.Context, userID string, req MFARecoveryCodesRequest) (*MFARecoveryCodesResponse, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, apperrors.ErrNotFound
	}
	if !user.MFAEnabled {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "two-factor sign-in is not enabled")
	}
	if !util.ComparePassword(user.PasswordHash, req.Password) {
		s.registerFailure(ctx, user)
		return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "password is incorrect")
	}
	ok, err := s.checkTOTP(ctx, user, user.MFASecret, req.Code)
	if err != nil {
		return nil, err
	}
	if !ok {
		s.registerFailure(ctx, user)
		return nil, apperrors.WithMessage(apperrors.ErrUnauthorized, "invalid verification code")
	}
	codes, err := s.newRecoveryCodes(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	s.notify(ctx, user, notify.RecoveryCodesRegeneratedEmail(user.FirstName))
	return &MFARecoveryCodesResponse{RecoveryCodes: codes}, nil
}

// ResetMFA is the administrator recovery path for a user who lost their
// phone: it clears the second factor and signs the user out everywhere.
func (s *Service) ResetMFA(ctx context.Context, userID string) error {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return apperrors.ErrNotFound
	}
	return s.clearMFA(ctx, user)
}

func (s *Service) clearMFA(ctx context.Context, user *model.User) error {
	if err := s.userRepo.UpdateColumns(ctx, user.ID, map[string]interface{}{
		"mfa_enabled": false, "mfa_secret": "", "mfa_pending_secret": "", "mfa_last_step": 0,
	}); err != nil {
		return err
	}
	if err := s.tokenRepo.ReplaceRecoveryCodes(ctx, user.ID, nil); err != nil {
		return err
	}
	if err := s.userRepo.RevokeSessions(ctx, user.ID); err != nil {
		return err
	}
	s.notify(ctx, user, notify.MFAChangedEmail(user.FirstName, false))
	return nil
}

// Unlock clears a brute-force lockout (administrator action).
func (s *Service) Unlock(ctx context.Context, userID string) error {
	return s.userRepo.UpdateColumns(ctx, userID, map[string]interface{}{
		"failed_login_count": 0, "locked_until": nil,
	})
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
	v := toView(user)
	return &v, nil
}

// ------------------------------------------------------- user creation ---

// CreateUserRequest is used internally by other services (school, student,
// teacher, parent onboarding) to create a login.
//
// If Password is empty the account is created without a usable password and
// an invitation email with a one-time "set your password" link is queued
// (recommended: administrators should never know users' passwords).
type CreateUserRequest struct {
	SchoolID   *string
	SchoolName string // used in the invitation email
	Role       model.Role
	FirstName  string
	LastName   string
	Email      string
	Phone      string
	Password   string
}

// CreateUser creates a new login for any role.
func (s *Service) CreateUser(ctx context.Context, req CreateUserRequest) (*model.User, error) {
	req.Email = strings.TrimSpace(req.Email)
	if util.IsStrEmpty(req.FirstName) || util.IsStrEmpty(req.LastName) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "firstName and lastName are required")
	}
	if len(req.FirstName) > 150 || len(req.LastName) > 150 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "names must be at most 150 characters")
	}
	if !util.IsValidEmail(req.Email) || len(req.Email) > 255 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "a valid email is required")
	}
	if !req.Role.IsValid() {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "role is invalid")
	}
	if req.Role != model.RoleAdmin && (req.SchoolID == nil || *req.SchoolID == "") {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "schoolId is required for non-admin users")
	}
	if req.Password != "" {
		if reason := util.ValidatePasswordPolicy(req.Password, req.Email); reason != "" {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, reason)
		}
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

	hash := util.UnusablePasswordHash
	if req.Password != "" {
		hash, err = util.HashPassword(req.Password)
		if err != nil {
			return nil, fmt.Errorf("auth.CreateUser: hash password: %w", err)
		}
	}

	user := &model.User{
		ID:           uuid.NewString(),
		SchoolID:     req.SchoolID,
		Role:         req.Role,
		FirstName:    strings.TrimSpace(req.FirstName),
		LastName:     strings.TrimSpace(req.LastName),
		Email:        req.Email,
		Phone:        phone,
		PasswordHash: hash,
		IsActive:     true,
	}
	if err := s.userRepo.Create(ctx, user); err != nil {
		return nil, fmt.Errorf("auth.CreateUser: %w", err)
	}

	if req.Password == "" {
		if err := s.SendInvite(ctx, user, req.SchoolName); err != nil {
			return nil, err
		}
	}
	return user, nil
}

// SendInvite (re)issues a "set your password" link for a user.
func (s *Service) SendInvite(ctx context.Context, user *model.User, schoolName string) error {
	raw, err := s.newResetToken(ctx, user.ID, s.opts.InviteTTL)
	if err != nil {
		return err
	}
	if schoolName == "" {
		schoolName = "your school"
	}
	msg := notify.InviteEmail(user.FirstName, schoolName, string(user.Role),
		s.link("/accept-invite", raw), s.opts.InviteTTL.String())
	if s.outbox == nil {
		return nil
	}
	if err := s.outbox.EnqueueEmail(ctx, user.SchoolID, user.Email, msg); err != nil {
		return fmt.Errorf("auth.SendInvite: %w", err)
	}
	return nil
}

// notify queues a best-effort security email; failures never block auth.
func (s *Service) notify(ctx context.Context, u *model.User, msg notify.Message) {
	if s.outbox == nil {
		return
	}
	_ = s.outbox.EnqueueEmail(ctx, u.SchoolID, u.Email, msg)
}

func subjectOf(u *model.User, setupRequired bool) util.TokenSubject {
	schoolID := ""
	if u.SchoolID != nil {
		schoolID = *u.SchoolID
	}
	return util.TokenSubject{
		UserID: u.ID, SchoolID: schoolID, Email: u.Email, Role: u.Role,
		Version: u.TokenVersion, MFASetupRequired: setupRequired,
	}
}

func toView(u *model.User) UserView {
	schoolID := ""
	if u.SchoolID != nil {
		schoolID = *u.SchoolID
	}
	return UserView{
		ID: u.ID, SchoolID: schoolID, Role: u.Role, FirstName: u.FirstName,
		LastName: u.LastName, Email: u.Email, MFAEnabled: u.MFAEnabled,
	}
}
