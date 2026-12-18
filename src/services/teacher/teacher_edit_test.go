package teacher_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/teacher"
	"vidhya-service/src/testutil"
)

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

func str(v string) *string { return &v }

func addTeacher(t *testing.T, db *gorm.DB, id, school, emp string) {
	t.Helper()
	sid := school
	require.NoError(t, db.Create(&model.User{ID: id, SchoolID: &sid, Role: model.RoleTeacher, FirstName: "Tea",
		LastName: id, Email: id + "@t.test", Phone: "+919800000000", IsActive: true}).Error)
	require.NoError(t, db.Create(&model.Teacher{UserID: id, SchoolID: school, EmployeeNumber: emp}).Error)
}

func TestUpdateTeacher(t *testing.T) {
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	users := repository.NewUserRepository(db)
	svc := teacher.NewService(repository.NewTeacherRepository(db), users, nil)
	ctx := context.Background()
	addTeacher(t, db, "t1", "s1", "E1")
	addTeacher(t, db, "t2", "s1", "E2")
	addTeacher(t, db, "t3", "s2", "E9")

	v, err := svc.Update(ctx, "s1", "t1", teacher.UpdateRequest{FirstName: str(" Anita "), Phone: str("+91 98100-00001")})
	require.NoError(t, err)
	require.Equal(t, "Anita", v.FirstName)
	require.Equal(t, "t1", v.LastName, "omitted fields keep their value")
	require.Equal(t, "+919810000001", v.Phone)
	require.Equal(t, "E1", v.EmployeeNumber)
	require.Equal(t, "t1@t.test", v.Email)

	v, err = svc.Update(ctx, "s1", "t1", teacher.UpdateRequest{EmployeeNumber: str("E9")})
	require.NoError(t, err, "E9 is used only in another school")
	require.Equal(t, "E9", v.EmployeeNumber)
	_, err = svc.Update(ctx, "s1", "t1", teacher.UpdateRequest{EmployeeNumber: str("E2")})
	require.Equal(t, "CONFLICT", code(err))
	_, err = svc.Update(ctx, "s1", "t1", teacher.UpdateRequest{EmployeeNumber: str("E9")})
	require.NoError(t, err, "keeping its own number")

	for name, req := range map[string]teacher.UpdateRequest{
		"empty first": {FirstName: str(" ")}, "empty last": {LastName: str("")},
		"bad phone": {Phone: str("phone")}, "empty employee": {EmployeeNumber: str(" ")},
	} {
		_, err := svc.Update(ctx, "s1", "t1", req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}

	// Not a teacher / unknown user.
	sid := "s1"
	require.NoError(t, db.Create(&model.User{ID: "st1", SchoolID: &sid, Role: model.RoleStudent, Email: "st1@t.test"}).Error)
	_, err = svc.Update(ctx, "s1", "st1", teacher.UpdateRequest{FirstName: str("X")})
	require.Equal(t, "NOT_FOUND", code(err))
	_, err = svc.Update(ctx, "s1", "nobody", teacher.UpdateRequest{FirstName: str("X")})
	require.Equal(t, "NOT_FOUND", code(err))

	stored, _ := users.GetByID(ctx, "t1")
	require.Equal(t, "Anita", stored.FirstName)
}
