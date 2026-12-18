package util

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP mandates HMAC-SHA1 for authenticator-app compatibility.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP parameters (RFC 6238 defaults understood by Google Authenticator,
// Microsoft Authenticator, Authy, etc.).
const (
	totpDigits = 6
	totpPeriod = 30 // seconds
	// totpSkew accepts one step either side to tolerate phone clock drift.
	totpSkew = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret returns a random 160-bit base32 secret.
func NewTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("util.NewTOTPSecret: %w", err)
	}
	return b32.EncodeToString(b), nil
}

// TOTPProvisioningURI builds the otpauth:// URI rendered as a QR code by the
// frontend so the user can scan it with an authenticator app.
func TOTPProvisioningURI(secret, accountEmail, issuer string) string {
	label := url.PathEscape(issuer + ":" + accountEmail)
	v := url.Values{}
	v.Set("secret", secret)
	v.Set("issuer", issuer)
	v.Set("algorithm", "SHA1")
	v.Set("digits", fmt.Sprint(totpDigits))
	v.Set("period", fmt.Sprint(totpPeriod))
	return "otpauth://totp/" + label + "?" + v.Encode()
}

// TOTPCode computes the code for a secret at a given time.
func TOTPCode(secret string, t time.Time) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", fmt.Errorf("util.TOTPCode: bad secret: %w", err)
	}
	return hotp(key, uint64(t.Unix()/totpPeriod)), nil
}

// VerifyTOTP checks a user-supplied code against the secret, allowing
// +/- totpSkew time steps. Comparison is constant time. It does not stop a
// code from being used twice: callers that sign someone in use MatchTOTP and
// record the returned step.
func VerifyTOTP(secret, code string, now time.Time) bool {
	_, ok := MatchTOTP(secret, code, now)
	return ok
}

// MatchTOTP checks a code like VerifyTOTP and also returns the time step it
// matched. Storing that step and refusing any step at or below it blocks a
// code (or an older one) from being replayed within its validity window.
func MatchTOTP(secret, code string, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != totpDigits {
		return 0, false
	}
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return 0, false
	}
	counter := now.Unix() / totpPeriod
	var matched int64
	ok := 0
	for i := -totpSkew; i <= totpSkew; i++ {
		step := counter + int64(i)
		eq := subtle.ConstantTimeCompare([]byte(hotp(key, uint64(step))), []byte(code))
		if eq == 1 {
			matched = step
		}
		ok |= eq
	}
	return matched, ok == 1
}

// Recovery codes: 16 characters from the base32 alphabet (80 bits of
// entropy), shown as XXXX-XXXX-XXXX-XXXX. Because they are long and random,
// a SHA-256 hash (HashToken) is enough to store them.
const (
	RecoveryCodeCount = 10
	recoveryCodeLen   = 16
	recoveryAlphabet  = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
)

// NewRecoveryCodes returns n fresh, formatted recovery codes.
func NewRecoveryCodes(n int) ([]string, error) {
	codes := make([]string, 0, n)
	buf := make([]byte, recoveryCodeLen)
	for len(codes) < n {
		if _, err := rand.Read(buf); err != nil {
			return nil, fmt.Errorf("util.NewRecoveryCodes: %w", err)
		}
		var sb strings.Builder
		for i, b := range buf {
			if i > 0 && i%4 == 0 {
				sb.WriteByte('-')
			}
			sb.WriteByte(recoveryAlphabet[b&31]) // 256 is a multiple of 32: no bias
		}
		codes = append(codes, sb.String())
	}
	return codes, nil
}

// NormalizeRecoveryCode uppercases a typed recovery code and drops spaces
// and hyphens. It returns "" if the result is not a well-formed code.
func NormalizeRecoveryCode(code string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(code) {
		switch {
		case r == '-' || r == ' ':
			continue
		case strings.ContainsRune(recoveryAlphabet, r):
			sb.WriteRune(r)
		default:
			return ""
		}
	}
	if sb.Len() != recoveryCodeLen {
		return ""
	}
	return sb.String()
}

func hotp(key []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, bin%1_000_000)
}
