package retention

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/audit"
	"vidhya-service/src/repository"
	"vidhya-service/src/testutil"
	"vidhya-service/src/util"
)

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

// School s1: principal p1, teacher t1, accountant ac1, students a and b
// (siblings, parent pa) and c (parent pc); school s2: student z.
func setup(t *testing.T) (*Service, *gorm.DB, *time.Time) {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RolePrincipal, "p1")
	testutil.Users(t, db, "s1", model.RoleTeacher, "t1")
	testutil.Users(t, db, "s1", model.RoleAccountant, "ac1")
	testutil.Users(t, db, "s1", model.RoleParent, "pa", "pc")
	testutil.Classes(t, db, "s1", "c1")
	testutil.Classes(t, db, "s2", "c2")
	testutil.Students(t, db, "s1", "c1", "a", "b", "c")
	testutil.Students(t, db, "s2", "c2", "z")
	for _, l := range [][2]string{{"pa", "a"}, {"pa", "b"}} {
		require.NoError(t, db.Create(&model.ParentStudent{ParentUserID: l[0], StudentUserID: l[1], SchoolID: "s1", CreatedAt: time.Now()}).Error)
	}
	require.NoError(t, db.Model(&model.Student{}).Where("user_id = ?", "c").Update("parent_id", "pc").Error)
	require.NoError(t, db.Model(&model.Student{}).Where("user_id IN ?", []string{"a", "b", "c"}).
		Updates(map[string]interface{}{"address": "12 Rajpath", "blood_group": "O+"}).Error)
	require.NoError(t, db.Model(&model.User{}).Where("id IN ?", []string{"a", "pa", "pc", "t1"}).Update("phone", "+919812345678").Error)
	s := NewService(repository.NewRetentionRepository(db), audit.NewRecorder(db))
	now := time.Date(2026, 12, 21, 6, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, db, &now
}

func user(t *testing.T, db *gorm.DB, id string) model.User {
	t.Helper()
	var u model.User
	require.NoError(t, db.Where("id = ?", id).Take(&u).Error)
	return u
}

func student(t *testing.T, db *gorm.DB, id string) model.Student {
	t.Helper()
	var s model.Student
	require.NoError(t, db.Where("user_id = ?", id).Take(&s).Error)
	return s
}

func TestRecordStudentExitValidation(t *testing.T) {
	s, db, _ := setup(t)
	ctx := context.Background()
	for name, c := range map[string]struct {
		id  string
		req ExitRequest
	}{
		"teacher via student route": {"t1", ExitRequest{Reason: "PASSED_OUT"}},
		"staff reason":              {"a", ExitRequest{Reason: "RESIGNED"}},
		"unknown reason":            {"a", ExitRequest{Reason: "RAN_AWAY"}},
		"TC without number":         {"a", ExitRequest{Reason: "TC_ISSUED"}},
		"future date":               {"a", ExitRequest{Reason: "WITHDRAWN", LeftOn: "2026-12-22"}},
		"bad date":                  {"a", ExitRequest{Reason: "WITHDRAWN", LeftOn: "21/12/2026"}},
		"TC number too long":        {"a", ExitRequest{Reason: "TC_ISSUED", TCNumber: string(make([]byte, 51))}},
	} {
		_, err := s.RecordStudentExit(ctx, "s1", c.id, "p1", c.req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	_, err := s.RecordStudentExit(ctx, "s1", "z", "p1", ExitRequest{Reason: "WITHDRAWN"})
	require.Equal(t, "NOT_FOUND", code(err), "another school's student")
	_, err = s.RecordStaffExit(ctx, "s1", "a", "p1", ExitRequest{Reason: "RESIGNED"})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "student via staff route")
	_, err = s.RecordStaffExit(ctx, "s1", "pa", "p1", ExitRequest{Reason: "OTHER"})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "parents leave with their last child")
	_, err = s.RecordStaffExit(ctx, "s1", "t1", "p1", ExitRequest{Reason: "RESIGNED", TCNumber: "X"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))

	l, err := s.RecordStudentExit(ctx, "s1", "a", "p1", ExitRequest{Reason: "tc_issued", TCNumber: " TC/2026/114 ", LeftOn: "2026-04-10"})
	require.NoError(t, err)
	require.Equal(t, "2027-04-10", l.EraseOn.Format("2006-01-02"))
	u := user(t, db, "a")
	require.False(t, u.IsActive, "login off at once")
	require.Equal(t, "TC_ISSUED", u.LeavingReason)
	require.Equal(t, "TC/2026/114", student(t, db, "a").TCNumber)

	// Default date: today in India.
	l, err = s.RecordStaffExit(ctx, "s1", "t1", "p1", ExitRequest{Reason: "RESIGNED"})
	require.NoError(t, err)
	require.Equal(t, "2026-12-21", l.LeftOn.Format("2006-01-02"))

	leavers, err := s.Leavers(ctx, "s1")
	require.NoError(t, err)
	require.Len(t, leavers, 2)
	require.Equal(t, "a", leavers[0].UserID, "earliest first")
	none, err := s.Leavers(ctx, "s2")
	require.NoError(t, err)
	require.Empty(t, none)
}

