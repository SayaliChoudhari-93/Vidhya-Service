package auth_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/testutil"
	"vidhya-service/src/util"
)

const goodPassword = "Secret@12345"

type fixture struct {
	clock  *fakeClock
	db     *gorm.DB
	svc    *auth.Service
	users  *repository.UserRepository
	issuer *util.JWTIssuer
}

func newFixture(t *testing.T, opts auth.Options) *fixture {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "school-1")
	users := repository.NewUserRepository(db)
	issuer := util.NewJWTIssuer("test-secret-0123456789-0123456789", "vidhya-test", time.Hour)
	if opts.MFAKey == "" {
		opts.MFAKey = "test-mfa-key-0123456789-0123456789"
	}
	if opts.PublicAppURL == "" {
		opts.PublicAppURL = "https://app.test"
	}
	clock := &fakeClock{t: time.Now()}
	if opts.Now == nil {
		opts.Now = clock.Now
	}
	svc, err := auth.NewService(users, repository.NewTokenRepository(db), issuer, notify.NewOutbox(db), opts)
	require.NoError(t, err)
	return &fixture{clock: clock, db: db, svc: svc, users: users, issuer: issuer}
}

// fakeClock lets tests move time forward so each TOTP code is from a new
// 30-second step (a code can be used only once).
type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

// code advances the clock one TOTP step and returns the code for it.
func (f *fixture) code(t *testing.T, secret string) string {
	t.Helper()
	f.clock.t = f.clock.t.Add(30 * time.Second)
	c, err := util.TOTPCode(secret, f.clock.t)
	require.NoError(t, err)
	return c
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
	// Every sign-in opens a session that can be continued; "keep me signed
	// in" only decides whether the browser cookie outlives the browser.
	require.NotEmpty(t, resp.RefreshToken)
	require.NotNil(t, resp.SessionExpiresAt)
	require.False(t, resp.Remember)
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

	next, err := f.svc.Refresh(ctx, resp.RefreshToken, false)
	require.NoError(t, err)
	require.NotEqual(t, resp.RefreshToken, next.RefreshToken, "refresh token must rotate")

	_, err = f.svc.Refresh(ctx, resp.RefreshToken, false)
	require.Error(t, err, "an already-used refresh token must be rejected")
	_, err = f.svc.Refresh(ctx, next.RefreshToken, false)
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
	code := f.code(t, setup.Secret)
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
	code = f.code(t, setup.Secret)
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
	_, err = f.svc.EnableMFA(ctx, u.ID, f.code(t, setup.Secret))
	require.NoError(t, err)
	code := f.code(t, setup.Secret)
	require.Equal(t, "FORBIDDEN", appCode(f.svc.DisableMFA(ctx, u.ID, auth.MFADisableRequest{Password: goodPassword, Code: code})),
		"mandatory MFA cannot be switched off by the user")
}

func TestLogoutRevokesAllSessions(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "out@test.local", model.RoleTeacher, goodPassword)
	ctx := context.Background()
	resp, _ := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: goodPassword, RememberDevice: true})
	require.NoError(t, f.svc.Logout(ctx, u.ID))
	_, err := f.svc.Refresh(ctx, resp.RefreshToken, false)
	require.Error(t, err)
	after, _ := f.users.GetByID(ctx, u.ID)
	require.Equal(t, 1, after.TokenVersion)
}

// enrol turns on two-factor sign-in and returns the TOTP secret and the
// recovery codes shown at enrolment.
func (f *fixture) enrol(t *testing.T, u *model.User) (string, []string) {
	t.Helper()
	ctx := context.Background()
	setup, err := f.svc.SetupMFA(ctx, u.ID)
	require.NoError(t, err)
	sess, err := f.svc.EnableMFA(ctx, u.ID, f.code(t, setup.Secret))
	require.NoError(t, err)
	return setup.Secret, sess.RecoveryCodes
}

func (f *fixture) challenge(t *testing.T, u *model.User) string {
	t.Helper()
	resp, err := f.svc.Login(context.Background(), auth.LoginRequest{Email: u.Email, Password: goodPassword})
	require.NoError(t, err)
	require.True(t, resp.MFARequired)
	return resp.MFAToken
}

