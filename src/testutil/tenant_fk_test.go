package testutil_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
	"vidhya-service/src/testutil"
)

// Changelog 021: even a write that bypasses every check in the app cannot
// link a row of one school to a class, student, subject or user of another.
func TestDatabaseRefusesCrossSchoolLinks(t *testing.T) {
	requirePostgres(t)
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "sa", "sb")
	testutil.Classes(t, db, "sa", "ca")
	testutil.Classes(t, db, "sb", "cb")
	testutil.Subjects(t, db, "sb", "subb")
	testutil.Users(t, db, "sb", model.RoleTeacher, "tb")
	testutil.Students(t, db, "sa", "ca", "sta")
	testutil.Users(t, db, "sa", model.RolePrincipal, "pa")

	bad := map[string]string{
		"student moved into another school's class": `UPDATE students SET class_id = 'cb' WHERE user_id = 'sta'`,
		"class teacher from another school":         `UPDATE classes SET class_teacher_id = 'tb' WHERE id = 'ca'`,
		"attendance in another school's class": `INSERT INTO attendance (id, school_id, student_id, class_id, date, status, marked_by)
			VALUES ('a1', 'sa', 'sta', 'cb', '2026-07-01', 'PRESENT', 'pa')`,
		"attendance filed under another school": `INSERT INTO attendance (id, school_id, student_id, class_id, date, status, marked_by)
			VALUES ('a2', 'sb', 'sta', 'cb', '2026-07-01', 'PRESENT', 'pa')`,
		"exam with another school's subject": `INSERT INTO exams (id, school_id, class_id, subject_id, name, exam_type, exam_date, max_marks, created_by)
			VALUES ('e1', 'sa', 'ca', 'subb', 'Unit 1', 'UNIT_TEST', '2026-07-10', 100, 'pa')`,
	}
	for what, sql := range bad {
		err := db.Exec(sql).Error
		require.Error(t, err, what)
		require.Contains(t, err.Error(), "23503", what)
	}

	// Ordinary deletes behave as before: deleting a class empties the
	// student's class (SET NULL), deleting the teacher empties class_teacher_id.
	testutil.Users(t, db, "sa", model.RoleTeacher, "ta")
	require.NoError(t, db.Exec(`UPDATE classes SET class_teacher_id = 'ta' WHERE id = 'ca'`).Error)
	require.NoError(t, db.Exec(`DELETE FROM users WHERE id = 'ta'`).Error)
	require.NoError(t, db.Exec(`DELETE FROM classes WHERE id = 'ca'`).Error)
	var classID *string
	require.NoError(t, db.Raw(`SELECT class_id FROM students WHERE user_id = 'sta'`).Scan(&classID).Error)
	require.Nil(t, classID)
	// And a whole school can still be removed in one statement.
	require.NoError(t, db.Exec(`DELETE FROM schools WHERE id = 'sa'`).Error)
}
