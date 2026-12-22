package audit

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/testutil"
)

func at(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) }

func TestSealAndVerify(t *testing.T) {
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	r := NewRecorder(db)
	ctx := context.Background()
	s1, s2 := "s1", "s2"
	add := func(school *string, action string, ts time.Time) string {
		row := &model.AuditLog{SchoolID: school, Action: action, EntityType: "student", CreatedAt: ts}
		require.NoError(t, r.RecordEntry(ctx, row))
		return row.ID
	}
	first := add(&s1, "A1", at(1, 9))
	add(&s1, "A2", at(1, 10))
	add(&s1, "A3", at(3, 9)) // the 2nd has no rows: still sealed, empty
	add(&s2, "B1", at(2, 9))
	add(nil, "LOGIN", at(2, 9)) // platform rows: scope ""
	add(&s1, "TODAY", at(4, 0))

	// On the 4th at 00:30 the 3rd ended less than SealDelay ago: sealed up to the 2nd.
	res, err := r.Seal(ctx, at(4, 0).Add(30*time.Minute))
	require.NoError(t, err)
	require.Equal(t, 3, res.Scopes)
	require.Equal(t, 2+1+1, res.DaysSealed)
	// Later the 3rd is sealed too, and nothing twice.
	res, err = r.Seal(ctx, at(4, 2))
	require.NoError(t, err)
	require.Equal(t, 1+1+1, res.DaysSealed)
	res, err = r.Seal(ctx, at(4, 3))
	require.NoError(t, err)
	require.Zero(t, res.DaysSealed)

	v, err := r.Verify(ctx, "s1")
	require.NoError(t, err)
	require.True(t, v.OK, v.Problems)
	require.Equal(t, 3, v.DaysChecked)
	require.Equal(t, 3, v.RowsChecked, "today's row is not sealed yet")
	require.Equal(t, "2026-12-03", v.SealedUntil)
	p, err := r.Verify(ctx, "")
	require.NoError(t, err)
	require.True(t, p.OK)
	require.Equal(t, 1, p.RowsChecked)

	// A changed row breaks its day only, in its school only.
	require.NoError(t, db.Model(&model.AuditLog{}).Where("id = ?", first).Update("action", "HIDDEN").Error)
	v, _ = r.Verify(ctx, "s1")
	require.False(t, v.OK)
	require.Equal(t, []Problem{{Day: "2026-12-01", Reason: "rows were changed after the day was sealed"}}, v.Problems)
	ok, _ := r.Verify(ctx, "s2")
	require.True(t, ok.OK)
	require.NoError(t, db.Model(&model.AuditLog{}).Where("id = ?", first).Update("action", "A1").Error)

	// A row slipped into a sealed day.
	add(&s1, "BACKDATED", at(2, 12))
	v, _ = r.Verify(ctx, "s1")
	require.False(t, v.OK)
	require.Equal(t, "2026-12-02", v.Problems[0].Day)
	require.Contains(t, v.Problems[0].Reason, "0 rows sealed, 1 found")
	require.NoError(t, db.Where("action = ?", "BACKDATED").Delete(&model.AuditLog{}).Error)

	// Rewriting a seal breaks the chain after it.
	var seal model.AuditSeal
	require.NoError(t, db.Where("scope = ? AND day = ?", "s1", at(1, 0)).Take(&seal).Error)
	require.NoError(t, db.Model(&model.AuditSeal{}).Where("scope = ? AND day = ?", "s1", seal.Day).Update("day_hash", "0000").Error)
	v, _ = r.Verify(ctx, "s1")
	require.False(t, v.OK)
	require.NoError(t, db.Model(&model.AuditSeal{}).Where("scope = ? AND day = ?", "s1", seal.Day).Update("day_hash", seal.DayHash).Error)

	// Deleting a whole sealed day's seal leaves a gap.
	require.NoError(t, db.Where("scope = ? AND day = ?", "s1", at(2, 0)).Delete(&model.AuditSeal{}).Error)
	v, _ = r.Verify(ctx, "s1")
	require.False(t, v.OK)
	require.Contains(t, v.Problems[0].Reason, "missing")
}

func TestPurgedDaysKeepTheChain(t *testing.T) {
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1")
	r := NewRecorder(db)
	ctx := context.Background()
	s1 := "s1"
	for d := 1; d <= 3; d++ {
		require.NoError(t, r.RecordEntry(ctx, &model.AuditLog{SchoolID: &s1, Action: "X", CreatedAt: at(d, 9)}))
	}
	_, err := r.Seal(ctx, at(5, 0))
	require.NoError(t, err)
	// The retention purge removes day 1 and marks its seal purged.
	require.NoError(t, db.Where("created_at < ?", at(2, 0)).Delete(&model.AuditLog{}).Error)
	require.NoError(t, db.Model(&model.AuditSeal{}).Where("day < ?", at(2, 0)).Update("purged", true).Error)
	v, err := r.Verify(ctx, "s1")
	require.NoError(t, err)
	require.True(t, v.OK, v.Problems)
	require.Equal(t, 1, v.DaysPurged)
	require.Equal(t, 2, v.DaysChecked, "days 2 and 3; day 4 ended less than SealDelay before the run")
}

func TestRowCanonicalSeparatesFields(t *testing.T) {
	// Moving text from one field to the next must change the hash.
	a := &model.AuditLog{ID: "1", Action: "AB", EntityType: "C"}
	b := &model.AuditLog{ID: "1", Action: "A", EntityType: "BC"}
	h := func(r *model.AuditLog) string {
		var sb struct{ strings.Builder }
		rowCanonical(&sb.Builder, r)
		return sb.String()
	}
	require.NotEqual(t, h(a), h(b))
	s := "x"
	require.NotEqual(t, h(&model.AuditLog{ID: "1"}), h(&model.AuditLog{ID: "1", SchoolID: &s}))
	empty := ""
	require.NotEqual(t, h(&model.AuditLog{ID: "1"}), h(&model.AuditLog{ID: "1", SchoolID: &empty}), "nil and empty differ")
	require.NotEqual(t, chainHash("", at(1, 0), 1, "h"), chainHash("", at(1, 0), 2, "h"))
}
