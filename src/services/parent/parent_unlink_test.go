package parent_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/parent"
	"vidhya-service/src/testutil"
)

func TestUnlinkChild(t *testing.T) {
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleParent, "p1")
	testutil.Users(t, db, "s1", model.RoleStudent, "st1", "st2")
	repo := repository.NewParentRepository(db)
	svc := parent.NewService(repo, repository.NewUserRepository(db), nil)
	ctx := context.Background()
	require.NoError(t, repo.CreateLink(ctx, &model.ParentStudent{ParentUserID: "p1", StudentUserID: "st1", SchoolID: "s1"}))
	require.NoError(t, repo.CreateLink(ctx, &model.ParentStudent{ParentUserID: "p1", StudentUserID: "st2", SchoolID: "s1"}))

	err := svc.UnlinkChild(ctx, "s2", "p1", "st1")
	e, ok := err.(*apperrors.AppError)
	require.True(t, ok)
	require.Equal(t, "NOT_FOUND", e.Code, "another school cannot remove the link")

	require.NoError(t, svc.UnlinkChild(ctx, "s1", "p1", "st1"))
	exists, _ := repo.ExistsLink(ctx, "p1", "st1")
	require.False(t, exists)
	exists, _ = repo.ExistsLink(ctx, "p1", "st2")
	require.True(t, exists, "other children stay linked")

	err = svc.UnlinkChild(ctx, "s1", "p1", "st1")
	e, ok = err.(*apperrors.AppError)
	require.True(t, ok)
	require.Equal(t, "NOT_FOUND", e.Code)
}
