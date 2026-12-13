package auth_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/util"
)

const goodPassword = "Secret@12345"

type fixture struct {
	db     *gorm.DB
	svc    *auth.Service
	users  *repository.UserRepository
	issuer *util.JWTIssuer
}

func newFixture(t *testing.T, opts auth.Options) *fixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.RefreshToken{},
		&model.PasswordResetToken{}, &model.NotificationOutbox{}))
	users := repository.NewUserRepository(db)
	issuer := util.NewJWTIssuer("test-secret-0123456789-0123456789", "vidhya-test", time.Hour)
	if opts.MFAKey == "" {
		opts.MFAKey = "test-mfa-key-0123456789-0123456789"
	}
	if opts.PublicAppURL == "" {
		opts.PublicAppURL = "https://app.test"
	}
	svc, err := auth.NewService(users, repository.NewTokenRepository(db), issuer, notify.NewOutbox(db), opts)
	require.NoError(t, err)
	return &fixture{db: db, svc: svc, users: users, issuer: issuer}
}

func (f *fixture) user(t *testing.T, email string, role model.Role, password string) *model.User {
	t.Helper()
	school := "school-1"
	var sid *string
	if role != model.RoleAdmin {
		sid = &school
	}
	u, err := f.svc.CreateUser(context.Background(), auth.CreateUserRequest{
		SchoolID: sid, Role: role, FirstName: "Test", LastName: strings.Split(email, "@")[0],
		Email: email, Phone: "+9198765" + strings.Repeat("1", 5), Password: password,
	})
	require.NoError(t, err)
	return u
}

func (f *fixture) lastEmail(t *testing.T, to string) model.NotificationOutbox {
	t.Helper()
	var row model.NotificationOutbox
	require.NoError(t, f.db.Where("recipient = ?", to).Order("created_at DESC").First(&row).Error)
	return row
}

func tokenFromLink(t *testing.T, body string) string {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "https://app.test/") {
			u, err := url.Parse(strings.TrimSpace(line))
			require.NoError(t, err)
			return u.Query().Get("token")
		}
	}
	t.Fatalf("no link in email body: %s", body)
	return ""
}

func appCode(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

func TestLoginSuccess(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "teacher@school.test", model.RoleTeacher, goodPassword)

	resp, err := f.svc.Login(context.Background(), auth.LoginRequest{Email: "Teacher@School.test", Password: goodPassword})
	require.NoError(t, err)
	require.NotEmpty(t, resp.AccessToken)
	require.Empty(t, resp.RefreshToken, "no refresh token unless rememberDevice")
	require.Equal(t, u.ID, resp.User.ID)

	claims, err := f.issuer.ParseAccessToken(resp.AccessToken)
	require.NoError(t, err)
	require.Equal(t, model.RoleTeacher, claims.Role)
	require.Equal(t, "school-1", claims.SchoolID)
}

func TestLoginFailuresAreGeneric(t *testing.T) {
	f := newFixture(t, auth.Options{})
	f.user(t, "x@test.local", model.RoleStudent, goodPassword)

	_, errWrong := f.svc.Login(context.Background(), auth.LoginRequest{Email: "x@test.local", Password: "wrong"})
	_, errUnknown := f.svc.Login(context.Background(), auth.LoginRequest{Email: "nobody@test.local", Password: "wrong"})
	require.Error(t, errWrong)
	require.Error(t, errUnknown)
	require.Equal(t, errWrong.Error(), errUnknown.Error(), "must not reveal whether the account exists")
	_, err := f.svc.Login(context.Background(), auth.LoginRequest{})
	require.Equal(t, "INVALID_PAYLOAD", appCode(err))
}

func TestAccountLocksAfterRepeatedFailuresAndNotifiesUser(t *testing.T) {
	f := newFixture(t, auth.Options{MaxFailedLogins: 3, LockoutDuration: time.Hour})
	u := f.user(t, "lock@test.local", model.RoleParent, goodPassword)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		_, err := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: "bad"})
		require.Error(t, err)
	}
	// Even the right password is refused while locked.
	_, err := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: goodPassword})
	require.Error(t, err)
	require.Contains(t, f.lastEmail(t, u.Email).Subject, "locked")

	require.NoError(t, f.svc.Unlock(ctx, u.ID))
	_, err = f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: goodPassword})
	require.NoError(t, err)
}

