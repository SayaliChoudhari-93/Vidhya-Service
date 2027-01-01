package staff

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

// School s1 has STAFF user u1, teacher t1 and divisions c1, c2; school s2
// has STAFF user u2. The clock starts on 2026-12-21.
func setup(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleStaff, "u1")
	testutil.Users(t, db, "s1", model.RoleTeacher, "t1")
	testutil.Users(t, db, "s1", model.RoleAdmin, "admin")
	testutil.Users(t, db, "s2", model.RoleStaff, "u2")
	testutil.Classes(t, db, "s1", "c1", "c2")
	s := NewService(repository.NewStaffRepository(db), nil)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, &now
}

func TestCreateRoleValidation(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	r, err := s.CreateRole(ctx, "s1", "admin", RoleRequest{Name: "  Librarian ", Permissions: []model.Permission{"students.directory", "students.directory"}})
	require.NoError(t, err)
	require.Equal(t, "Librarian", r.Name)
	require.Equal(t, []model.Permission{"students.directory"}, r.Permissions)

	for name, req := range map[string]RoleRequest{
		"unknown permission": {Name: "Boss", Permissions: []model.Permission{"school.delete"}},
		"no permission":      {Name: "Idle"},
		"built-in name":      {Name: "Teacher", Permissions: []model.Permission{"marks.read"}},
		"short name":         {Name: "A", Permissions: []model.Permission{"marks.read"}},
	} {
		_, err := s.CreateRole(ctx, "s1", "admin", req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	_, err = s.CreateRole(ctx, "s1", "admin", RoleRequest{Name: "LIBRARIAN", Permissions: []model.Permission{"marks.read"}})
	require.Equal(t, "CONFLICT", code(err))
	// The same name in another school is fine.
	_, err = s.CreateRole(ctx, "s2", "admin", RoleRequest{Name: "Librarian", Permissions: []model.Permission{"marks.read"}})
	require.NoError(t, err)
	// Another school's role is not found.
	_, err = s.GetRole(ctx, "s2", r.ID)
	require.Equal(t, "NOT_FOUND", code(err))
}

func TestAssignRules(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	r, err := s.CreateRole(ctx, "s1", "admin", RoleRequest{Name: "Helper", Permissions: []model.Permission{"attendance.read"}})
	require.NoError(t, err)
	good := AssignRequest{CustomRoleID: r.ID, ClassIDs: []string{"c1", "c1"}, ValidUntil: "2027-01-20"}

	as, err := s.Assign(ctx, "s1", "u1", "admin", good)
	require.NoError(t, err)
	require.Equal(t, []string{"c1"}, as.ClassIDs)
	require.Equal(t, "2026-12-21", as.ValidFrom.Format("2006-01-02"))

	bad := map[string]AssignRequest{
		"no end":      {CustomRoleID: r.ID, AllDivisions: true},
		"too long":    {CustomRoleID: r.ID, AllDivisions: true, ValidUntil: "2027-12-23"},
		"backdated":   {CustomRoleID: r.ID, AllDivisions: true, ValidFrom: "2026-12-20", ValidUntil: "2027-01-01"},
		"inverted":    {CustomRoleID: r.ID, AllDivisions: true, ValidFrom: "2027-01-05", ValidUntil: "2027-01-01"},
		"bad date":    {CustomRoleID: r.ID, AllDivisions: true, ValidUntil: "01/01/2027"},
		"both scopes": {CustomRoleID: r.ID, AllDivisions: true, ClassIDs: []string{"c1"}, ValidUntil: "2027-01-01"},
		"no scope":    {CustomRoleID: r.ID, ValidUntil: "2027-01-01"},
	}
	for name, req := range bad {
		_, err := s.Assign(ctx, "s1", "u1", "admin", req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	// Exactly 366 days is the limit.
	_, err = s.Assign(ctx, "s1", "u1", "admin", AssignRequest{CustomRoleID: r.ID, AllDivisions: true, ValidUntil: "2027-12-22"})
	require.NoError(t, err)

	_, err = s.Assign(ctx, "s1", "t1", "admin", good)
	require.Equal(t, "INVALID_PAYLOAD", code(err), "a teacher cannot hold a custom role")
	_, err = s.Assign(ctx, "s1", "u2", "admin", good)
	require.Equal(t, "INVALID_PAYLOAD", code(err), "another school's user")
	_, err = s.Assign(ctx, "s2", "u2", "admin", good)
	require.Equal(t, "NOT_FOUND", code(err), "another school's role")

	off := false
	_, err = s.UpdateRole(ctx, "s1", r.ID, UpdateRoleRequest{IsActive: &off})
	require.NoError(t, err)
	_, err = s.Assign(ctx, "s1", "u1", "admin", good)
	require.Equal(t, "INVALID_PAYLOAD", code(err), "switched-off role")
}

func TestGrantsFollowTimeRevocationAndRoleState(t *testing.T) {
	s, now := setup(t)
	ctx := context.Background()
	att, err := s.CreateRole(ctx, "s1", "admin", RoleRequest{Name: "Attendance", Permissions: []model.Permission{"attendance.mark"}})
	require.NoError(t, err)
	fees, err := s.CreateRole(ctx, "s1", "admin", RoleRequest{Name: "Fees", Permissions: []model.Permission{"fees.read"}})
	require.NoError(t, err)

	a1, err := s.Assign(ctx, "s1", "u1", "admin", AssignRequest{CustomRoleID: att.ID, ClassIDs: []string{"c1"}, ValidUntil: "2026-12-31"})
	require.NoError(t, err)
	_, err = s.Assign(ctx, "s1", "u1", "admin", AssignRequest{CustomRoleID: fees.ID, ClassIDs: []string{"c2"}, ValidFrom: "2026-12-24", ValidUntil: "2027-01-10"})
	require.NoError(t, err)

	g, err := s.Grants(ctx, "u1")
	require.NoError(t, err)
	require.True(t, g["attendance.read"].Has("c1"), "mark includes read")
	require.False(t, g["attendance.mark"].Has("c2"))
	_, hasFees := g["fees.read"]
	require.False(t, hasFees, "not started yet")

	*now = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	g, _ = s.Grants(ctx, "u1")
	require.True(t, g["fees.read"].Has("c2"))
	require.False(t, g["fees.read"].Has("c1"), "permissions do not spread across assignments")

	require.NoError(t, s.Revoke(ctx, "s1", "u1", a1.ID, "admin"))
	require.Equal(t, "NOT_FOUND", code(s.Revoke(ctx, "s1", "u1", a1.ID, "admin")))
	require.Equal(t, "NOT_FOUND", code(s.Revoke(ctx, "s2", "u1", a1.ID, "admin")))
	g, _ = s.Grants(ctx, "u1")
	_, hasAtt := g["attendance.mark"]
	require.False(t, hasAtt, "revoked")

	off := false
	_, err = s.UpdateRole(ctx, "s1", fees.ID, UpdateRoleRequest{IsActive: &off})
	require.NoError(t, err)
	g, _ = s.Grants(ctx, "u1")
	require.Empty(t, g, "switched-off role grants nothing")

	*now = time.Date(2027, 1, 11, 9, 0, 0, 0, time.UTC)
	on := true
	_, err = s.UpdateRole(ctx, "s1", fees.ID, UpdateRoleRequest{IsActive: &on})
	require.NoError(t, err)
	g, _ = s.Grants(ctx, "u1")
	require.Empty(t, g, "expired")

	list, err := s.Assignments(ctx, "s1", "u1")
	require.NoError(t, err)
	require.Len(t, list, 2, "history is kept")
	_, err = s.Assignments(ctx, "s1", "t1")
	require.Equal(t, "NOT_FOUND", code(err))
}

// TestDatesAreIndiasBetweenMidnightAnd530 is the night-time case: at 02:00
// IST on 22 December it is still 21 December in UTC. "Today" is India's
// date: an assignment from the 22nd is allowed and in force, one from the
// 21st is backdated, and one that ended on the 21st is over.
func TestDatesAreIndiasBetweenMidnightAnd530(t *testing.T) {
	s, now := setup(t)
	ctx := context.Background()
	*now = time.Date(2026, 12, 21, 20, 30, 0, 0, time.UTC) // 02:00 IST on the 22nd
	r, err := s.CreateRole(ctx, "s1", "admin", RoleRequest{Name: "Night", Permissions: []model.Permission{"attendance.read"}})
	require.NoError(t, err)

	as, err := s.Assign(ctx, "s1", "u1", "admin", AssignRequest{CustomRoleID: r.ID, ClassIDs: []string{"c1"}, ValidUntil: "2027-01-05"})
	require.NoError(t, err)
	require.Equal(t, "2026-12-22", as.ValidFrom.Format("2006-01-02"), "starts on India's date")
	_, err = s.Assign(ctx, "s1", "u1", "admin", AssignRequest{CustomRoleID: r.ID, ClassIDs: []string{"c2"}, ValidFrom: "2026-12-22", ValidUntil: "2027-01-05"})
	require.NoError(t, err, "today in India is not in the past")
	_, err = s.Assign(ctx, "s1", "u1", "admin", AssignRequest{CustomRoleID: r.ID, AllDivisions: true, ValidFrom: "2026-12-21", ValidUntil: "2027-01-05"})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "yesterday in India is backdated")

	g, err := s.Grants(ctx, "u1")
	require.NoError(t, err)
	require.True(t, g["attendance.read"].Has("c2"), "an assignment from India's today is in force")

	*now = time.Date(2027, 1, 5, 19, 0, 0, 0, time.UTC) // 00:30 IST on 6 January
	g, err = s.Grants(ctx, "u1")
	require.NoError(t, err)
	require.False(t, g["attendance.read"].Has("c1"), "ended on the 5th in India")
}
