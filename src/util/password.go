package util

import (
	"strings"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

// PasswordMinLength is the minimum accepted password length.
const PasswordMinLength = 10

// passwordMaxLength guards bcrypt, which silently truncates at 72 bytes.
const passwordMaxLength = 72

// UnusablePasswordHash marks accounts that have been invited but have not
// yet chosen a password. bcrypt comparison against it always fails.
const UnusablePasswordHash = "!unset"

// commonPasswords is a tiny deny-list of the most abused passwords; the
// complexity rules below already exclude most others.
var commonPasswords = map[string]bool{
	"password@123": true, "admin@12345": true, "welcome@123": true,
	"qwerty@1234": true, "school@1234": true, "india@12345": true,
}

// ValidatePasswordPolicy returns a human-readable reason if the password does
// not meet policy, or "" if it is acceptable. Policy: 10-72 characters with
// at least one upper-case letter, lower-case letter, digit and symbol, not a
// well-known password and not containing the user's email local-part.
func ValidatePasswordPolicy(password, email string) string {
	if len(password) < PasswordMinLength {
		return "password must be at least 10 characters"
	}
	if len(password) > passwordMaxLength {
		return "password must be at most 72 characters"
	}
	var upper, lower, digit, symbol bool
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case unicode.IsDigit(r):
			digit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			symbol = true
		}
	}
	if !upper || !lower || !digit || !symbol {
		return "password must contain upper-case, lower-case, digit and symbol characters"
	}
	if commonPasswords[strings.ToLower(password)] {
		return "password is too common"
	}
	if local, _, ok := strings.Cut(strings.ToLower(email), "@"); ok && len(local) >= 4 &&
		strings.Contains(strings.ToLower(password), local) {
		return "password must not contain your email name"
	}
	return ""
}

// passwordCost is the bcrypt cost of new hashes.
var passwordCost = bcrypt.DefaultCost

// UseFastPasswordHashingForTests lowers the bcrypt cost of new hashes to
// the minimum so test suites that create many users run quickly. Only
// _test.go files may call it (rulecheck SEC-11); production always uses
// bcrypt.DefaultCost.
func UseFastPasswordHashingForTests() { passwordCost = bcrypt.MinCost }

// HashPassword hashes a plaintext password using bcrypt.
func HashPassword(plain string) (string, error) {
	hashed, err := bcrypt.GenerateFromPassword([]byte(plain), passwordCost)
	if err != nil {
		return "", err
	}
	return string(hashed), nil
}

// ComparePassword returns true if the plaintext password matches the bcrypt hash.
func ComparePassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// dummyHash is compared against when a login email does not exist so the
// response time does not reveal whether an account exists.
var dummyHash, _ = HashPassword("timing-equaliser-Pa55!")

// BurnPasswordCompare performs a bcrypt comparison whose result is ignored.
func BurnPasswordCompare(plain string) {
	_ = ComparePassword(dummyHash, plain)
}