func TestTOTPCodeCannotBeReused(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "replay@test.local", model.RoleParent, goodPassword)
	ctx := context.Background()
	secret, _ := f.enrol(t, u)

	code := f.code(t, secret)
	_, err := f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f.challenge(t, u), Code: code})
	require.NoError(t, err)

	// Same code again, still inside its 90-second window: refused.
	_, err = f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f.challenge(t, u), Code: code})
	require.Equal(t, "UNAUTHORIZED", appCode(err), "a code works only once")

	// An older code that is still inside the drift window is refused too.
	older, _ := util.TOTPCode(secret, f.clock.t.Add(-30*time.Second))
	_, err = f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f.challenge(t, u), Code: older})
	require.Equal(t, "UNAUTHORIZED", appCode(err), "an older code cannot be used after a newer one")

	// The next code works.
	_, err = f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f.challenge(t, u), Code: f.code(t, secret)})
	require.NoError(t, err)

	// The code used to enable cannot be replayed to sign in either.
	f2 := newFixture(t, auth.Options{})
	u2 := f2.user(t, "enrol@test.local", model.RoleParent, goodPassword)
	setup, _ := f2.svc.SetupMFA(ctx, u2.ID)
	enableCode := f2.code(t, setup.Secret)
	_, err = f2.svc.EnableMFA(ctx, u2.ID, enableCode)
	require.NoError(t, err)
	_, err = f2.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f2.challenge(t, u2), Code: enableCode})
	require.Equal(t, "UNAUTHORIZED", appCode(err))
}

func TestDisableMFACodeCannotBeReused(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "dis@test.local", model.RoleStudent, goodPassword)
	ctx := context.Background()
	secret, _ := f.enrol(t, u)
	code := f.code(t, secret)
	_, err := f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f.challenge(t, u), Code: code})
	require.NoError(t, err)
	err = f.svc.DisableMFA(ctx, u.ID, auth.MFADisableRequest{Password: goodPassword, Code: code})
	require.Equal(t, "UNAUTHORIZED", appCode(err), "a code seen at sign-in cannot turn 2FA off")
	require.NoError(t, f.svc.DisableMFA(ctx, u.ID, auth.MFADisableRequest{Password: goodPassword, Code: f.code(t, secret)}))
	stored, _ := f.users.GetByID(ctx, u.ID)
	require.False(t, stored.MFAEnabled)
	require.Zero(t, stored.MFALastStep, "turning 2FA off resets replay state")
}

func TestClaimTOTPStepIsSingleUse(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "claim@test.local", model.RoleParent, goodPassword)
	ctx := context.Background()
	ok, err := f.users.ClaimTOTPStep(ctx, u.ID, 100)
	require.NoError(t, err)
	require.True(t, ok)
	for _, step := range []int64{100, 99, 1} {
		ok, err = f.users.ClaimTOTPStep(ctx, u.ID, step)
		require.NoError(t, err)
		require.False(t, ok, "step %d is not newer than 100", step)
	}
	ok, _ = f.users.ClaimTOTPStep(ctx, u.ID, 101)
	require.True(t, ok)
}

func TestRecoveryCodesSignInOnceEach(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "rec@test.local", model.RolePrincipal, goodPassword)
	ctx := context.Background()
	_, codes := f.enrol(t, u)
	require.Len(t, codes, util.RecoveryCodeCount, "codes are shown once, at enrolment")

	// Only hashes are stored.
	var rows []model.MFARecoveryCode
	require.NoError(t, f.db.Where("user_id = ?", u.ID).Find(&rows).Error)
	require.Len(t, rows, util.RecoveryCodeCount)
	for _, r := range rows {
		for _, c := range codes {
			require.NotContains(t, r.CodeHash, util.NormalizeRecoveryCode(c))
		}
	}

	st, err := f.svc.MFAStatus(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, util.RecoveryCodeCount, st.RecoveryCodesRemaining)

	// A recovery code signs in, typed in any case and without hyphens.
	typed := strings.ToLower(strings.ReplaceAll(codes[0], "-", ""))
	resp, err := f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f.challenge(t, u), RecoveryCode: typed, RememberDevice: true})
	require.NoError(t, err)
	require.NotEmpty(t, resp.AccessToken)
	require.NotEmpty(t, resp.RefreshToken)
	require.NotNil(t, resp.RecoveryCodesRemaining)
	require.Equal(t, util.RecoveryCodeCount-1, *resp.RecoveryCodesRemaining)
	mail := f.lastEmail(t, u.Email)
	require.Contains(t, mail.Subject, "recovery code was used")
	require.Contains(t, mail.Body, "9 recovery codes left")
	require.NotContains(t, mail.Body, codes[0], "the code itself is never emailed")

	// The same code never works twice.
	_, err = f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f.challenge(t, u), RecoveryCode: codes[0]})
	require.Equal(t, "UNAUTHORIZED", appCode(err))

	// Made-up and malformed codes fail.
	for _, bad := range []string{"AAAA-AAAA-AAAA-AAAA", "not-a-code", "1111-1111-1111-1111"} {
		_, err = f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f.challenge(t, u), RecoveryCode: bad})
		require.Equal(t, "UNAUTHORIZED", appCode(err), bad)
	}

	st, _ = f.svc.MFAStatus(ctx, u.ID)
	require.Equal(t, util.RecoveryCodeCount-1, st.RecoveryCodesRemaining)
}

