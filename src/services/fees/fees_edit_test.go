package fees_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/fees"
	"vidhya-service/src/testutil"
)

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

func newSvc(t *testing.T) *fees.Service {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleStudent, "st1")
	return fees.NewService(repository.NewPilotRepository(db), repository.NewFeeRepository(db))
}

func f64(v float64) *float64 { return &v }
func str(v string) *string   { return &v }

func TestUpdateFeeItem(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	tuition, err := svc.CreateFeeItem(ctx, "s1", fees.CreateFeeItemRequest{Name: "Tuition", Amount: 12000})
	require.NoError(t, err)
	bus, err := svc.CreateFeeItem(ctx, "s1", fees.CreateFeeItemRequest{Name: "Bus", Amount: 3000})
	require.NoError(t, err)
	other, err := svc.CreateFeeItem(ctx, "s2", fees.CreateFeeItemRequest{Name: "Transport", Amount: 1})
	require.NoError(t, err)

	got, err := svc.UpdateFeeItem(ctx, "s1", bus.ID, fees.UpdateFeeItemRequest{Amount: f64(3500)})
	require.NoError(t, err)
	require.Equal(t, 3500.0, got.Amount)
	require.Equal(t, "Bus", got.Name)
	got, err = svc.UpdateFeeItem(ctx, "s1", bus.ID, fees.UpdateFeeItemRequest{Name: str(" Transport ")})
	require.NoError(t, err)
	require.Equal(t, "Transport", got.Name, "the same name in another school is fine")

	_, err = svc.UpdateFeeItem(ctx, "s1", bus.ID, fees.UpdateFeeItemRequest{Name: str("Tuition")})
	require.Equal(t, "CONFLICT", code(err))
	_, err = svc.UpdateFeeItem(ctx, "s1", tuition.ID, fees.UpdateFeeItemRequest{Name: str("Tuition")})
	require.NoError(t, err, "its own name")
	for _, amt := range []float64{0, -10} {
		_, err = svc.UpdateFeeItem(ctx, "s1", bus.ID, fees.UpdateFeeItemRequest{Amount: f64(amt)})
		require.Equal(t, "INVALID_PAYLOAD", code(err))
	}
	_, err = svc.UpdateFeeItem(ctx, "s1", bus.ID, fees.UpdateFeeItemRequest{Name: str("")})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = svc.UpdateFeeItem(ctx, "s1", other.ID, fees.UpdateFeeItemRequest{Amount: f64(5)})
	require.Equal(t, "NOT_FOUND", code(err), "another school's item")
}

func TestDeleteFeeItem(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	item, _ := svc.CreateFeeItem(ctx, "s1", fees.CreateFeeItemRequest{Name: "Tuition", Amount: 12000})
	spare, _ := svc.CreateFeeItem(ctx, "s1", fees.CreateFeeItemRequest{Name: "Lab", Amount: 500})
	_, err := svc.AssignStudentFee(ctx, "s1", fees.AssignStudentFeeRequest{StudentUserID: "st1", FeeItemID: item.ID})
	require.NoError(t, err)

	err = svc.DeleteFeeItem(ctx, "s1", item.ID)
	require.Equal(t, "CONFLICT", code(err), "assigned items cannot be deleted")
	require.Equal(t, "NOT_FOUND", code(svc.DeleteFeeItem(ctx, "s2", spare.ID)))
	require.NoError(t, svc.DeleteFeeItem(ctx, "s1", spare.ID))
	require.Equal(t, "NOT_FOUND", code(svc.DeleteFeeItem(ctx, "s1", spare.ID)))
	items, _ := svc.ListFeeItems(ctx, "s1")
	require.Len(t, items, 1)
}
