package util

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMatchTOTPReturnsTheMatchedStep(t *testing.T) {
	secret, err := NewTOTPSecret()
	require.NoError(t, err)
	now := time.Unix(1_800_000_000, 0)
	step := now.Unix() / 30

	for offset := int64(-1); offset <= 1; offset++ {
		code, _ := TOTPCode(secret, now.Add(time.Duration(offset)*30*time.Second))
		got, ok := MatchTOTP(secret, code, now)
		require.True(t, ok, "offset %d is inside the clock-drift window", offset)
		require.Equal(t, step+offset, got)
	}

	old, _ := TOTPCode(secret, now.Add(-2*30*time.Second))
	_, ok := MatchTOTP(secret, old, now)
	require.False(t, ok, "a code two steps old is refused")

	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		_, ok := MatchTOTP(secret, bad, now)
		require.False(t, ok, bad)
	}
	code, _ := TOTPCode(secret, now)
	_, ok = MatchTOTP("not base32!!", code, now)
	require.False(t, ok)
}

func TestNewRecoveryCodesAreWellFormedAndUnique(t *testing.T) {
	codes, err := NewRecoveryCodes(RecoveryCodeCount)
	require.NoError(t, err)
	require.Len(t, codes, RecoveryCodeCount)
	format := regexp.MustCompile(`^[A-Z2-7]{4}-[A-Z2-7]{4}-[A-Z2-7]{4}-[A-Z2-7]{4}$`)
	seen := map[string]bool{}
	for _, c := range codes {
		require.Regexp(t, format, c)
		require.False(t, seen[c], "codes are unique")
		seen[c] = true
		require.Len(t, NormalizeRecoveryCode(c), 16)
	}
	// Two batches never overlap (80 bits of randomness per code).
	more, err := NewRecoveryCodes(RecoveryCodeCount)
	require.NoError(t, err)
	for _, c := range more {
		require.False(t, seen[c])
	}
}

func TestNormalizeRecoveryCode(t *testing.T) {
	want := "ABCDEFGHIJKLMN23"
	for _, in := range []string{"ABCD-EFGH-IJKL-MN23", "abcd-efgh-ijkl-mn23", " abcd efgh ijkl mn23 ", "ABCDEFGHIJKLMN23"} {
		require.Equal(t, want, NormalizeRecoveryCode(in), in)
	}
	for _, bad := range []string{"", "ABCD-EFGH-IJKL", "ABCD-EFGH-IJKL-MN23-X", "ABCD-EFGH-IJKL-MN01", "ABCD_EFGH_IJKL_MN23"} {
		require.Empty(t, NormalizeRecoveryCode(bad), bad)
	}
}
