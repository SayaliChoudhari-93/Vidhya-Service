package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// MeRepository answers "my ..." questions for the signed-in user and the
// student search. Every query is limited to one school.
type MeRepository struct {
	db *gorm.DB
}

// NewMeRepository creates a MeRepository.
func NewMeRepository(db *gorm.DB) *MeRepository { return &MeRepository{db: db} }

// TaughtClassRow is one class a teacher teaches, with one subject (empty
// when the teacher is only the class teacher).
type TaughtClassRow struct {
	ClassID        string
	ClassName      string
	Section        string
	IsClassTeacher bool
	SubjectID      string
	SubjectName    string
}

// TaughtClasses lists the classes where the teacher is class teacher or
// teaches a subject.
func (r *MeRepository) TaughtClasses(ctx context.Context, schoolID, teacherID string) ([]TaughtClassRow, error) {
	var rows []TaughtClassRow
	err := r.db.WithContext(ctx).Raw(`
SELECT c.id AS class_id, c.name AS class_name, c.section, COALESCE(c.class_teacher_id = ?, FALSE) AS is_class_teacher,
       COALESCE(s.id, '') AS subject_id, COALESCE(s.name, '') AS subject_name
FROM classes c
LEFT JOIN class_subjects cs ON cs.class_id = c.id AND cs.teacher_id = ?
LEFT JOIN subjects s ON s.id = cs.subject_id
WHERE c.school_id = ? AND (c.class_teacher_id = ? OR cs.id IS NOT NULL)
ORDER BY c.name, c.section, s.name`, teacherID, teacherID, schoolID, teacherID).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("MeRepository.TaughtClasses: %w", err)
	}
	return rows, nil
}

// MySlot is a timetable period with class and subject names.
type MySlot struct {
	model.TimetableSlot
	ClassName   string `json:"className"`
	SubjectName string `json:"subjectName"`
}

// TeacherTimetable lists the teacher's periods for the week.
func (r *MeRepository) TeacherTimetable(ctx context.Context, schoolID, teacherID string) ([]MySlot, error) {
	var rows []MySlot
	err := r.db.WithContext(ctx).Table("timetable_slots t").
		Select("t.*, c.name || '-' || c.section AS class_name, COALESCE(s.name, '') AS subject_name").
		Joins("JOIN classes c ON c.id = t.class_id").
		Joins("LEFT JOIN subjects s ON s.id = t.subject_id").
		Where("t.school_id = ? AND t.teacher_id = ?", schoolID, teacherID).
		Order("t.day_of_week, t.period_number").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("MeRepository.TeacherTimetable: %w", err)
	}
	return rows, nil
}

// LeaveOf lists leave requests for the given users of a school, newest first.
func (r *MeRepository) LeaveOf(ctx context.Context, schoolID string, userIDs []string, limit, offset int) ([]model.LeaveRequest, error) {
	var rows []model.LeaveRequest
	err := r.db.WithContext(ctx).Where("school_id = ? AND user_id IN ?", schoolID, userIDs).
		Order("from_date DESC, created_at DESC").Limit(limit).Offset(offset).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("MeRepository.LeaveOf: %w", err)
	}
	return rows, nil
}

// ChildIDs lists the students linked to a parent in a school.
func (r *MeRepository) ChildIDs(ctx context.Context, schoolID, parentID string) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).Model(&model.ParentStudent{}).
		Where("school_id = ? AND parent_user_id = ?", schoolID, parentID).
		Where("NOT EXISTS (SELECT 1 FROM parent_access_blocks b WHERE b.parent_user_id = parent_students.parent_user_id "+
			"AND b.student_user_id = parent_students.student_user_id AND b.lifted_at IS NULL)").
		Order("student_user_id").Pluck("student_user_id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("MeRepository.ChildIDs: %w", err)
	}
	return ids, nil
}

// AttendanceCounts returns, per student, the days marked and the days
// present (PRESENT, LATE; HALF_DAY counts as half) between two dates.
func (r *MeRepository) AttendanceCounts(ctx context.Context, schoolID string, students []string, from, to time.Time) (map[string][2]float64, error) {
	var rows []struct {
		StudentID string
		Marked    float64
		Present   float64
	}
	err := r.db.WithContext(ctx).Model(&model.Attendance{}).
		Select(`student_id, COUNT(DISTINCT date) AS marked,
		        SUM(CASE WHEN status IN ('PRESENT','LATE') THEN 1 WHEN status = 'HALF_DAY' THEN 0.5 ELSE 0 END) AS present`).
		Where("school_id = ? AND student_id IN ? AND date BETWEEN ? AND ? AND subject_id IS NULL", schoolID, students, from, to).
		Group("student_id").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("MeRepository.AttendanceCounts: %w", err)
	}
	out := map[string][2]float64{}
	for _, r := range rows {
		out[r.StudentID] = [2]float64{r.Marked, r.Present}
	}
	return out, nil
}

// SearchStudents finds students of a school by name, admission number or
// roll number. classIDs, when not nil, limits the search to those classes.
func (r *MeRepository) SearchStudents(ctx context.Context, schoolID, q string, classIDs []string, limit int) ([]StudentInfo, error) {
	like := "%" + escapeLike(strings.ToLower(q)) + "%"
	tx := r.db.WithContext(ctx).Table("students s").
		Select("s.user_id, u.first_name, u.last_name, s.admission_number, s.class_id, "+
			"COALESCE(c.name, '') || CASE WHEN c.section IS NULL OR c.section = '' THEN '' ELSE '-' || c.section END AS class_name").
		Joins("JOIN users u ON u.id = s.user_id").
		Joins("LEFT JOIN classes c ON c.id = s.class_id").
		Where("s.school_id = ? AND u.is_active = ?", schoolID, true).
		Where(`(LOWER(u.first_name) LIKE ? ESCAPE '\' OR LOWER(u.last_name) LIKE ? ESCAPE '\'
		       OR LOWER(u.first_name || ' ' || u.last_name) LIKE ? ESCAPE '\'
		       OR LOWER(s.admission_number) LIKE ? ESCAPE '\' OR LOWER(s.roll_number) = ?)`, like, like, like, like, strings.ToLower(q))
	if classIDs != nil {
		tx = tx.Where("s.class_id IN ?", append(classIDs, ""))
	}
	var rows []StudentInfo
	if err := tx.Order("u.first_name, u.last_name").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("MeRepository.SearchStudents: %w", err)
	}
	return rows, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