func TestDeactivatedUserCannotLogin(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "gone@test.local", model.RoleTeacher, goodPassword)
	require.NoError(t, f.users.SetActive(context.Background(), u.ID, false))
	_, err := f.svc.Login(context.Background(), auth.LoginRequest{Email: u.Email, Password: goodPassword})
	require.Equal(t, "FORBIDDEN", appCode(err))
}

func TestRefreshTokenRotationRejectsReplay(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "r@test.local", model.RoleTeacher, goodPassword)
	ctx := context.Background()

	resp, err := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: goodPassword, RememberDevice: true})
	require.NoError(t, err)
	require.NotEmpty(t, resp.RefreshToken)

	next, err := f.svc.Refresh(ctx, resp.RefreshToken)
	require.NoError(t, err)
	require.NotEqual(t, resp.RefreshToken, next.RefreshToken, "refresh token must rotate")

	_, err = f.svc.Refresh(ctx, resp.RefreshToken)
	require.Error(t, err, "an already-used refresh token must be rejected")
	_, err = f.svc.Refresh(ctx, next.RefreshToken)
	require.NoError(t, err)
}

func TestPasswordResetFlowIsSingleUseAndRevokesSessions(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "reset@test.local", model.RoleTeacher, goodPassword)
	ctx := context.Background()
	before, _ := f.users.GetByID(ctx, u.ID)

	require.NoError(t, f.svc.RequestPasswordReset(ctx, u.Email))
	require.NoError(t, f.svc.RequestPasswordReset(ctx, "unknown@test.local"), "unknown emails succeed silently")
	tok := tokenFromLink(t, f.lastEmail(t, u.Email).Body)

	require.Error(t, f.svc.ResetPassword(ctx, tok, "weak"), "policy enforced")
	require.NoError(t, f.svc.ResetPassword(ctx, tok, "Brand#New2026"))
	require.Error(t, f.svc.ResetPassword(ctx, tok, "Another#New2026"), "token is single-use")

	after, _ := f.users.GetByID(ctx, u.ID)
	require.Greater(t, after.TokenVersion, before.TokenVersion, "existing sessions revoked")
	_, err := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: "Brand#New2026"})
	require.NoError(t, err)
}

func TestNewResetLinkInvalidatesOlderOne(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "twice@test.local", model.RoleTeacher, goodPassword)
	ctx := context.Background()
	require.NoError(t, f.svc.RequestPasswordReset(ctx, u.Email))
	first := tokenFromLink(t, f.lastEmail(t, u.Email).Body)
	time.Sleep(5 * time.Millisecond)
	require.NoError(t, f.svc.RequestPasswordReset(ctx, u.Email))
	require.Error(t, f.svc.ResetPassword(ctx, first, "Brand#New2026"))
}

func TestChangePassword(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "chg@test.local", model.RoleStudent, goodPassword)
	ctx := context.Background()
	err := f.svc.ChangePassword(ctx, u.ID, auth.ChangePasswordRequest{CurrentPassword: "nope", NewPassword: "Brand#New2026"})
	require.Equal(t, "UNAUTHORIZED", appCode(err))
	err = f.svc.ChangePassword(ctx, u.ID, auth.ChangePasswordRequest{CurrentPassword: goodPassword, NewPassword: goodPassword})
	require.Equal(t, "INVALID_PAYLOAD", appCode(err))
	require.NoError(t, f.svc.ChangePassword(ctx, u.ID, auth.ChangePasswordRequest{CurrentPassword: goodPassword, NewPassword: "Brand#New2026"}))
	require.Contains(t, f.lastEmail(t, u.Email).Subject, "password was changed")
}

func TestCreateUserWithoutPasswordSendsInvite(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "invitee@test.local", model.RoleTeacher, "")
	ctx := context.Background()

	_, err := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: ""})
	require.Error(t, err)
	mail := f.lastEmail(t, u.Email)
	require.Contains(t, mail.Subject, "Welcome")
	require.NotContains(t, mail.Body, "password:", "passwords are never emailed")

	require.NoError(t, f.svc.ResetPassword(ctx, tokenFromLink(t, mail.Body), "Chosen#Pass2026"))
	_, err = f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: "Chosen#Pass2026"})
	require.NoError(t, err)
}

