package util

import (
	"encoding/base32"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// RFC 6238 Appendix B test vector (SHA1 seed "12345678901234567890").
func TestTOTPMatchesRFC6238Vectors(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	cases := map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"}
	for ts, want := range cases {
		got, err := TOTPCode(secret, time.Unix(ts, 0))
		require.NoError(t, err)
		require.Equal(t, want, got, "t=%d", ts)
	}
}

func TestVerifyTOTPWindowAndRejects(t *testing.T) {
	secret, err := NewTOTPSecret()
	require.NoError(t, err)
	now := time.Now()
	code, _ := TOTPCode(secret, now)
	require.True(t, VerifyTOTP(secret, code, now))
	require.True(t, VerifyTOTP(secret, code, now.Add(30*time.Second)), "one step of clock skew is tolerated")
	require.False(t, VerifyTOTP(secret, code, now.Add(5*time.Minute)), "old codes expire")
	require.False(t, VerifyTOTP(secret, "12345", now), "wrong length")
	require.False(t, VerifyTOTP("not base32!!", code, now))
	require.Contains(t, TOTPProvisioningURI(secret, "a@b.in", "Vidhya"), "otpauth://totp/")
}

func TestSecretBoxRoundTripAndTamper(t *testing.T) {
	box, err := NewSecretBox("a-very-long-test-key-0123456789abcdef")
	require.NoError(t, err)
	sealed, err := box.Seal("JBSWY3DPEHPK3PXP")
	require.NoError(t, err)
	require.NotContains(t, sealed, "JBSWY3DPEHPK3PXP")
	plain, err := box.Open(sealed)
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", plain)

	other, _ := NewSecretBox("a-different-key-0123456789abcdefghij")
	_, err = other.Open(sealed)
	require.Error(t, err, "wrong key must not decrypt")
	_, err = box.Open(sealed[:len(sealed)-4] + "AAAA")
	require.Error(t, err, "tampered ciphertext must not decrypt")
	_, err = NewSecretBox("")
	require.Error(t, err)
}

func TestSecretBoxContextBinding(t *testing.T) {
	box, err := NewSecretBox("a-very-long-test-key-0123456789abcdef")
	require.NoError(t, err)
	sealed, err := box.SealFor("234123412346", "aadhaar:s1")
	require.NoError(t, err)
	require.NotContains(t, sealed, "234123412346")
	plain, err := box.OpenFor(sealed, "aadhaar:s1")
	require.NoError(t, err)
	require.Equal(t, "234123412346", plain)
	_, err = box.OpenFor(sealed, "aadhaar:s2")
	require.Error(t, err, "a value copied to another student must not open")
	_, err = box.Open(sealed)
	require.Error(t, err, "context-bound value must not open without its context")
	_, err = box.OpenFor("not base64!", "aadhaar:s1")
	require.Error(t, err)
	_, err = box.OpenFor("AAAA", "aadhaar:s1")
	require.Error(t, err, "too short")
}

func TestPasswordPolicy(t *testing.T) {
	require.Empty(t, ValidatePasswordPolicy("Gr8!Teacher", "riya@school.in"))
	require.NotEmpty(t, ValidatePasswordPolicy("Short1!", "x@y.in"), "too short")
	require.NotEmpty(t, ValidatePasswordPolicy("alllowercase1!", "x@y.in"), "no upper")
	require.NotEmpty(t, ValidatePasswordPolicy("NoDigitsHere!", "x@y.in"), "no digit")
	require.NotEmpty(t, ValidatePasswordPolicy("NoSymbols123", "x@y.in"), "no symbol")
	require.NotEmpty(t, ValidatePasswordPolicy("Password@123", "x@y.in"), "common")
	require.NotEmpty(t, ValidatePasswordPolicy("Sharma@2026!", "sharma@school.in"), "contains email name")
	require.NotEmpty(t, ValidatePasswordPolicy(strings.Repeat("Aa1!", 20), "x@y.in"), "bcrypt 72 byte cap")
	require.False(t, ComparePassword(UnusablePasswordHash, ""), "invited accounts cannot log in")
}

func TestJWTRejectsTamperingAndMisuse(t *testing.T) {
	iss := NewJWTIssuer("test-secret-0123456789-0123456789", "vidhya", time.Hour)
	sub := TokenSubject{UserID: "u1", SchoolID: "s1", Email: "a@b.in", Role: model.RoleTeacher, Version: 3}

	tok, _, err := iss.GenerateAccessToken(sub)
	require.NoError(t, err)
	claims, err := iss.ParseAccessToken(tok)
	require.NoError(t, err)
	require.Equal(t, 3, claims.Version)
	require.Equal(t, model.RoleTeacher, claims.Role)

	// MFA challenge tokens are not access tokens and vice versa.
	ch, _, _ := iss.GenerateMFAChallengeToken(sub)
	_, err = iss.ParseAccessToken(ch)
	require.Error(t, err)
	_, err = iss.ParseMFAChallengeToken(tok)
	require.Error(t, err)

	// Wrong secret / wrong issuer.
	_, err = NewJWTIssuer("another-secret-0123456789-012345678", "vidhya", time.Hour).ParseAccessToken(tok)
	require.Error(t, err)
	_, err = NewJWTIssuer("test-secret-0123456789-0123456789", "other", time.Hour).ParseAccessToken(tok)
	require.Error(t, err)

	// alg=none must be rejected.
	none := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	noneStr, _ := none.SignedString(jwt.UnsafeAllowNoneSignatureType)
	_, err = iss.ParseAccessToken(noneStr)
	require.Error(t, err)

	// Expired.
	expired := NewJWTIssuer("test-secret-0123456789-0123456789", "vidhya", -time.Hour)
	old, _, _ := expired.GenerateAccessToken(sub)
	_, err = iss.ParseAccessToken(old)
	require.Error(t, err)

	// Forged role in payload (signature breaks).
	parts := strings.Split(tok, ".")
	require.Len(t, parts, 3)
	_, err = iss.ParseAccessToken(parts[0] + "." + parts[1] + "x." + parts[2])
	require.Error(t, err)
}

func TestPhoneAndEmailValidation(t *testing.T) {
	require.True(t, IsValidPhone("+91 98765 43210"))
	require.False(t, IsValidPhone("12ab"))
	require.Equal(t, "+919876543210", NormalizePhone("+91 98765-43210"))
	require.True(t, IsValidEmail("a@b.in"))
	require.False(t, IsValidEmail("nope"))
}

func TestProductionPasswordCost(t *testing.T) {
	h, err := HashPassword("Correct-Horse-9!")
	require.NoError(t, err)
	cost, err := bcrypt.Cost([]byte(h))
	require.NoError(t, err)
	require.Equal(t, bcrypt.DefaultCost, cost, "only test binaries lower the cost")
	require.True(t, ComparePassword(h, "Correct-Horse-9!"))
}
