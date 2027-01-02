package sensitive

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gorm.io/gorm"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/testutil"
)

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

func sp(s string) *string { return &s }
func bp(b bool) *bool     { return &b }

// aadhaar returns a valid Aadhaar number starting with the 11 given digits.
func aadhaar(first11 string) string { return first11 + string(VerhoeffDigit(first11)) }

const testKey = "unit-test-pii-key-0123456789abcdefgh"

// School s1 with students a and b; school s2 with student z.
func setup(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RolePrincipal, "p1")
	testutil.Classes(t, db, "s1", "c1")
	testutil.Classes(t, db, "s2", "c2")
	testutil.Students(t, db, "s1", "c1", "a", "b")
	testutil.Students(t, db, "s2", "c2", "z")
	s, err := NewService(repository.NewSensitiveRepository(db), testKey)
	require.NoError(t, err)
	s.now = func() time.Time { return time.Date(2026, 12, 21, 5, 0, 0, 0, time.UTC) }
	return s, db
}

func TestVerhoeff(t *testing.T) {
	require.True(t, VerhoeffValid("2363"), "textbook example 236 -> 3")
	require.Equal(t, byte('3'), VerhoeffDigit("236"))
	require.False(t, VerhoeffValid("2364"))
	n := aadhaar("23412341234")
	require.True(t, VerhoeffValid(n))
	// Any single-digit typo is caught.
	for i := 0; i < len(n); i++ {
		b := []byte(n)
		b[i] = '0' + (b[i]-'0'+1)%10
		require.False(t, VerhoeffValid(string(b)), "typo at %d", i)
	}
	// Swapping two adjacent different digits is caught.
	b := []byte(n)
	b[2], b[3] = b[3], b[2]
	require.False(t, VerhoeffValid(string(b)))
	require.False(t, VerhoeffValid("12a4"))
}

func TestNormalizeAadhaar(t *testing.T) {
	n := aadhaar("23412341234")
	spaced := n[:4] + " " + n[4:8] + "-" + n[8:]
	got, err := NormalizeAadhaar(spaced)
	require.NoError(t, err)
	require.Equal(t, n, got)
	for name, in := range map[string]string{
		"letters":       "2341 2341 234X",
		"11 digits":     n[:11],
		"13 digits":     n + "1",
		"starts with 1": aadhaar("13412341234"),
		"starts with 0": aadhaar("03412341234"),
		"bad check":     n[:11] + string('0'+(n[11]-'0'+1)%10),
	} {
		_, err := NormalizeAadhaar(in)
		require.Error(t, err, name)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
		require.NotContains(t, err.Error(), n[:8], "%s: error must not echo the number", name)
	}
}

func TestSaveEncryptsEverythingAtRest(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	n := aadhaar("23412341234")
	p, err := s.Save(ctx, "s1", "a", "p1", Update{
		Aadhaar: sp(n), Category: sp("ews"), RTEQuota: bp(true),
		Allergies: sp("  Peanuts  "), EmergencyConditions: sp("Asthma: inhaler in bag"), MedicalNotes: sp("Mild ADHD"),
	})
	require.NoError(t, err)
	require.True(t, p.HasAadhaar)
	require.Equal(t, "XXXX-XXXX-"+n[8:], p.MaskedAadhaar())
	require.Equal(t, "EWS", p.Category)
	require.True(t, p.RTEQuota)
	require.Equal(t, "Peanuts", p.Allergies, "trimmed")
	require.Equal(t, "Asthma: inhaler in bag", p.EmergencyConditions)
	require.Equal(t, "Mild ADHD", p.MedicalNotes)
	require.Equal(t, "p1", p.UpdatedBy)
	require.NotNil(t, p.UpdatedAt)

	// Nothing readable in the table: no plaintext in any column.
	var row map[string]interface{}
	require.NoError(t, db.Table("student_sensitive_profiles").Where("student_user_id = ?", "a").Take(&row).Error)
	for col, v := range row {
		str, _ := v.(string)
		// Long values must not appear anywhere. A short one ("EWS") can
		// turn up by chance inside random base64 ciphertext, so it only
		// must not be a column's whole value.
		for _, plain := range []string{n, "Peanuts", "Asthma: inhaler in bag", "Mild ADHD"} {
			require.NotContains(t, str, plain, "column %s holds plaintext", col)
		}
		require.NotEqual(t, "EWS", str, "column %s holds plaintext", col)
	}
	require.Equal(t, n[8:], row["aadhaar_last4"])
	require.Len(t, row["aadhaar_hash"], 64)

	full, err := s.RevealAadhaar(ctx, "s1", "a")
	require.NoError(t, err)
	require.Equal(t, n, full)

	// Get returns the same, without the full number.
	got, err := s.Get(ctx, "s1", "a")
	require.NoError(t, err)
	require.Equal(t, p.MaskedAadhaar(), got.MaskedAadhaar())
	require.Equal(t, "Mild ADHD", got.MedicalNotes)
}

