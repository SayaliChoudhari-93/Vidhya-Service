package calendar_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/calendar"
	"vidhya-service/src/testutil"
)

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

func str(v string) *string { return &v }

func setup(t *testing.T) (*calendar.Service, *model.AcademicYear, *model.Term) {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	svc := calendar.NewService(repository.NewPilotRepository(db))
	ctx := context.Background()
	y, err := svc.CreateAcademicYear(ctx, "s1", calendar.CreateYearRequest{Name: "2027-28", StartDate: "2027-04-01", EndDate: "2028-03-31"})
	require.NoError(t, err)
	term, err := svc.CreateTerm(ctx, "s1", y.ID, calendar.CreateTermRequest{Name: "Term 1", StartDate: "2027-04-01", EndDate: "2027-09-30"})
	require.NoError(t, err)
	return svc, y, term
}

func TestUpdateTerm(t *testing.T) {
	svc, y, term := setup(t)
	ctx := context.Background()
	got, err := svc.UpdateTerm(ctx, "s1", y.ID, term.ID, calendar.UpdateTermRequest{Name: str(" Term I "), EndDate: str("2027-10-15")})
	require.NoError(t, err)
	require.Equal(t, "Term I", got.Name)
	require.Equal(t, "2027-04-01", got.StartDate.Format("2006-01-02"))
	require.Equal(t, "2027-10-15", got.EndDate.Format("2006-01-02"))
	terms, _ := svc.ListTerms(ctx, "s1", y.ID)
	require.Equal(t, "Term I", terms[0].Name, "saved")

	_, err = svc.CreateTerm(ctx, "s1", y.ID, calendar.CreateTermRequest{Name: "Term II", StartDate: "2027-10-16", EndDate: "2028-03-31"})
	require.NoError(t, err)
	_, err = svc.UpdateTerm(ctx, "s1", y.ID, term.ID, calendar.UpdateTermRequest{Name: str("Term II")})
	require.Equal(t, "CONFLICT", code(err))
	_, err = svc.UpdateTerm(ctx, "s1", y.ID, term.ID, calendar.UpdateTermRequest{Name: str("Term I")})
	require.NoError(t, err, "keeping its own name is fine")

	for name, req := range map[string]calendar.UpdateTermRequest{
		"end before start": {EndDate: str("2027-01-01")}, "bad start": {StartDate: str("April 1")},
		"bad end": {EndDate: str("2027/10/15")}, "empty name": {Name: str(" ")},
	} {
		_, err := svc.UpdateTerm(ctx, "s1", y.ID, term.ID, req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	_, err = svc.UpdateTerm(ctx, "s2", y.ID, term.ID, calendar.UpdateTermRequest{Name: str("X")})
	require.Equal(t, "NOT_FOUND", code(err), "year of another school")
	other, _ := svc.CreateAcademicYear(ctx, "s1", calendar.CreateYearRequest{Name: "2028-29", StartDate: "2028-04-01", EndDate: "2029-03-31"})
	_, err = svc.UpdateTerm(ctx, "s1", other.ID, term.ID, calendar.UpdateTermRequest{Name: str("X")})
	require.Equal(t, "NOT_FOUND", code(err), "term of another year")
}

func TestDeleteTerm(t *testing.T) {
	svc, y, term := setup(t)
	ctx := context.Background()
	require.Equal(t, "NOT_FOUND", code(svc.DeleteTerm(ctx, "s2", y.ID, term.ID)))
	require.NoError(t, svc.DeleteTerm(ctx, "s1", y.ID, term.ID))
	require.Equal(t, "NOT_FOUND", code(svc.DeleteTerm(ctx, "s1", y.ID, term.ID)))
	terms, _ := svc.ListTerms(ctx, "s1", y.ID)
	require.Empty(t, terms)
}

func TestUpdateAndDeleteHoliday(t *testing.T) {
	svc, y, _ := setup(t)
	ctx := context.Background()
	h, err := svc.CreateHoliday(ctx, "s1", calendar.CreateHolidayRequest{Date: "2027-08-15", Name: "Independence Day"})
	require.NoError(t, err)
	_, err = svc.CreateHoliday(ctx, "s1", calendar.CreateHolidayRequest{Date: "2027-01-26", Name: "Republic Day"})
	require.NoError(t, err)

	got, err := svc.UpdateHoliday(ctx, "s1", h.ID, calendar.UpdateHolidayRequest{AcademicYearID: str(y.ID)})
	require.NoError(t, err)
	require.Equal(t, y.ID, *got.AcademicYearID)
	require.Equal(t, "Independence Day", got.Name)
	got, err = svc.UpdateHoliday(ctx, "s1", h.ID, calendar.UpdateHolidayRequest{AcademicYearID: str("")})
	require.NoError(t, err)
	require.Nil(t, got.AcademicYearID, "an empty academicYearId clears it")

	_, err = svc.UpdateHoliday(ctx, "s1", h.ID, calendar.UpdateHolidayRequest{Date: str("2027-01-26")})
	require.Equal(t, "CONFLICT", code(err))
	_, err = svc.UpdateHoliday(ctx, "s1", h.ID, calendar.UpdateHolidayRequest{Date: str("15-08-2027")})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = svc.UpdateHoliday(ctx, "s1", h.ID, calendar.UpdateHolidayRequest{Name: str("")})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = svc.UpdateHoliday(ctx, "s2", h.ID, calendar.UpdateHolidayRequest{Name: str("X")})
	require.Equal(t, "NOT_FOUND", code(err))

	require.Equal(t, "NOT_FOUND", code(svc.DeleteHoliday(ctx, "s2", h.ID)), "another school cannot delete it")
	require.NoError(t, svc.DeleteHoliday(ctx, "s1", h.ID))
	require.Equal(t, "NOT_FOUND", code(svc.DeleteHoliday(ctx, "s1", h.ID)))
	list, _ := svc.ListHolidays(ctx, "s1")
	require.Len(t, list, 1)
}
