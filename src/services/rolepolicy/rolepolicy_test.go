package rolepolicy

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/testutil"
)

func TestRolePolicy_DefaultsSetResetAndIsolation(t *testing.T) {
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RolePrincipal, "p1")
	ctx := context.Background()
	svc := NewService(db)

	// Defaults: every catalogued permission at its default; unknown keys
	// and roles without a catalogue are never allowed by this service.
	for _, c := range model.RoleCapabilities {
		ok, err := svc.Allowed(ctx, "s1", c.Role, c.Key)
		require.NoError(t, err)
		require.Equal(t, c.DefaultOn, ok, c.Key)
	}
	ok, err := svc.Allowed(ctx, "s1", model.RoleTeacher, "teacher.nothing")
	require.NoError(t, err)
	require.False(t, ok)
	mine, err := svc.ForRole(ctx, "s1", model.RoleStaff)
	require.NoError(t, err)
	require.Empty(t, mine.Off)

	// Set: any letter case of the role; only changes are reported.
	v, changes, err := svc.Set(ctx, "s1", "teacher", "p1", model.RolePrincipal, SetRequest{Permissions: map[string]bool{"teacher.fees.view": false, "teacher.marks.enter": true}})
	require.NoError(t, err)
	require.Equal(t, model.RoleTeacher, v.Role)
	require.Equal(t, []Change{{Key: "teacher.fees.view", On: false}}, changes)
	ok, _ = svc.Allowed(ctx, "s1", model.RoleTeacher, "teacher.fees.view")
	require.False(t, ok)
	ok, _ = svc.Allowed(ctx, "s2", model.RoleTeacher, "teacher.fees.view")
	require.True(t, ok, "another school is untouched")
	mine, _ = svc.ForRole(ctx, "s1", model.RoleTeacher)
	require.Len(t, mine.Off, 1)
	require.Contains(t, mine.BlockedRoutes, "GET /v1/schools/{school_id}/students/{student_id}/fees")

	// Errors change nothing.
	for _, bad := range []struct {
		role  string
		actor model.Role
		req   SetRequest
		want  int
	}{
		{"PRINCIPAL", model.RolePrincipal, SetRequest{Permissions: map[string]bool{"principal.fees.setup": false}}, 403},
		{"TEACHER", model.RoleTeacher, SetRequest{Permissions: map[string]bool{"teacher.fees.view": true}}, 403},
		{"ADMIN", model.RoleAdmin, SetRequest{Permissions: map[string]bool{"teacher.fees.view": true}}, 400},
		{"TEACHER", model.RolePrincipal, SetRequest{}, 400},
		{"TEACHER", model.RolePrincipal, SetRequest{Permissions: map[string]bool{"parent.fees.view": true}}, 400},
	} {
		_, _, err := svc.Set(ctx, "s1", bad.role, "p1", bad.actor, bad.req)
		require.Equal(t, bad.want, status(err), "%s by %s: %v", bad.role, bad.actor, err)
	}
	ok, _ = svc.Allowed(ctx, "s1", model.RoleTeacher, "teacher.fees.view")
	require.False(t, ok)

	// The admin sets the principal's; reset puts a role back.
	_, _, err = svc.Set(ctx, "s1", "PRINCIPAL", "p1", model.RoleAdmin, SetRequest{Permissions: map[string]bool{"principal.aadhaar.reveal": false}})
	require.NoError(t, err)
	views, err := svc.List(ctx, "s1", model.RolePrincipal)
	require.NoError(t, err)
	for _, rv := range views {
		require.Equal(t, rv.Role != model.RolePrincipal, rv.Configurable)
	}
	_, _, err = svc.Reset(ctx, "s1", "PRINCIPAL", model.RolePrincipal)
	require.Equal(t, 403, status(err))
	_, n, err := svc.Reset(ctx, "s1", "teacher", model.RolePrincipal)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	ok, _ = svc.Allowed(ctx, "s1", model.RoleTeacher, "teacher.fees.view")
	require.True(t, ok)
	ok, _ = svc.Allowed(ctx, "s1", model.RolePrincipal, "principal.aadhaar.reveal")
	require.False(t, ok, "resetting teachers leaves the principal's alone")
}

func status(err error) int {
	var ae *apperrors.AppError
	if errors.As(err, &ae) {
		return ae.HTTPStatus
	}
	return 0
}
