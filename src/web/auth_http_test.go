package web

import (
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/util"
)

func (e *testEnv) login(email, password string) resp {
	return e.req("POST", "/v1/auth/login", "", map[string]interface{}{"email": email, "password": password, "rememberDevice": true})
}

var tokenInLink = regexp.MustCompile(`token=([A-Za-z0-9_\-\.%]+)`)

// lastLinkTokenFor returns the token embedded in the newest queued email to recipient.
func (e *testEnv) lastLinkTokenFor(recipient string) string {
	e.t.Helper()
	var rows []model.NotificationOutbox
	require.NoError(e.t, e.a.DB.Where("recipient = ?", recipient).Order("created_at DESC").Find(&rows).Error)
	for _, ob := range rows {
		if m := tokenInLink.FindStringSubmatch(ob.Body); len(m) == 2 {
			return m[1]
		}
	}
	e.t.Fatalf("no email with a token link for %s", recipient)
	return ""
}

func TestHTTPLoginAndSession(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("AUTH")

	r := e.login("s1@auth.test", testPass)
	require.Equal(t, 200, r.Code, r.Body.String())
	var lr struct {
		AccessToken, RefreshToken string
		User                      struct{ ID, Role string }
	}
	r.json(&lr)
	require.NotEmpty(t, lr.AccessToken)
	require.Equal(t, w.Student1, lr.User.ID)
	require.NotContains(t, r.Body.String(), "password")
	e.must(200, "GET", "/v1/auth/me", lr.AccessToken, nil)

	t.Run("wrong password and unknown user look identical", func(t *testing.T) {
		a := e.login("s1@auth.test", "Wrong#Pass2026")
		b := e.login("nobody@auth.test", "Wrong#Pass2026")
		require.Equal(t, 401, a.Code)
		require.Equal(t, a.Code, b.Code)
		require.Equal(t, a.errCode(), b.errCode())
		// Identical apart from each request's own correlation ID.
		require.Equal(t, a.m()["error"], b.m()["error"])
		require.NotEqual(t, a.m()["requestId"], b.m()["requestId"])
	})

	t.Run("refresh rotates and old refresh token is dead", func(t *testing.T) {
		r := e.must(200, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": lr.RefreshToken})
		var nr struct{ AccessToken, RefreshToken string }
		r.json(&nr)
		require.NotEqual(t, lr.RefreshToken, nr.RefreshToken)
		require.Equal(t, 401, e.req("POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": lr.RefreshToken}).Code)
		lr.AccessToken, lr.RefreshToken = nr.AccessToken, nr.RefreshToken
	})

	t.Run("garbage, tampered and MFA-challenge tokens are rejected", func(t *testing.T) {
		require.Equal(t, 401, e.req("GET", "/v1/auth/me", "not-a-jwt", nil).Code)
		require.Equal(t, 401, e.req("GET", "/v1/auth/me", lr.AccessToken+"x", nil).Code)
		mfaTok, _, err := e.a.JWTIssuer.GenerateMFAChallengeToken(util.TokenSubject{UserID: w.Student1, SchoolID: w.SchoolID, Role: model.RoleStudent})
		require.NoError(t, err)
		require.Equal(t, 401, e.req("GET", "/v1/auth/me", mfaTok, nil).Code)
	})

	t.Run("deactivation revokes live tokens immediately", func(t *testing.T) {
		e.must(200, "GET", "/v1/auth/me", lr.AccessToken, nil)
		e.must(204, "POST", "/v1/schools/"+w.SchoolID+"/users/"+w.Student1+"/deactivate", w.PrincipalTok, nil)
		require.Equal(t, 401, e.req("GET", "/v1/auth/me", lr.AccessToken, nil).Code)
		require.Equal(t, 401, e.req("POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": lr.RefreshToken}).Code)
		require.Equal(t, 403, e.login("s1@auth.test", testPass).Code)
		e.must(204, "POST", "/v1/schools/"+w.SchoolID+"/users/"+w.Student1+"/activate", w.PrincipalTok, nil)
		e.must(200, "POST", "/v1/auth/login", "", map[string]string{"email": "s1@auth.test", "password": testPass})
	})

	t.Run("logout revokes access and refresh tokens", func(t *testing.T) {
		r := e.login("s2@auth.test", testPass)
		require.Equal(t, 200, r.Code)
		var s struct{ AccessToken, RefreshToken string }
		r.json(&s)
		require.Contains(t, []int{200, 204}, e.req("POST", "/v1/auth/logout", s.AccessToken, nil).Code)
		require.Equal(t, 401, e.req("GET", "/v1/auth/me", s.AccessToken, nil).Code)
		require.Equal(t, 401, e.req("POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": s.RefreshToken}).Code)
	})

	t.Run("role change is reflected immediately (stale role claim rejected)", func(t *testing.T) {
		tok := e.tokenFor(w.Teacher2)
		require.NoError(t, e.a.DB.Model(&model.User{}).Where("id = ?", w.Teacher2).Update("role", model.RoleStudent).Error)
		require.Equal(t, 401, e.req("GET", "/v1/auth/me", tok, nil).Code)
		require.NoError(t, e.a.DB.Model(&model.User{}).Where("id = ?", w.Teacher2).Update("role", model.RoleTeacher).Error)
	})
}

