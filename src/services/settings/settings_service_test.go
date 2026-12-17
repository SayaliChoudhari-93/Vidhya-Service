package settings

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/testutil"
)

func TestSettingsDefaultsUpdateAndCache(t *testing.T) {
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleAdmin, "u1")
	ctx := context.Background()
	repo := repository.NewSettingsRepository(db)
	svc := NewService(repo)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })

	st, err := svc.Get(ctx, "s1")
	require.NoError(t, err)
	require.Equal(t, model.DefaultSchoolSettings("s1"), st)
	on, err := svc.ModuleOn(ctx, "s1", model.ModuleFees)
	require.NoError(t, err)
	require.True(t, on)

	mods := []string{"leave", "FEES", "fees"}
	pct := 60
	st, err = svc.Update(ctx, "s1", "u1", UpdateRequest{DisabledModules: &mods, AttendanceMinPercent: &pct})
	require.NoError(t, err)
	require.Equal(t, model.StringList{"FEES", "LEAVE"}, st.DisabledModules)
	on, _ = svc.ModuleOn(ctx, "s1", model.ModuleFees)
	require.False(t, on, "the update clears this server's cache")
	on, _ = svc.ModuleOn(ctx, "s2", model.ModuleFees)
	require.True(t, on, "other schools are unaffected")

	// A change written by another server is seen once the cache expires.
	saved, err := repo.Get(ctx, "s1")
	require.NoError(t, err)
	require.Equal(t, 60, saved.AttendanceMinPercent)
	saved.DisabledModules = model.StringList{}
	require.NoError(t, repo.Save(ctx, &saved))
	on, _ = svc.ModuleOn(ctx, "s1", model.ModuleFees)
	require.False(t, on, "still cached")
	now = now.Add(cacheTTL + time.Second)
	on, _ = svc.ModuleOn(ctx, "s1", model.ModuleFees)
	require.True(t, on)

	for _, req := range []UpdateRequest{
		{DisabledModules: &[]string{"LIBRARY"}},
		{AttendanceMinPercent: ptr(-1)},
		{AbsenceAlertDays: ptr(31)},
	} {
		_, err := svc.Update(ctx, "s1", "u1", req)
		require.Error(t, err)
	}
}

func ptr(v int) *int { return &v }
