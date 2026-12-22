package fees_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/fees"
	"vidhya-service/src/testutil"
)

// An approved year's fees are locked until the platform admin unlocks them.
func TestFeeApprovalLock(t *testing.T) {
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RolePrincipal, "p1")
	testutil.Users(t, db, "", model.RoleAdmin, "admin")
	for _, y := range []model.AcademicYear{
		{ID: "y1", SchoolID: "s1", Name: "2026-27", StartDate: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), EndDate: time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC)},
		{ID: "y2", SchoolID: "s1", Name: "2027-28", StartDate: time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC), EndDate: time.Date(2028, 3, 31, 0, 0, 0, 0, time.UTC)},
	} {
		require.NoError(t, db.Create(&y).Error)
	}
	svc := fees.NewService(repository.NewPilotRepository(db), repository.NewFeeRepository(db))
	svc.SetClock(func() time.Time { return time.Date(2026, 6, 1, 6, 0, 0, 0, time.UTC) })
	ctx := context.Background()
	y1, y2 := "y1", "y2"

	_, err := svc.Approval(ctx, "s1", "y1")
	require.Equal(t, "NOT_FOUND", code(err))
	item, err := svc.CreateFeeItem(ctx, "s1", fees.CreateFeeItemRequest{AcademicYearID: &y1, Name: "Tuition", Amount: 2000})
	require.NoError(t, err)

	for name, req := range map[string]fees.ApproveRequest{
		"bad date": {ApprovedOn: "01-03-2026", ApprovedBy: "Committee"},
		"future":   {ApprovedOn: "2026-07-01", ApprovedBy: "Committee"},
		"no body":  {ApprovedOn: "2026-03-01", ApprovedBy: "  "},
		"long ref": {ApprovedOn: "2026-03-01", ApprovedBy: "Committee", Reference: string(make([]byte, 201))},
	} {
		_, err := svc.Approve(ctx, "s1", "y1", "p1", req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	ap, err := svc.Approve(ctx, "s1", "y1", "p1", fees.ApproveRequest{ApprovedOn: "2026-03-01", ApprovedBy: "SLFRC", Reference: "SLFRC/1"})
	require.NoError(t, err)
	require.True(t, ap.Locked)
	_, err = svc.Approve(ctx, "s1", "y1", "p1", fees.ApproveRequest{ApprovedOn: "2026-03-01", ApprovedBy: "SLFRC"})
	require.Equal(t, "CONFLICT", code(err))

	// Locked year: no new item, no new amount, no deletion. Other years and
	// items with no year are free; renaming does not change what is charged.
	_, err = svc.CreateFeeItem(ctx, "s1", fees.CreateFeeItemRequest{AcademicYearID: &y1, Name: "Lab", Amount: 500})
	require.Equal(t, "CONFLICT", code(err))
	_, err = svc.UpdateFeeItem(ctx, "s1", item.ID, fees.UpdateFeeItemRequest{Amount: f64(2500)})
	require.Equal(t, "CONFLICT", code(err))
	_, err = svc.UpdateFeeItem(ctx, "s1", item.ID, fees.UpdateFeeItemRequest{Name: str("Tuition fee")})
	require.NoError(t, err)
	require.Equal(t, "CONFLICT", code(svc.DeleteFeeItem(ctx, "s1", item.ID)))
	_, err = svc.CreateFeeItem(ctx, "s1", fees.CreateFeeItemRequest{AcademicYearID: &y2, Name: "Tuition", Amount: 2200})
	require.NoError(t, err)
	_, err = svc.CreateFeeItem(ctx, "s1", fees.CreateFeeItemRequest{Name: "Late admission", Amount: 100})
	require.NoError(t, err)
	// Another school's year of the same id is not affected.
	_, err = svc.Approval(ctx, "s2", "y1")
	require.Equal(t, "NOT_FOUND", code(err))

	// Unlock: needs a reason; only once.
	_, err = svc.Unlock(ctx, "s1", "y1", "admin", fees.UnlockRequest{Reason: "short"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = svc.Unlock(ctx, "s1", "y2", "admin", fees.UnlockRequest{Reason: "Committee approved a revision"})
	require.Equal(t, "NOT_FOUND", code(err))
	un, err := svc.Unlock(ctx, "s1", "y1", "admin", fees.UnlockRequest{Reason: "Committee approved a revision"})
	require.NoError(t, err)
	require.False(t, un.Locked)
	require.Equal(t, "SLFRC", un.ApprovedBy, "the approval stays on record")
	_, err = svc.Unlock(ctx, "s1", "y1", "admin", fees.UnlockRequest{Reason: "Committee approved a revision"})
	require.Equal(t, "CONFLICT", code(err))
	_, err = svc.UpdateFeeItem(ctx, "s1", item.ID, fees.UpdateFeeItemRequest{Amount: f64(2500)})
	require.NoError(t, err)
	// The revision is approved and locked again.
	_, err = svc.Approve(ctx, "s1", "y1", "p1", fees.ApproveRequest{ApprovedOn: "2026-05-30", ApprovedBy: "SLFRC"})
	require.NoError(t, err)
	_, err = svc.UpdateFeeItem(ctx, "s1", item.ID, fees.UpdateFeeItemRequest{Amount: f64(2600)})
	require.Equal(t, "CONFLICT", code(err))
}
