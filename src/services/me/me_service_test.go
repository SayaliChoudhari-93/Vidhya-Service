package me_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/fees"
	"vidhya-service/src/services/me"
	"vidhya-service/src/testutil"
)

func day(s string) time.Time {
	d, _ := time.Parse("2006-01-02", s)
	return d
}

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

func ptr(s string) *string { return &s }

// school s1: t1 is class teacher of c1 and teaches Maths in c2; t2 teaches
// Science in c1. Students a1 (Asha, c1) and b2 (Bharat, c2); parent p1 of
// both. School s2 has a student with the same name.
func setup(t *testing.T) (*me.Service, *gorm.DB) {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleTeacher, "t1", "t2")
	testutil.Users(t, db, "s1", model.RoleParent, "p1")
	testutil.Classes(t, db, "s1", "c1", "c2", "c3")
	testutil.Classes(t, db, "s2", "c9")
	testutil.Subjects(t, db, "s1", "maths", "science")
	require.NoError(t, db.Model(&model.Class{}).Where("id = ?", "c1").Update("class_teacher_id", "t1").Error)
	for _, cs := range []model.ClassSubject{{ID: "cs1", ClassID: "c2", SubjectID: "maths", TeacherID: ptr("t1")},
		{ID: "cs2", ClassID: "c1", SubjectID: "science", TeacherID: ptr("t2")}} {
		require.NoError(t, db.Create(&cs).Error)
	}
	testutil.Students(t, db, "s1", "c1", "a1")
	testutil.Students(t, db, "s1", "c2", "b2")
	testutil.Students(t, db, "s1", "c3", "z3")
	testutil.Students(t, db, "s2", "c9", "x9")
	for id, name := range map[string][2]string{"a1": {"Asha", "Verma"}, "b2": {"Bharat", "Singh"}, "z3": {"Asha", "Khan"}, "x9": {"Asha", "Other"}} {
		require.NoError(t, db.Model(&model.User{}).Where("id = ?", id).Updates(map[string]interface{}{"first_name": name[0], "last_name": name[1]}).Error)
	}
	require.NoError(t, db.Model(&model.Student{}).Where("user_id = ?", "b2").Update("roll_number", "7").Error)
	for _, kid := range []string{"a1", "b2"} {
		require.NoError(t, db.Create(&model.ParentStudent{ParentUserID: "p1", StudentUserID: kid, SchoolID: "s1"}).Error)
	}
	feeRepo := repository.NewFeeRepository(db)
	svc := me.NewService(repository.NewMeRepository(db), feeRepo, fees.NewService(repository.NewPilotRepository(db), feeRepo))
	svc.SetClock(func() time.Time { return day("2026-07-31") })
	return svc, db
}

func TestMyClasses(t *testing.T) {
	svc, _ := setup(t)
	ctx := context.Background()
	got, err := svc.MyClasses(ctx, "s1", "t1")
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, "c1", got[0].ClassID)
	require.True(t, got[0].IsClassTeacher)
	require.Empty(t, got[0].Subjects, "t1 teaches no subject in c1")
	require.Equal(t, "c2", got[1].ClassID)
	require.False(t, got[1].IsClassTeacher)
	require.Equal(t, []me.SubjectRef{{SubjectID: "maths", Name: "maths"}}, got[1].Subjects)

	t2, err := svc.MyClasses(ctx, "s1", "t2")
	require.NoError(t, err)
	require.Len(t, t2, 1)
	none, err := svc.MyClasses(ctx, "s2", "t1")
	require.NoError(t, err)
	require.Empty(t, none, "another school")
	require.NotNil(t, none)
}

func TestMyTimetable(t *testing.T) {
	svc, db := setup(t)
	for _, s := range []model.TimetableSlot{
		{ID: "x1", SchoolID: "s1", ClassID: "c2", DayOfWeek: 2, PeriodNumber: 1, SubjectID: "maths", TeacherID: ptr("t1")},
		{ID: "x2", SchoolID: "s1", ClassID: "c2", DayOfWeek: 1, PeriodNumber: 3, SubjectID: "maths", TeacherID: ptr("t1")},
		{ID: "x3", SchoolID: "s1", ClassID: "c1", DayOfWeek: 1, PeriodNumber: 1, SubjectID: "science", TeacherID: ptr("t2")},
	} {
		require.NoError(t, db.Create(&s).Error)
	}
	got, err := svc.MyTimetable(context.Background(), "s1", "t1")
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, "x2", got[0].ID, "Monday first")
	require.Equal(t, "c2-A", got[0].ClassName)
	require.Equal(t, "maths", got[0].SubjectName)
}