func TestVerifyMFAWantsExactlyOneFactor(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "one@test.local", model.RoleParent, goodPassword)
	ctx := context.Background()
	secret, codes := f.enrol(t, u)
	tok := f.challenge(t, u)
	_, err := f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: tok})
	require.Equal(t, "INVALID_PAYLOAD", appCode(err))
	_, err = f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: tok, Code: f.code(t, secret), RecoveryCode: codes[0]})
	require.Equal(t, "INVALID_PAYLOAD", appCode(err))
	// Nothing was spent by the rejected request.
	_, err = f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: tok, RecoveryCode: codes[0]})
	require.NoError(t, err)
}

func TestWrongRecoveryCodesLockTheAccount(t *testing.T) {
	f := newFixture(t, auth.Options{MaxFailedLogins: 3, LockoutDuration: time.Hour})
	u := f.user(t, "lockrec@test.local", model.RoleParent, goodPassword)
	ctx := context.Background()
	_, codes := f.enrol(t, u)
	tok := f.challenge(t, u)
	for i := 0; i < 3; i++ {
		_, err := f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: tok, RecoveryCode: "AAAA-AAAA-AAAA-AAAA"})
		require.Error(t, err)
	}
	// Locked: even a valid code is refused now.
	_, err := f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: tok, RecoveryCode: codes[1]})
	require.Equal(t, "UNAUTHORIZED", appCode(err))
}

func TestRegenerateRecoveryCodes(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "regen@test.local", model.RoleTeacher, goodPassword)
	ctx := context.Background()

	// Not possible before 2FA is on.
	_, err := f.svc.RegenerateRecoveryCodes(ctx, u.ID, auth.MFARecoveryCodesRequest{Password: goodPassword, Code: "123456"})
	require.Equal(t, "INVALID_PAYLOAD", appCode(err))

	secret, old := f.enrol(t, u)
	_, err = f.svc.RegenerateRecoveryCodes(ctx, u.ID, auth.MFARecoveryCodesRequest{Password: "Wrong@12345", Code: f.code(t, secret)})
	require.Equal(t, "UNAUTHORIZED", appCode(err), "password is required")
	_, err = f.svc.RegenerateRecoveryCodes(ctx, u.ID, auth.MFARecoveryCodesRequest{Password: goodPassword, Code: "000000"})
	require.Equal(t, "UNAUTHORIZED", appCode(err), "a current code is required")

	resp, err := f.svc.RegenerateRecoveryCodes(ctx, u.ID, auth.MFARecoveryCodesRequest{Password: goodPassword, Code: f.code(t, secret)})
	require.NoError(t, err)
	require.Len(t, resp.RecoveryCodes, util.RecoveryCodeCount)
	require.Contains(t, f.lastEmail(t, u.Email).Subject, "New two-factor recovery codes")

	// Old codes stop working; new ones work.
	_, err = f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f.challenge(t, u), RecoveryCode: old[0]})
	require.Equal(t, "UNAUTHORIZED", appCode(err))
	_, err = f.svc.VerifyMFA(ctx, auth.MFAVerifyRequest{MFAToken: f.challenge(t, u), RecoveryCode: resp.RecoveryCodes[0]})
	require.NoError(t, err)
}

func TestResetMFADeletesRecoveryCodes(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "resetrec@test.local", model.RoleTeacher, goodPassword)
	ctx := context.Background()
	f.enrol(t, u)
	require.NoError(t, f.svc.ResetMFA(ctx, u.ID))
	var n int64
	require.NoError(t, f.db.Model(&model.MFARecoveryCode{}).Where("user_id = ?", u.ID).Count(&n).Error)
	require.Zero(t, n)
	st, _ := f.svc.MFAStatus(ctx, u.ID)
	require.False(t, st.Enabled)
	require.Zero(t, st.RecoveryCodesRemaining)
}

// An enrolment that was started, then left while MFA_ENCRYPTION_KEY was
// changed, cannot be decrypted. Finishing it must give a 400 asking the
// user to set up again, not a 500 (found by the live Postman run); a new
// setup then works.
func TestEnableMFAWithUnreadablePendingSecretAsksToStartAgain(t *testing.T) {
	f := newFixture(t, auth.Options{})
	u := f.user(t, "stale-mfa@test.local", model.RolePrincipal, goodPassword)
	ctx := context.Background()

	_, err := f.svc.SetupMFA(ctx, u.ID)
	require.NoError(t, err)
	require.NoError(t, f.users.UpdateColumns(ctx, u.ID, map[string]interface{}{"mfa_pending_secret": "sealed-under-an-old-key"}))

	_, err = f.svc.EnableMFA(ctx, u.ID, "123456")
	require.Equal(t, apperrors.ErrInvalidPayload.Code, appCode(err))
	require.Contains(t, err.Error(), "setup again")

	setup, err := f.svc.SetupMFA(ctx, u.ID)
	require.NoError(t, err)
	_, err = f.svc.EnableMFA(ctx, u.ID, f.code(t, setup.Secret))
	require.NoError(t, err)
}

