package operations_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/operations"
	"vidhya-service/src/testutil"
)

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

func str(v string) *string { return &v }

func newSvc(t *testing.T) *operations.Service {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleTeacher, "t1")
	testutil.Users(t, db, "s1", model.RolePrincipal, "p1")
	testutil.Classes(t, db, "s1", "c1")
	testutil.Subjects(t, db, "s1", "m", "sci")
	return operations.NewService(repository.NewPilotRepository(db), nil, nil, nil)
}

func TestUpdateHomework(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	hw, err := svc.CreateHomework(ctx, "s1", "t1", operations.HomeworkRequest{
		ClassID: "c1", SubjectID: "m", Title: "Chapter 1", DueDate: "2027-07-20"})
	require.NoError(t, err)

	got, err := svc.UpdateHomework(ctx, "s1", hw.ID, operations.UpdateHomeworkRequest{
		Title: str(" Exercise 1.2 "), Description: str("Q1-Q10"), DueDate: str("2027-07-25"), SubjectID: str("sci")})
	require.NoError(t, err)
	require.Equal(t, "Exercise 1.2", got.Title)
	require.Equal(t, "Q1-Q10", got.Description)
	require.Equal(t, "2027-07-25", got.DueDate.Format("2006-01-02"))
	require.Equal(t, "sci", got.SubjectID)
	require.Equal(t, "c1", got.ClassID, "class never changes")
	require.Equal(t, "t1", got.CreatedBy)

	loaded, err := svc.GetHomework(ctx, "s1", hw.ID)
	require.NoError(t, err)
	require.Equal(t, "Exercise 1.2", loaded.Title, "saved")

	for name, req := range map[string]operations.UpdateHomeworkRequest{
		"empty title": {Title: str("")}, "bad date": {DueDate: str("next week")}, "empty subject": {SubjectID: str("")},
	} {
		_, err := svc.UpdateHomework(ctx, "s1", hw.ID, req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	_, err = svc.UpdateHomework(ctx, "s2", hw.ID, operations.UpdateHomeworkRequest{Title: str("X")})
	require.Equal(t, "NOT_FOUND", code(err))
	_, err = svc.GetHomework(ctx, "s2", hw.ID)
	require.Equal(t, "NOT_FOUND", code(err))
}

func TestDeleteHomework(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	hw, _ := svc.CreateHomework(ctx, "s1", "t1", operations.HomeworkRequest{
		ClassID: "c1", SubjectID: "m", Title: "Chapter 1", DueDate: "2027-07-20"})
	require.Equal(t, "NOT_FOUND", code(svc.DeleteHomework(ctx, "s2", hw.ID)))
	require.NoError(t, svc.DeleteHomework(ctx, "s1", hw.ID))
	require.Equal(t, "NOT_FOUND", code(svc.DeleteHomework(ctx, "s1", hw.ID)))
	list, _ := svc.ListHomework(ctx, "c1", 50, 0)
	require.Empty(t, list)
}

func TestUpdateAndDeleteAnnouncement(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	res, err := svc.PublishAnnouncement(ctx, "s1", "p1", operations.AnnouncementRequest{Title: "PTM", Body: "Saturday 10am"})
	require.NoError(t, err)
	id := res.ID

	got, err := svc.UpdateAnnouncement(ctx, "s1", id, operations.UpdateAnnouncementRequest{Body: str("Saturday 11am")})
	require.NoError(t, err)
	require.Equal(t, "PTM", got.Title)
	require.Equal(t, "Saturday 11am", got.Body)
	require.Equal(t, "p1", got.PublishedBy)

	for name, req := range map[string]operations.UpdateAnnouncementRequest{
		"empty title": {Title: str(" ")}, "empty body": {Body: str("")},
		"long title": {Title: str(strings.Repeat("x", 201))}, "long body": {Body: str(strings.Repeat("x", 10001))},
	} {
		_, err := svc.UpdateAnnouncement(ctx, "s1", id, req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	_, err = svc.UpdateAnnouncement(ctx, "s2", id, operations.UpdateAnnouncementRequest{Title: str("X")})
	require.Equal(t, "NOT_FOUND", code(err))

	require.Equal(t, "NOT_FOUND", code(svc.DeleteAnnouncement(ctx, "s2", id)))
	require.NoError(t, svc.DeleteAnnouncement(ctx, "s1", id))
	require.Equal(t, "NOT_FOUND", code(svc.DeleteAnnouncement(ctx, "s1", id)))
	list, _ := svc.ListAnnouncements(ctx, "s1", nil, repository.AllDivisions, 50, 0)
	require.Empty(t, list)
}