func TestMyLeave(t *testing.T) {
	svc, db := setup(t)
	for i, l := range []model.LeaveRequest{
		{UserID: "a1", UserType: "STUDENT", FromDate: day("2026-07-01")},
		{UserID: "b2", UserType: "STUDENT", FromDate: day("2026-07-05")},
		{UserID: "z3", UserType: "STUDENT", FromDate: day("2026-07-06")},
		{UserID: "t1", UserType: "TEACHER", FromDate: day("2026-07-02")},
	} {
		l.ID, l.SchoolID, l.ToDate, l.Status = string(rune('a'+i)), "s1", l.FromDate, model.LeaveStatus("PENDING")
		require.NoError(t, db.Create(&l).Error)
	}
	ctx := context.Background()
	got, err := svc.MyLeave(ctx, "s1", me.Caller{UserID: "p1", Role: model.RoleParent}, 50, 0)
	require.NoError(t, err)
	require.Len(t, got, 2, "both children, not z3")
	require.Equal(t, "b2", got[0].UserID, "newest first")
	got, err = svc.MyLeave(ctx, "s1", me.Caller{UserID: "t1", Role: model.RoleTeacher}, 50, 0)
	require.NoError(t, err)
	require.Len(t, got, 1)
	got, err = svc.MyLeave(ctx, "s1", me.Caller{UserID: "a1", Role: model.RoleStudent}, 50, 0)
	require.NoError(t, err)
	require.Len(t, got, 1)
	got, err = svc.MyLeave(ctx, "s2", me.Caller{UserID: "a1", Role: model.RoleStudent}, 50, 0)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestMyChildren(t *testing.T) {
	svc, db := setup(t)
	att := func(id, student, date, status string) {
		require.NoError(t, db.Create(&model.Attendance{ID: id, SchoolID: "s1", StudentID: student, ClassID: "c1",
			Date: day(date), Status: model.AttendanceStatus(status), MarkedBy: "t1"}).Error)
	}
	att("1", "a1", "2026-07-28", "PRESENT")
	att("2", "a1", "2026-07-29", "ABSENT")
	att("3", "a1", "2026-07-30", "HALF_DAY")
	att("4", "a1", "2026-07-31", "LATE")
	att("5", "a1", "2026-05-01", "ABSENT") // older than 30 days
	require.NoError(t, db.Create(&model.FeeItem{ID: "fi", SchoolID: "s1", Name: "Tuition", Amount: 3000}).Error)
	for _, f := range []model.StudentFee{
		{ID: "f1", DueDate: ptrDay("2026-07-10"), AmountDue: 3000, AmountPaid: 1000, Status: "PARTIAL"},
		{ID: "f2", DueDate: ptrDay("2026-10-10"), AmountDue: 3000, Status: "DUE"},
		{ID: "f3", DueDate: ptrDay("2026-04-10"), AmountDue: 3000, AmountPaid: 3000, Status: "PAID"},
	} {
		f.SchoolID, f.StudentUserID, f.FeeItemID = "s1", "a1", "fi"
		require.NoError(t, db.Create(&f).Error)
	}

	got, err := svc.MyChildren(context.Background(), "s1", "p1")
	require.NoError(t, err)
	require.Len(t, got, 2)
	a := got[0]
	require.Equal(t, "a1", a.UserID)
	require.Equal(t, "Asha", a.FirstName)
	require.Equal(t, "c1-A", a.ClassName)
	require.Equal(t, 4.0, a.DaysMarked)
	require.Equal(t, 2.5, a.DaysPresent)
	require.Equal(t, 62.5, *a.AttendancePercent)
	require.Equal(t, 5000.0, a.Fees.Outstanding)
	require.Equal(t, 2000.0, a.Fees.Overdue)
	require.Equal(t, "2026-10-10", a.Fees.NextDueDate.Format("2006-01-02"))
	require.Equal(t, 3000.0, a.Fees.NextDue)
	require.Nil(t, got[1].AttendancePercent, "nothing marked")

	none, err := svc.MyChildren(context.Background(), "s2", "p1")
	require.NoError(t, err)
	require.Empty(t, none)
}

func ptrDay(s string) *time.Time { d := day(s); return &d }

func TestSearchStudents(t *testing.T) {
	svc, _ := setup(t)
	ctx := context.Background()
	principal := me.Caller{UserID: "pr", Role: model.RolePrincipal}
	ids := func(rows []repository.StudentInfo) (out []string) {
		for _, r := range rows {
			out = append(out, r.UserID)
		}
		return out
	}
	got, err := svc.SearchStudents(ctx, "s1", "asha", principal)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"a1", "z3"}, ids(got), "not the other school's Asha")
	got, err = svc.SearchStudents(ctx, "s1", "asha verma", principal)
	require.NoError(t, err)
	require.Equal(t, []string{"a1"}, ids(got))
	got, err = svc.SearchStudents(ctx, "s1", "ADM-b", principal)
	require.NoError(t, err)
	require.Equal(t, []string{"b2"}, ids(got), "admission number")
	got, err = svc.SearchStudents(ctx, "s1", " 7 ", principal)
	require.NoError(t, err)
	require.Equal(t, []string{"b2"}, ids(got), "roll number")
	for _, q := range []string{"a ", "", string(make([]byte, 101))} {
		_, err = svc.SearchStudents(ctx, "s1", q, principal)
		require.Equal(t, "INVALID_PAYLOAD", code(err), "%q", q)
	}
	got, err = svc.SearchStudents(ctx, "s1", "%%", principal)
	require.NoError(t, err)
	require.Empty(t, got, "wildcards are literal")
	got, err = svc.SearchStudents(ctx, "s1", "as", me.Caller{UserID: "t1", Role: model.RoleTeacher})
	require.NoError(t, err)
	require.Equal(t, []string{"a1"}, ids(got), "t1 teaches c1 and c2, not z3's c3")
	got, err = svc.SearchStudents(ctx, "s1", "asha", me.Caller{UserID: "nobody", Role: model.RoleTeacher})
	require.NoError(t, err)
	require.Empty(t, got, "a teacher with no classes finds nobody")
}
