package testutil

import (
	"testing"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// The helpers below insert the minimum rows that foreign keys need, so a
// service test can refer to "school s1" or "student st1" on Postgres as well
// as on SQLite. IDs are whatever the test passes.

func create(t testing.TB, db *gorm.DB, row interface{}) {
	t.Helper()
	if err := db.Create(row).Error; err != nil {
		t.Fatalf("testutil: seed %T: %v", row, err)
	}
}

// Schools creates active schools whose name and code are their id.
func Schools(t testing.TB, db *gorm.DB, ids ...string) {
	t.Helper()
	for _, id := range ids {
		create(t, db, &model.School{ID: id, Name: id, Code: id, IsActive: true})
	}
}

// Users creates active users of one role in a school (nil school for ADMIN).
func Users(t testing.TB, db *gorm.DB, schoolID string, role model.Role, ids ...string) {
	t.Helper()
	for _, id := range ids {
		u := &model.User{ID: id, Role: role, FirstName: "Test", LastName: id,
			Email: id + "@seed.test", Phone: "+919800000000", IsActive: true}
		if schoolID != "" {
			sid := schoolID
			u.SchoolID = &sid
		}
		create(t, db, u)
	}
}

// Students creates student users with their students row in a class.
func Students(t testing.TB, db *gorm.DB, schoolID, classID string, ids ...string) {
	t.Helper()
	Users(t, db, schoolID, model.RoleStudent, ids...)
	for _, id := range ids {
		s := &model.Student{UserID: id, SchoolID: schoolID, AdmissionNumber: "ADM-" + id}
		if classID != "" {
			cid := classID
			s.ClassID = &cid
		}
		create(t, db, s)
	}
}

// Classes creates classes in a school.
func Classes(t testing.TB, db *gorm.DB, schoolID string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		create(t, db, &model.Class{ID: id, SchoolID: schoolID, Name: id, Section: "A", AcademicYear: "2026-27"})
	}
}

// Subjects creates subjects in a school.
func Subjects(t testing.TB, db *gorm.DB, schoolID string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		create(t, db, &model.Subject{ID: id, SchoolID: schoolID, Name: id})
	}
}