func TestUndoExit(t *testing.T) {
	s, db, _ := setup(t)
	ctx := context.Background()
	require.Equal(t, "CONFLICT", code(s.UndoExit(ctx, "s1", "a", true)), "nothing recorded")
	_, err := s.RecordStudentExit(ctx, "s1", "a", "p1", ExitRequest{Reason: "TC_ISSUED", TCNumber: "TC-1"})
	require.NoError(t, err)
	require.Equal(t, "NOT_FOUND", code(s.UndoExit(ctx, "s1", "a", false)), "student via staff route")
	require.Equal(t, "NOT_FOUND", code(s.UndoExit(ctx, "s2", "a", true)), "another school")
	require.NoError(t, s.UndoExit(ctx, "s1", "a", true))
	u := user(t, db, "a")
	require.True(t, u.IsActive)
	require.Nil(t, u.LeftOn)
	require.Empty(t, student(t, db, "a").TCNumber)
}

func TestErasureAfterOneYearKeepsAcademicRecord(t *testing.T) {
	s, db, now := setup(t)
	ctx := context.Background()
	// c left 2025-12-21 (exactly a year ago); a left 2025-12-22 (one day short).
	_, err := s.RecordStudentExit(ctx, "s1", "c", "p1", ExitRequest{Reason: "TC_ISSUED", TCNumber: "TC-77", LeftOn: "2025-12-21"})
	require.NoError(t, err)
	_, err = s.RecordStudentExit(ctx, "s1", "a", "p1", ExitRequest{Reason: "WITHDRAWN", LeftOn: "2025-12-22"})
	require.NoError(t, err)
	dob := time.Date(2012, 5, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, db.Model(&model.Student{}).Where("user_id = ?", "c").Update("date_of_birth", dob).Error)
	require.NoError(t, db.Create(&model.StudentSensitiveProfile{StudentUserID: "c", SchoolID: "s1", MedicalNotesEnc: strp("x"),
		CreatedAt: *now, UpdatedAt: *now}).Error)
	require.NoError(t, db.Create(&model.RefreshToken{ID: "rt1", UserID: "pc", TokenHash: "h", ExpiresAt: now.Add(time.Hour), CreatedAt: *now}).Error)
	pcEmail := user(t, db, "pc").Email
	require.NoError(t, db.Create(&model.NotificationOutbox{ID: "n1", Channel: "EMAIL", Recipient: pcEmail, Subject: "Fees", Body: "Dear parent",
		Status: model.OutboxPending, CreatedAt: *now}).Error)
	require.NoError(t, db.Create(&model.LeaveRequest{ID: "lr1", SchoolID: "s1", UserID: "c", UserType: "STUDENT", FromDate: *now, ToDate: *now,
		Reason: "Fever and vomiting", Status: model.LeavePending, CreatedAt: *now}).Error)
	pcID := "pc"
	require.NoError(t, db.Create(&model.DataRequest{ID: "dr1", SchoolID: "s1", RequesterID: &pcID, RequesterRole: "PARENT", SubjectUserID: "c",
		RequestType: model.DataRequestCorrection, Details: "Her date of birth is 2012-05-02", Status: model.DataRequestResolved,
		DueOn: *now, CreatedAt: *now, UpdatedAt: *now, ResolvedAt: now, Resolution: "Corrected from the birth certificate"}).Error)

	res, err := s.Run(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, res.Erased, "c and their only parent pc")
	require.Zero(t, res.Failed)

	c := user(t, db, "c")
	require.NotNil(t, c.PersonalDataErasedAt)
	require.Equal(t, "erased-c@erased.invalid", c.Email)
	require.Empty(t, c.Phone)
	require.Equal(t, util.UnusablePasswordHash, c.PasswordHash)
	require.False(t, c.IsActive)
	require.NotEmpty(t, c.FirstName, "student name stays on the academic record")
	cs := student(t, db, "c")
	require.Empty(t, cs.Address)
	require.Empty(t, cs.BloodGroup)
	require.Nil(t, cs.ParentID)
	require.Equal(t, "TC-77", cs.TCNumber, "TC details stay")
	require.NotEmpty(t, cs.AdmissionNumber)
	require.NotNil(t, cs.DateOfBirth, "date of birth stays: it is on the TC and the admission register")
	var n int64
	db.Model(&model.StudentSensitiveProfile{}).Where("student_user_id = ?", "c").Count(&n)
	require.Zero(t, n, "Aadhaar/category/medical gone")
	var lr model.LeaveRequest
	require.NoError(t, db.Where("id = ?", "lr1").Take(&lr).Error)
	require.Empty(t, lr.Reason)
	var dr model.DataRequest
	require.NoError(t, db.Where("id = ?", "dr1").Take(&dr).Error)
	require.Empty(t, dr.Details, "request text about an erased child is gone")
	require.Empty(t, dr.Resolution)
	require.Equal(t, model.DataRequestResolved, dr.Status, "the record that it was answered stays")

	pc := user(t, db, "pc")
	require.NotNil(t, pc.PersonalDataErasedAt)
	require.Equal(t, "Erased", pc.FirstName)
	require.Empty(t, pc.Phone)
	db.Model(&model.RefreshToken{}).Where("user_id = ?", "pc").Count(&n)
	require.Zero(t, n)
	db.Model(&model.NotificationOutbox{}).Where("recipient = ?", pcEmail).Count(&n)
	require.Zero(t, n, "queued emails to the old address are gone")

	// a is one day short; pa still has b in school.
	require.Nil(t, user(t, db, "a").PersonalDataErasedAt)
	require.Equal(t, "12 Rajpath", student(t, db, "a").Address)

	var audits []model.AuditLog
	require.NoError(t, db.Where("action = ?", ActionPersonalDataErased).Find(&audits).Error)
	require.Len(t, audits, 2)

	// Next day a goes; pa stays (b is still a student).
	*now = now.AddDate(0, 0, 1)
	res, err = s.Run(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, res.Erased)
	require.NotNil(t, user(t, db, "a").PersonalDataErasedAt)
	pa := user(t, db, "pa")
	require.Nil(t, pa.PersonalDataErasedAt, "parent of b keeps the account")
	require.Equal(t, "+919812345678", pa.Phone)
	db.Model(&model.ParentStudent{}).Where("parent_user_id = ?", "pa").Count(&n)
	require.Equal(t, int64(1), n, "only the link to a is gone")

	// Running again changes nothing; undo is refused once erased.
	res, err = s.Run(ctx)
	require.NoError(t, err)
	require.Zero(t, res.Erased)
	require.Equal(t, "CONFLICT", code(s.UndoExit(ctx, "s1", "c", true)))
	_, err = s.RecordStudentExit(ctx, "s1", "c", "p1", ExitRequest{Reason: "WITHDRAWN"})
	require.Equal(t, "CONFLICT", code(err))
}

