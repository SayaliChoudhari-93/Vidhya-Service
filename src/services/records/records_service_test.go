package records

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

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

func ids(rows []repository.StaffVerification) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.UserID)
	}
	return out
}

func TestPoliceVerificationAndRegister(t *testing.T) {
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleTeacher, "t1", "t2")
	testutil.Users(t, db, "s1", model.RoleAccountant, "acc")
	testutil.Users(t, db, "s1", model.RoleParent, "par")
	testutil.Users(t, db, "s2", model.RoleTeacher, "x1")
	testutil.Classes(t, db, "s1", "c1")
	testutil.Students(t, db, "s1", "c1", "a", "b")
	testutil.Students(t, db, "s2", "", "z")
	s := NewService(repository.NewRecordsRepository(db))
	s.SetClock(func() time.Time { return time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC) })
	ctx := context.Background()

	rows, err := s.UnverifiedStaff(ctx, "s1", 0)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"t1", "t2", "acc"}, ids(rows))

	for name, req := range map[string]PoliceVerificationRequest{
		"bad date": {VerifiedOn: "22/12/2026", Reference: "PS 1"},
		"future":   {VerifiedOn: "2027-01-01", Reference: "PS 1"},
		"no ref":   {VerifiedOn: "2026-01-01"},
	} {
		require.Equal(t, "INVALID_PAYLOAD", code(s.SetPoliceVerification(ctx, "s1", "t1", req)), name)
	}
	require.Equal(t, "INVALID_PAYLOAD", code(s.SetPoliceVerification(ctx, "s1", "par", PoliceVerificationRequest{VerifiedOn: "2026-01-01", Reference: "PS 1"})), "not staff")
	require.Equal(t, "INVALID_PAYLOAD", code(s.SetPoliceVerification(ctx, "s1", "x1", PoliceVerificationRequest{VerifiedOn: "2026-01-01", Reference: "PS 1"})), "another school")
	require.NoError(t, s.SetPoliceVerification(ctx, "s1", "t1", PoliceVerificationRequest{VerifiedOn: "2026-01-01", Reference: "PS Dwarka 1"}))
	require.NoError(t, s.SetPoliceVerification(ctx, "s1", "t2", PoliceVerificationRequest{VerifiedOn: "2022-06-01", Reference: "PS Dwarka 2"}))

	rows, _ = s.UnverifiedStaff(ctx, "s1", 0)
	require.ElementsMatch(t, []string{"acc"}, ids(rows))
	rows, _ = s.UnverifiedStaff(ctx, "s1", 3)
	require.ElementsMatch(t, []string{"acc", "t2"}, ids(rows), "verified more than 3 years ago")
	_, err = s.UnverifiedStaff(ctx, "s1", 21)
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	// Clearing it.
	require.NoError(t, s.SetPoliceVerification(ctx, "s1", "t1", PoliceVerificationRequest{}))
	var u model.User
	require.NoError(t, db.Where("id = ?", "t1").Take(&u).Error)
	require.Nil(t, u.PoliceVerifiedOn)
	require.Empty(t, u.PoliceVerificationRef)

	reg, err := s.AdmissionRegister(ctx, "s1", "", "")
	require.NoError(t, err)
	require.Len(t, reg, 2)
	require.Equal(t, "ADM-a", reg[0].AdmissionNumber)
	reg, err = s.AdmissionRegister(ctx, "s1", "2000-01-01", "2000-12-31")
	require.NoError(t, err)
	require.Empty(t, reg)
	_, err = s.AdmissionRegister(ctx, "s1", "x", "")
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	reg, _ = s.AdmissionRegister(ctx, "s2", "", "")
	require.Len(t, reg, 1)
}