// A session lasts SessionIdle. A plain refresh (the app renewing its access
// token in the background) keeps the session's end, so an unattended screen
// is signed out on time; no access token outlives the session.
func TestSessionEndsAfterIdleTimeWithoutContinue(t *testing.T) {
	f := newFixture(t, auth.Options{SessionIdle: 10 * time.Minute, SessionMax: time.Hour})
	u := f.user(t, "idle@test.local", model.RoleTeacher, goodPassword)
	ctx := context.Background()

	resp, err := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: goodPassword})
	require.NoError(t, err)
	end := *resp.SessionExpiresAt
	require.WithinDuration(t, f.clock.t.Add(10*time.Minute), end, time.Second)
	require.False(t, resp.ExpiresAt.After(end.Add(time.Second)), "the access token must not outlive the session")

	f.clock.t = f.clock.t.Add(8 * time.Minute)
	next, err := f.svc.Refresh(ctx, resp.RefreshToken, false)
	require.NoError(t, err)
	// (Postgres keeps microseconds, so allow a millisecond.)
	require.WithinDuration(t, end, *next.SessionExpiresAt, time.Millisecond, "a background refresh must not extend the session")

	f.clock.t = f.clock.t.Add(3 * time.Minute) // 11 minutes after sign-in
	_, err = f.svc.Refresh(ctx, next.RefreshToken, false)
	require.Equal(t, "UNAUTHORIZED", appCode(err))
	_, err = f.svc.Refresh(ctx, next.RefreshToken, true)
	require.Error(t, err, "an ended session cannot be continued")
}

// Choosing to continue gives another SessionIdle, never past SessionMax
// after sign-in; after that the user must sign in again.
func TestContinueExtendsUpToTheHardEnd(t *testing.T) {
	f := newFixture(t, auth.Options{SessionIdle: 10 * time.Minute, SessionMax: 25 * time.Minute})
	u := f.user(t, "cont@test.local", model.RoleTeacher, goodPassword)
	ctx := context.Background()
	signIn := f.clock.t

	resp, err := f.svc.Login(ctx, auth.LoginRequest{Email: u.Email, Password: goodPassword})
	require.NoError(t, err)
	require.WithinDuration(t, signIn.Add(25*time.Minute), *resp.SessionEndsAt, time.Second)

	f.clock.t = signIn.Add(9 * time.Minute)
	r2, err := f.svc.Refresh(ctx, resp.RefreshToken, true)
	require.NoError(t, err)
	require.WithinDuration(t, signIn.Add(19*time.Minute), *r2.SessionExpiresAt, time.Second)

	f.clock.t = signIn.Add(18 * time.Minute)
	r3, err := f.svc.Refresh(ctx, r2.RefreshToken, true)
	require.NoError(t, err)
	require.WithinDuration(t, signIn.Add(25*time.Minute), *r3.SessionExpiresAt, time.Second, "continuing stops at the hard end")

	f.clock.t = signIn.Add(25 * time.Minute)
	_, err = f.svc.Refresh(ctx, r3.RefreshToken, true)
	require.Equal(t, "UNAUTHORIZED", appCode(err))
}

// A restart ends every session: old access tokens carry a stale version and
// old refresh tokens are gone.
func TestEndAllSessionsSignsEveryoneOut(t *testing.T) {
	f := newFixture(t, auth.Options{})
	a := f.user(t, "a@test.local", model.RoleTeacher, goodPassword)
	b := f.user(t, "b@test.local", model.RoleAccountant, goodPassword)
	ctx := context.Background()
	ra, err := f.svc.Login(ctx, auth.LoginRequest{Email: a.Email, Password: goodPassword, RememberDevice: true})
	require.NoError(t, err)
	rb, err := f.svc.Login(ctx, auth.LoginRequest{Email: b.Email, Password: goodPassword})
	require.NoError(t, err)

	n, err := f.svc.EndAllSessions(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 2, n)

	for _, r := range []*auth.LoginResponse{ra, rb} {
		_, err = f.svc.Refresh(ctx, r.RefreshToken, true)
		require.Equal(t, "UNAUTHORIZED", appCode(err))
		claims, err := f.issuer.ParseAccessToken(r.AccessToken)
		require.NoError(t, err)
		live, err := f.users.GetByID(ctx, claims.UserID)
		require.NoError(t, err)
		require.NotEqual(t, live.TokenVersion, claims.Version, "the old access token must no longer match")
	}
	// Signing in again works.
	_, err = f.svc.Login(ctx, auth.LoginRequest{Email: a.Email, Password: goodPassword})
	require.NoError(t, err)
}