func TestStaffErasureKeepsNameAndEndsCustomRoles(t *testing.T) {
	s, db, now := setup(t)
	ctx := context.Background()
	require.NoError(t, db.Create(&model.CustomRole{ID: "cr1", SchoolID: "s1", Name: "Clerk", CreatedAt: *now, UpdatedAt: *now}).Error)
	require.NoError(t, db.Create(&model.StaffAssignment{ID: "as1", SchoolID: "s1", UserID: "ac1", CustomRoleID: "cr1", ValidFrom: *now, CreatedAt: *now}).Error)
	_, err := s.RecordStaffExit(ctx, "s1", "ac1", "p1", ExitRequest{Reason: "RETIRED", LeftOn: "2025-11-30"})
	require.NoError(t, err)
	var as model.StaffAssignment
	require.NoError(t, db.Where("id = ?", "as1").Take(&as).Error)
	require.NotNil(t, as.RevokedAt, "custom roles end on the last day")

	_, err = s.Run(ctx)
	require.NoError(t, err)
	u := user(t, db, "ac1")
	require.NotNil(t, u.PersonalDataErasedAt)
	require.NotEqual(t, "Erased", u.FirstName, "staff name stays")
	var n int64
	db.Model(&model.StaffAssignment{}).Where("user_id = ?", "ac1").Count(&n)
	require.Zero(t, n)
}

func TestAuditLogsKeptForPolicyYears(t *testing.T) {
	s, db, now := setup(t)
	ctx := context.Background()
	s1, s2 := "s1", "s2"
	mk := func(id string, school *string, age time.Duration) {
		require.NoError(t, db.Create(&model.AuditLog{ID: id, SchoolID: school, Action: "X", EntityType: "x", Outcome: "SUCCESS",
			CreatedAt: now.Add(-age)}).Error)
	}
	day := 24 * time.Hour
	mk("s1-old", &s1, 3*366*day)   // older than the default 3 years
	mk("s1-new", &s1, 2*365*day)   // kept
	mk("s2-2y", &s2, 2*365*day)    // s2 keeps only 1 year
	mk("s2-new", &s2, 100*day)     // kept
	mk("plat-old", nil, 4*365*day) // platform rows: 3 years
	require.NoError(t, db.Create(&model.DataRetentionPolicy{SchoolID: "s2", AttendanceYears: 7, ExamResultsYears: 7, AuditLogYears: 1, UpdatedAt: *now}).Error)

	res, err := s.Run(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(3), res.AuditRowsDeleted)
	var left []string
	require.NoError(t, db.Model(&model.AuditLog{}).Order("id").Pluck("id", &left).Error)
	require.Equal(t, []string{"s1-new", "s2-new"}, left)
}

func strp(s string) *string { return &s }