func TestHTTPLockoutAndUnlock(t *testing.T) {
	e := newTestEnv(t, map[string]string{"AUTH_MAX_FAILED_LOGINS": "3"})
	w := e.seedSchool("LOCK")
	for i := 0; i < 3; i++ {
		require.Equal(t, 401, e.login("t1@lock.test", "Wrong#Pass2026").Code)
	}
	// Correct password is refused while locked, with the same generic error.
	require.Equal(t, 401, e.login("t1@lock.test", testPass).Code)
	// An email-verified password reset clears the lock (proves mailbox ownership).
	tok := e.lastLinkTokenFor("t1@lock.test")
	e.must(200, "POST", "/v1/auth/password-reset/confirm", "", map[string]string{"token": tok, "newPassword": "Fresh#Pass2026"})
	require.Equal(t, 200, e.login("t1@lock.test", "Fresh#Pass2026").Code)
	require.Positive(t, e.count(&model.NotificationOutbox{}, "recipient = ? AND body LIKE ?", "t1@lock.test", "%locked%"))

	// Lock again; the principal unlocks it.
	for i := 0; i < 3; i++ {
		require.Equal(t, 401, e.login("t1@lock.test", "Wrong#Pass2026").Code)
	}
	require.Equal(t, 401, e.login("t1@lock.test", "Fresh#Pass2026").Code, "locked")
	require.Equal(t, 403, e.req("POST", "/v1/schools/"+w.SchoolID+"/users/"+w.Teacher1+"/unlock", w.Teacher2Tok, nil).Code)
	e.must(204, "POST", "/v1/schools/"+w.SchoolID+"/users/"+w.Teacher1+"/unlock", w.PrincipalTok, nil)
	require.Equal(t, 200, e.login("t1@lock.test", "Fresh#Pass2026").Code)
}

func TestHTTPInviteAndPasswordReset(t *testing.T) {
	e := newTestEnv(t, nil)
	e.seedSchool("INV")

	// Onboarded principal has no usable password until the invite is accepted.
	require.Equal(t, 401, e.login("principal@inv.test", "!unset").Code)
	invite := e.lastLinkTokenFor("principal@inv.test")
	r := e.req("POST", "/v1/auth/password-reset/confirm", "", map[string]string{"token": invite, "newPassword": "weak"})
	require.Equal(t, 400, r.Code, "weak passwords are refused: %s", r.Body.String())
	e.must(200, "POST", "/v1/auth/password-reset/confirm", "", map[string]string{"token": invite, "newPassword": "Strong#Pass2026"})
	require.Equal(t, 401, e.req("POST", "/v1/auth/password-reset/confirm", "", map[string]string{"token": invite, "newPassword": "Other#Pass2026"}).Code,
		"tokens are single use")
	e.must(200, "POST", "/v1/auth/login", "", map[string]string{"email": "principal@inv.test", "password": "Strong#Pass2026"})

	// Reset request never reveals whether an account exists.
	a := e.req("POST", "/v1/auth/password-reset/request", "", map[string]string{"email": "principal@inv.test"})
	b := e.req("POST", "/v1/auth/password-reset/request", "", map[string]string{"email": "ghost@inv.test"})
	require.Equal(t, a.Code, b.Code)
	require.Equal(t, a.Body.String(), b.Body.String())
	require.Zero(t, e.count(&model.NotificationOutbox{}, "recipient = ?", "ghost@inv.test"))
}

