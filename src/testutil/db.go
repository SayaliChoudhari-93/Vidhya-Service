// Package testutil holds helpers shared by tests. It is only imported from
// _test.go files.
//
// Tests run on an in-memory SQLite database by default. Set
// VIDHYA_TEST_DATABASE_URL to a Postgres database that Liquibase has
// migrated (sql/dbchangelog.xml) and every test gets its own copy of it
// instead, so the suite runs against the real production schema:
// constraints, indexes, types and defaults included. CI does this; see
// scripts/test-postgres.sh to do the same locally.
package testutil

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"vidhya-service/src/model"
)

var safeIdent = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,40}$`)

// PostgresURLEnv names the variable that switches tests to Postgres.
const PostgresURLEnv = "VIDHYA_TEST_DATABASE_URL"

// AllModels lists every table the application uses.
func AllModels() []interface{} {
	return []interface{}{
		&model.School{}, &model.User{}, &model.Class{}, &model.Subject{}, &model.ClassSubject{},
		&model.Student{}, &model.Teacher{}, &model.Attendance{}, &model.Exam{}, &model.ExamResult{},
		&model.RefreshToken{}, &model.PasswordResetToken{}, &model.AuditLog{}, &model.IdempotencyKey{},
		&model.ParentStudent{}, &model.AcademicYear{}, &model.Term{}, &model.Holiday{}, &model.TimetableSlot{},
		&model.Homework{}, &model.LeaveRequest{}, &model.Announcement{}, &model.TeacherAttendance{},
		&model.GradingBand{}, &model.ClassPromotion{}, &model.SchoolSettings{}, &model.NotificationOutbox{}, &model.FeeItem{},
		&model.StudentFee{}, &model.ConsentRecord{}, &model.DataRetentionPolicy{}, &model.MFARecoveryCode{},
		&model.FeePolicy{}, &model.FeePlan{}, &model.FeePlanClass{}, &model.FeeConcessionType{},
		&model.StudentConcession{}, &model.FeePayment{}, &model.PaymentAllocation{}, &model.ReceiptCounter{}, &model.ReportCardRemark{},
		&model.CustomRole{}, &model.StaffAssignment{}, &model.StaffAssignmentClass{}, &model.TeacherSubject{}, &model.RolePermissionOverride{},
		&model.Activity{}, &model.ActivityAudience{}, &model.ActivityInCharge{}, &model.ActivityRegistration{},
		&model.StudentSensitiveProfile{}, &model.ParentAccessBlock{},
		&model.PrivacyNotice{}, &model.ConsentHistory{}, &model.DataRequest{}, &model.SecurityIncident{},
		&model.SecurityIncidentStudent{}, &model.AuditSeal{}, &model.FeeApproval{}, &model.ChildProtectionConcern{},
		&model.Meeting{}, &model.MeetingInvite{}, &model.UserNotification{},
		&model.Complaint{}, &model.ComplaintDigest{}, &model.ComplaintMeeting{}, &model.ComplaintMeetingPerson{}, &model.Emergency{}, &model.EmergencyPerson{}, &model.Syllabus{}, &model.LearningCourse{}, &model.LearningVideo{}, &model.LearningEnrolment{}, &model.LearningProgress{}, &model.LearningCertificate{}, &model.ProEnrolment{}, &model.PackageOrder{}, &model.PackagePriceList{}, &model.SchoolPackagePrice{}, &model.PremiumPackage{}, &model.FeeNotice{}, &model.FamilyConcern{}, &model.FamilyConcernMessage{},
		&model.ProfileChangeRequest{},
	}
}

// UsingPostgres reports whether tests run against migrated Postgres.
func UsingPostgres() bool { return os.Getenv(PostgresURLEnv) != "" }

// NewDB returns an empty database with every table: a private copy of the
// Liquibase-migrated Postgres template when VIDHYA_TEST_DATABASE_URL is set,
// else in-memory SQLite created from the models.
func NewDB(t testing.TB) *gorm.DB {
	t.Helper()
	if UsingPostgres() {
		return newPostgresDB(t, os.Getenv(PostgresURLEnv))
	}
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("testutil.NewDB: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("testutil.NewDB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(AllModels()...); err != nil {
		t.Fatalf("testutil.NewDB: migrate: %v", err)
	}
	return db
}

// newPostgresDB creates "<template>_t<random>" from the migrated template
// database, opens it, and drops it when the test ends. The schema is never
// created by GORM here: it is exactly what the changelogs produce.
func newPostgresDB(t testing.TB, rawURL string) *gorm.DB {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil || u.Path == "" || u.Path == "/" {
		t.Fatalf("testutil: %s must be a postgres URL with a database name", PostgresURLEnv)
	}
	template := strings.TrimPrefix(u.Path, "/")
	// Database names cannot be bound as ? parameters, so both names are
	// restricted to plain identifiers before they are put into SQL.
	if !safeIdent.MatchString(template) {
		t.Fatalf("testutil: database name %q must match %s", template, safeIdent)
	}
	maint := *u
	maint.Path = "/postgres"
	admin, err := gorm.Open(postgres.Open(maint.String()), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("testutil: connect to postgres: %v", err)
	}
	adminSQL, _ := admin.DB()
	defer adminSQL.Close()

	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	name := fmt.Sprintf("%s_t%s", template, hex.EncodeToString(buf))
	create := `CREATE DATABASE "` + name + `" TEMPLATE "` + template + `"`
	// Postgres refuses to copy a template while another CREATE DATABASE is
	// copying it, so parallel test packages retry briefly.
	for attempt := 0; ; attempt++ {
		err = admin.Exec(create).Error
		if err == nil || attempt == 50 || !strings.Contains(err.Error(), "being accessed by other users") {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("testutil: %s: %v", create, err)
	}

	dbURL := *u
	dbURL.Path = "/" + name
	db, err := gorm.Open(postgres.Open(dbURL.String()), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("testutil: open %s: %v", name, err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(4)
	t.Cleanup(func() {
		_ = sqlDB.Close()
		a, err := gorm.Open(postgres.Open(maint.String()), &gorm.Config{Logger: logger.Discard})
		if err != nil {
			return
		}
		as, _ := a.DB()
		defer as.Close()
		drop := `DROP DATABASE IF EXISTS "` + name + `" WITH (FORCE)`
		_ = a.Exec(drop).Error
	})
	return db
}