func TestPartialUpdateKeepsOtherFieldsAndEmptyClears(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	_, err := s.Save(ctx, "s1", "a", "p1", Update{Aadhaar: sp(aadhaar("23412341234")), Category: sp("OBC"), Allergies: sp("Dust")})
	require.NoError(t, err)

	p, err := s.Save(ctx, "s1", "a", "b", Update{MedicalNotes: sp("Wears glasses")})
	require.NoError(t, err)
	require.True(t, p.HasAadhaar, "untouched")
	require.Equal(t, "OBC", p.Category)
	require.Equal(t, "Dust", p.Allergies)
	require.Equal(t, "Wears glasses", p.MedicalNotes)
	require.Equal(t, "b", p.UpdatedBy)

	p, err = s.Save(ctx, "s1", "a", "p1", Update{Aadhaar: sp(""), Allergies: sp(""), Category: sp("")})
	require.NoError(t, err)
	require.False(t, p.HasAadhaar)
	require.Empty(t, p.MaskedAadhaar())
	require.Empty(t, p.Allergies)
	require.Empty(t, p.Category)
	require.Equal(t, "Wears glasses", p.MedicalNotes)
	_, err = s.RevealAadhaar(ctx, "s1", "a")
	require.Equal(t, "NOT_FOUND", code(err))
}

func TestValidation(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	for name, u := range map[string]Update{
		"nothing":               {},
		"bad aadhaar":           {Aadhaar: sp("123456789012")},
		"bad category":          {Category: sp("ROYAL")},
		"RTE without EWS or DG": {Category: sp("GENERAL"), RTEQuota: bp(true)},
		"RTE alone":             {RTEQuota: bp(true)},
		"allergies too long":    {Allergies: sp(strings.Repeat("a", MaxAllergies+1))},
		"emergency too long":    {EmergencyConditions: sp(strings.Repeat("a", MaxEmergencyConditions+1))},
		"notes too long":        {MedicalNotes: sp(strings.Repeat("a", MaxMedicalNotes+1))},
		"control characters":    {MedicalNotes: sp("ok\x00bad")},
	} {
		_, err := s.Save(ctx, "s1", "a", "p1", u)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	// Multi-line notes and DG + RTE are fine.
	_, err := s.Save(ctx, "s1", "a", "p1", Update{MedicalNotes: sp("line 1\nline 2"), Category: sp("DG"), RTEQuota: bp(true)})
	require.NoError(t, err)
	// Changing the category away from EWS/DG while RTE stays on is refused.
	_, err = s.Save(ctx, "s1", "a", "p1", Update{Category: sp("SC")})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	p, err := s.Save(ctx, "s1", "a", "p1", Update{Category: sp("SC"), RTEQuota: bp(false)})
	require.NoError(t, err)
	require.Equal(t, "SC", p.Category)
	require.False(t, p.RTEQuota)
}

func TestDuplicateAadhaarInSchool(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	n := aadhaar("98765432101")
	_, err := s.Save(ctx, "s1", "a", "p1", Update{Aadhaar: sp(n)})
	require.NoError(t, err)
	// Same student again: fine.
	_, err = s.Save(ctx, "s1", "a", "p1", Update{Aadhaar: sp(n)})
	require.NoError(t, err)
	// Another student of the same school: refused without naming the holder.
	_, err = s.Save(ctx, "s1", "b", "p1", Update{Aadhaar: sp(n)})
	require.Equal(t, "CONFLICT", code(err))
	require.NotContains(t, err.Error(), `"a"`)
	// Another school keeps its own records (a child who moved school).
	_, err = s.Save(ctx, "s2", "z", "p1", Update{Aadhaar: sp(n)})
	require.NoError(t, err)
}

func TestWrongKeyOrMovedCiphertextCannotBeRead(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	_, err := s.Save(ctx, "s1", "a", "p1", Update{MedicalNotes: sp("Diabetic")})
	require.NoError(t, err)

	other, err := NewService(repository.NewSensitiveRepository(db), "a-different-key-0123456789abcdefgh")
	require.NoError(t, err)
	_, err = other.Get(ctx, "s1", "a")
	require.Error(t, err, "another key must not decrypt")

	// Copying a's ciphertext onto b's row does not reveal it as b's.
	var enc string
	require.NoError(t, db.Table("student_sensitive_profiles").Where("student_user_id = ?", "a").Select("medical_notes_enc").Row().Scan(&enc))
	_, err = s.Save(ctx, "s1", "b", "p1", Update{Allergies: sp("None")})
	require.NoError(t, err)
	require.NoError(t, db.Table("student_sensitive_profiles").Where("student_user_id = ?", "b").Update("medical_notes_enc", enc).Error)
	_, err = s.Get(ctx, "s1", "b")
	require.Error(t, err)
}

func TestSchoolIsolationAndEmptyProfile(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	_, err := s.Save(ctx, "s1", "a", "p1", Update{Allergies: sp("Peanuts")})
	require.NoError(t, err)
	// Read through another school: nothing.
	p, err := s.Get(ctx, "s2", "a")
	require.NoError(t, err)
	require.Empty(t, p.Allergies)
	_, err = s.RevealAadhaar(ctx, "s2", "a")
	require.Equal(t, "NOT_FOUND", code(err))
	// A student never recorded: empty profile, no error.
	p, err = s.Get(ctx, "s1", "b")
	require.NoError(t, err)
	require.Equal(t, Profile{StudentID: "b"}, p)
}

func TestNewServiceNeedsKey(t *testing.T) {
	_, err := NewService(nil, "")
	require.Error(t, err)
	_, err = NewService(nil, "short")
	require.Error(t, err)
}