func TestHTTPTwoFactorSignIn(t *testing.T) {
	e := newTestEnv(t, map[string]string{"APP_MFA_REQUIRED_ROLES": "ADMIN,PRINCIPAL"})
	w := e.seedSchool("MFA")
	e.must(200, "POST", "/v1/auth/password-reset/confirm", "", map[string]string{
		"token": e.lastLinkTokenFor("principal@mfa.test"), "newPassword": "Strong#Pass2026"})

	// 1. Mandatory MFA: first login gives a restricted enrolment-only token.
	r := e.must(200, "POST", "/v1/auth/login", "", map[string]string{"email": "principal@mfa.test", "password": "Strong#Pass2026"})
	var lr struct {
		AccessToken      string
		MFASetupRequired bool `json:"mfaSetupRequired"`
	}
	r.json(&lr)
	require.True(t, lr.MFASetupRequired)
	require.Equal(t, 403, e.req("GET", "/v1/schools/"+w.SchoolID+"/students", lr.AccessToken, nil).Code)

	// 2. Enrol.
	var setup struct{ Secret, ProvisioningURI string }
	e.must(200, "POST", "/v1/auth/mfa/setup", lr.AccessToken, nil).json(&setup)
	require.Contains(t, setup.ProvisioningURI, "otpauth://totp/")
	require.Equal(t, 400, e.req("POST", "/v1/auth/mfa/enable", lr.AccessToken, map[string]string{"code": "000000"}).Code)
	code, err := util.TOTPCode(setup.Secret, time.Now())
	require.NoError(t, err)
	var full struct{ AccessToken string }
	e.must(200, "POST", "/v1/auth/mfa/enable", lr.AccessToken, map[string]string{"code": code}).json(&full)
	e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/students", full.AccessToken, nil)
	require.Equal(t, 401, e.req("GET", "/v1/auth/me", lr.AccessToken, nil).Code, "enrolment token is revoked")
	require.Positive(t, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "principal@mfa.test", "%wo-factor%"))

	// 3. Next login requires the second factor.
	r = e.must(200, "POST", "/v1/auth/login", "", map[string]string{"email": "principal@mfa.test", "password": "Strong#Pass2026"})
	var ch struct {
		AccessToken string
		MFARequired bool `json:"mfaRequired"`
		MFAToken    string
	}
	r.json(&ch)
	require.True(t, ch.MFARequired)
	require.Empty(t, ch.AccessToken, "no access token before the second factor")
	require.Equal(t, 401, e.req("GET", "/v1/auth/me", ch.MFAToken, nil).Code, "challenge token is not an access token")
	require.Equal(t, 401, e.req("POST", "/v1/auth/mfa/verify", "", map[string]string{"mfaToken": ch.MFAToken, "code": "123456"}).Code)
	// The code used to enable is spent: a code from the next 30-second step
	// (accepted for clock drift) is needed.
	require.Equal(t, 401, e.req("POST", "/v1/auth/mfa/verify", "", map[string]string{"mfaToken": ch.MFAToken, "code": code}).Code,
		"a code cannot be used twice")
	code, _ = util.TOTPCode(setup.Secret, time.Now().Add(30*time.Second))
	e.must(200, "POST", "/v1/auth/mfa/verify", "", map[string]string{"mfaToken": ch.MFAToken, "code": code})

	// 4. A principal cannot switch MFA off because the role requires it; admin can reset it.
	require.Equal(t, http.StatusForbidden, e.req("POST", "/v1/auth/mfa/disable", full.AccessToken,
		map[string]string{"password": "Strong#Pass2026", "code": code}).Code)
	e.must(204, "POST", "/v1/schools/"+w.SchoolID+"/users/"+w.Principal+"/mfa/reset", e.admin, nil)
	require.Equal(t, 401, e.req("GET", "/v1/auth/me", full.AccessToken, nil).Code, "MFA reset revokes sessions")
}