func TestCreateUserValidation(t *testing.T) {
	f := newFixture(t, auth.Options{})
	ctx := context.Background()
	sid := "school-1"
	base := auth.CreateUserRequest{SchoolID: &sid, Role: model.RoleTeacher, FirstName: "A", LastName: "B",
		Email: "v@test.local", Phone: "+919876500000", Password: goodPassword}

	bad := base
	bad.Password = "weakpass"
	_, err := f.svc.CreateUser(ctx, bad)
	require.Equal(t, "INVALID_PAYLOAD", appCode(err))

	bad = base
	bad.SchoolID = nil
	_, err = f.svc.CreateUser(ctx, bad)
	require.Equal(t, "INVALID_PAYLOAD", appCode(err), "non-admin users need a school")

	bad = base
	bad.Role = "SUPERUSER"
	_, err = f.svc.CreateUser(ctx, bad)
	require.Equal(t, "INVALID_PAYLOAD", appCode(err))

	_, err = f.svc.CreateUser(ctx, base)
	require.NoError(t, err)
	_, err = f.svc.CreateUser(ctx, base)
	require.Equal(t, "CONFLICT", appCode(err), "duplicate email")
}

func TestMFAEnrolmentAndLogin(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "mfa@test.local", model.RolePrincipal, goodPassword)
	ctx := context.Background()

	setup, err := f.svc.SetupMFA(ctx, u.ID)
	require.NoError(t, err)
	require.Contains(t, setup.ProvisioningURI, "otpauth://")

	_, err = f.svc.EnableMFA(ctx, u.ID, "000000")
	require.Error(t, err, "wrong code cannot enable")
	code, _ := util.TOTPCode(setup.Secret, time.Now())
	sess, err := f.svc.EnableMFA(ctx, u.ID, code)
	require.NoError(t, err)
	require.NotEmpty(t, sess.AccessToken)

	stored, _ := f.users.GetByID(ctx, u.ID)
	require.True(t, stored.MFAEnabled)
	require.NotContains(t, stored.MFASecret, setup.Secret, "secret is encrypted at rest")

	// Password alone is no longer enough.
	resp, err := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: goodPassword})
	require.NoError(t, err)
	require.True(t, resp.MFARequired)
	require.Empty(t, resp.AccessToken)

	_, err = f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: resp.MFAToken, Code: "123456"})
	require.Error(t, err)
	code, _ = util.TOTPCode(setup.Secret, time.Now())
	full, err := f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: resp.MFAToken, Code: code})
	require.NoError(t, err)
	require.NotEmpty(t, full.AccessToken)

	// The challenge token cannot be used as an access token.
	_, err = f.issuer.ParseAccessToken(resp.MFAToken)
	require.Error(t, err)

	// Disable needs password + code; admin reset clears it.
	require.Error(t, f.svc.DisableMFA(ctx, u.ID, auth.MFADisableRequest{Password: "bad", Code: code}))
	require.NoError(t, f.svc.ResetMFA(ctx, u.ID))
	resp, err = f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: goodPassword})
	require.NoError(t, err)
	require.False(t, resp.MFARequired)
}

func TestMandatoryMFAForRoleIssuesRestrictedToken(t *testing.T) {
	f := newFixture(t, auth.Options{MFARequiredRoles: []string{"ADMIN", "PRINCIPAL"}})
	u := f.user(t, "boss@test.local", model.RoleAdmin, goodPassword)
	ctx := context.Background()

	resp, err := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: goodPassword, RememberDevice: true})
	require.NoError(t, err)
	require.True(t, resp.MFASetupRequired)
	require.Empty(t, resp.RefreshToken, "no long-lived session before MFA enrolment")
	claims, err := f.issuer.ParseAccessToken(resp.AccessToken)
	require.NoError(t, err)
	require.True(t, claims.MFASetupRequired)

	setup, _ := f.svc.SetupMFA(ctx, u.ID)
	code, _ := util.TOTPCode(setup.Secret, time.Now())
	_, err = f.svc.EnableMFA(ctx, u.ID, code)
	require.NoError(t, err)
	code, _ = util.TOTPCode(setup.Secret, time.Now())
	require.Equal(t, "FORBIDDEN", appCode(f.svc.DisableMFA(ctx, u.ID, auth.MFADisableRequest{Password: goodPassword, Code: code})),
		"mandatory MFA cannot be switched off by the user")
}

func TestLogoutRevokesAllSessions(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "out@test.local", model.RoleTeacher, goodPassword)
	ctx := context.Background()
	resp, _ := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: goodPassword, RememberDevice: true})
	require.NoError(t, f.svc.Logout(ctx, u.ID))
	_, err := f.svc.Refresh(ctx, resp.RefreshToken)
	require.Error(t, err)
	after, _ := f.users.GetByID(ctx, u.ID)
	require.Equal(t, 1, after.TokenVersion)
}