// Two-factor sign-in is mandatory for ADMIN, PRINCIPAL and TEACHER by
// default (no APP_MFA_REQUIRED_ROLES set); students and parents may opt in.
func TestMFAMandatoryForStaffByDefault(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("DEF")
	e.must(200, "POST", "/v1/auth/password-reset/confirm", "", map[string]string{
		"token": e.lastLinkTokenFor("t1@def.test"), "newPassword": "Strong#Pass2026"})

	for email, pass := range map[string]string{adminEmail: testPass, "t1@def.test": "Strong#Pass2026"} {
		r := e.login(email, pass)
		require.Equal(t, 200, r.Code, r.Body.String())
		var lr struct {
			AccessToken      string
			RefreshToken     string
			MFASetupRequired bool `json:"mfaSetupRequired"`
		}
		r.json(&lr)
		require.True(t, lr.MFASetupRequired, "%s must enrol in two-factor sign-in", email)
		require.Empty(t, lr.RefreshToken, "no long-lived session before enrolment")
		require.Equal(t, 403, e.req("GET", "/v1/schools/"+w.SchoolID+"/classes", lr.AccessToken, nil).Code,
			"%s cannot use the app before enrolling", email)
		e.must(200, "POST", "/v1/auth/mfa/setup", lr.AccessToken, nil)
	}

	// Students and parents are not forced (they can still opt in).
	for _, email := range []string{"s1@def.test", "p1@def.test"} {
		r := e.login(email, testPass)
		require.Equal(t, 200, r.Code)
		require.NotEqual(t, true, r.m()["mfaSetupRequired"], email)
	}
}

// Recovery codes over HTTP: shown once at enrolment, each signs in once,
// can be regenerated with password + code, and the endpoint shares the
// strict auth rate limit.
func TestHTTPRecoveryCodes(t *testing.T) {
	e := newTestEnv(t, map[string]string{"APP_MFA_REQUIRED_ROLES": "ADMIN,PRINCIPAL"})
	w := e.seedSchool("REC")
	const pass = "Strong#Pass2026"
	e.must(200, "POST", "/v1/auth/password-reset/confirm", "", map[string]string{
		"token": e.lastLinkTokenFor("principal@rec.test"), "newPassword": pass})

	var lr struct{ AccessToken string }
	e.must(200, "POST", "/v1/auth/login", "", map[string]string{"email": "principal@rec.test", "password": pass}).json(&lr)
	// Before 2FA is on there is nothing to regenerate.
	require.Equal(t, 400, e.req("POST", "/v1/auth/mfa/recovery-codes", lr.AccessToken,
		map[string]string{"password": pass, "code": "123456"}).Code)

	var setup struct{ Secret string }
	e.must(200, "POST", "/v1/auth/mfa/setup", lr.AccessToken, nil).json(&setup)
	code, _ := util.TOTPCode(setup.Secret, time.Now())
	var enabled struct {
		AccessToken   string
		RecoveryCodes []string `json:"recoveryCodes"`
	}
	e.must(200, "POST", "/v1/auth/mfa/enable", lr.AccessToken, map[string]string{"code": code}).json(&enabled)
	require.Len(t, enabled.RecoveryCodes, util.RecoveryCodeCount)

	var st struct {
		RecoveryCodesRemaining int `json:"recoveryCodesRemaining"`
	}
	e.must(200, "GET", "/v1/auth/mfa/status", enabled.AccessToken, nil).json(&st)
	require.Equal(t, util.RecoveryCodeCount, st.RecoveryCodesRemaining)

	challenge := func() string {
		var ch struct{ MFAToken string }
		e.must(200, "POST", "/v1/auth/login", "", map[string]string{"email": "principal@rec.test", "password": pass}).json(&ch)
		return ch.MFAToken
	}

	// Sign in with a recovery code instead of the phone.
	var signed struct {
		AccessToken            string
		RecoveryCodesRemaining *int `json:"recoveryCodesRemaining"`
	}
	e.must(200, "POST", "/v1/auth/mfa/verify", "", map[string]string{
		"mfaToken": challenge(), "recoveryCode": enabled.RecoveryCodes[0]}).json(&signed)
	require.NotNil(t, signed.RecoveryCodesRemaining)
	require.Equal(t, util.RecoveryCodeCount-1, *signed.RecoveryCodesRemaining)
	e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/students", signed.AccessToken, nil)
	require.Positive(t, e.count(&model.NotificationOutbox{}, "recipient = ? AND subject LIKE ?", "principal@rec.test", "%recovery code was used%"))

	// The same code is refused the second time.
	require.Equal(t, 401, e.req("POST", "/v1/auth/mfa/verify", "", map[string]string{
		"mfaToken": challenge(), "recoveryCode": enabled.RecoveryCodes[0]}).Code)
	// Code and recovery code together are rejected.
	require.Equal(t, 400, e.req("POST", "/v1/auth/mfa/verify", "", map[string]string{
		"mfaToken": challenge(), "code": "123456", "recoveryCode": enabled.RecoveryCodes[1]}).Code)

	// Regenerate: wrong password and missing auth fail, then it works.
	next, _ := util.TOTPCode(setup.Secret, time.Now().Add(30*time.Second))
	require.Equal(t, 401, e.req("POST", "/v1/auth/mfa/recovery-codes", signed.AccessToken,
		map[string]string{"password": "Wrong#Pass2026", "code": next}).Code)
	require.Equal(t, 401, e.req("POST", "/v1/auth/mfa/recovery-codes", "",
		map[string]string{"password": pass, "code": next}).Code)
	var regen struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}
	e.must(200, "POST", "/v1/auth/mfa/recovery-codes", signed.AccessToken,
		map[string]string{"password": pass, "code": next}).json(&regen)
	require.Len(t, regen.RecoveryCodes, util.RecoveryCodeCount)
	require.Equal(t, 401, e.req("POST", "/v1/auth/mfa/verify", "", map[string]string{
		"mfaToken": challenge(), "recoveryCode": enabled.RecoveryCodes[2]}).Code, "old codes stop working")
	e.must(200, "POST", "/v1/auth/mfa/verify", "", map[string]string{
		"mfaToken": challenge(), "recoveryCode": regen.RecoveryCodes[0]})
}

func TestRecoveryCodeEndpointIsRateLimited(t *testing.T) {
	e := newTestEnv(t, map[string]string{"AUTH_RATE_LIMIT_PER_MINUTE": "3", "APP_MFA_REQUIRED_ROLES": "none"})
	got429 := false
	for i := 0; i < 6; i++ {
		if e.req("POST", "/v1/auth/mfa/recovery-codes", e.admin, map[string]string{"password": "x", "code": "123456"}).Code == 429 {
			got429 = true
		}
	}
	require.True(t, got429, "password + code guessing is limited like login")
}

// A refused refresh signs the person out, so refreshes must not share the
// small sign-in limit: a school behind one Wi-Fi address refreshes often.
// Refresh still has a limit of its own (ten times the sign-in one).
func TestRefreshHasItsOwnWiderRateLimit(t *testing.T) {
	e := newTestEnv(t, map[string]string{"AUTH_RATE_LIMIT_PER_MINUTE": "3", "APP_MFA_REQUIRED_ROLES": "none"})
	for i := 0; i < 5; i++ { // more than the sign-in limit
		require.NotEqual(t, 429, e.req("POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": "not-a-token"}).Code)
	}
	login429 := false
	for i := 0; i < 5; i++ {
		if e.req("POST", "/v1/auth/login", "", map[string]string{"email": "nobody@x.test", "password": "wrong"}).Code == 429 {
			login429 = true
		}
	}
	require.True(t, login429, "sign-in keeps its strict limit")
	capped := false
	for i := 0; i < 40; i++ {
		if e.req("POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": "not-a-token"}).Code == 429 {
			capped = true
		}
	}
	require.True(t, capped, "refresh is still limited")
}
