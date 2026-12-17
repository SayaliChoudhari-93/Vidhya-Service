package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// AlertsRepository runs the read-only queries behind school alerts and
// platform health.
type AlertsRepository struct {
	db *gorm.DB
}

// NewAlertsRepository creates an AlertsRepository.
func NewAlertsRepository(db *gorm.DB) *AlertsRepository {
	return &AlertsRepository{db: db}
}

// ClassRef names a class.
type ClassRef struct {
	ClassID   string `json:"classId"`
	ClassName string `json:"className"`
}

const classNameSQL = "COALESCE(c.name, '') || CASE WHEN c.section IS NULL OR c.section = '' THEN '' ELSE '-' || c.section END"

// IsHoliday reports whether the school has a holiday on the day.
func (r *AlertsRepository) IsHoliday(ctx context.Context, schoolID string, day time.Time) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.Holiday{}).
		Where("school_id = ? AND date BETWEEN ? AND ?", schoolID, day, day).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("AlertsRepository.IsHoliday: %w", err)
	}
	return n > 0, nil
}

// ClassesWithoutAttendance lists classes that have active students but no
// daily (non-subject) attendance marked on the day.
func (r *AlertsRepository) ClassesWithoutAttendance(ctx context.Context, schoolID string, day time.Time) ([]ClassRef, error) {
	out := []ClassRef{}
	err := r.db.WithContext(ctx).Table("classes c").
		Select("c.id AS class_id, "+classNameSQL+" AS class_name").
		Where("c.school_id = ?", schoolID).
		Where(`EXISTS (SELECT 1 FROM students s JOIN users u ON u.id = s.user_id
		               WHERE s.class_id = c.id AND u.is_active = ?)`, true).
		Where(`NOT EXISTS (SELECT 1 FROM attendance a
		                   WHERE a.class_id = c.id AND a.subject_id IS NULL AND a.date BETWEEN ? AND ?)`, day, day).
		Order("c.name, c.section").Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("AlertsRepository.ClassesWithoutAttendance: %w", err)
	}
	return out, nil
}

// DayMark is one student's daily attendance mark.
type DayMark struct {
	StudentID string
	Date      time.Time
	Status    model.AttendanceStatus
}

// DailyMarks returns daily attendance marks of active students between two
// days, newest first per student.
func (r *AlertsRepository) DailyMarks(ctx context.Context, schoolID string, from, to time.Time) ([]DayMark, error) {
	var out []DayMark
	err := r.db.WithContext(ctx).Table("attendance a").
		Select("a.student_id, a.date, a.status").
		Joins("JOIN users u ON u.id = a.student_id").
		Where("a.school_id = ? AND a.subject_id IS NULL AND a.date BETWEEN ? AND ? AND u.is_active = ?", schoolID, from, to, true).
		Order("a.student_id, a.date DESC").Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("AlertsRepository.DailyMarks: %w", err)
	}
	return out, nil
}

// AttendanceTotals is one student's marked and present days in a range.
type AttendanceTotals struct {
	StudentID string
	Marked    float64
	Present   float64
}

// AttendanceTotalsFor counts daily attendance of active students in a range;
// a half day counts as half present.
func (r *AlertsRepository) AttendanceTotalsFor(ctx context.Context, schoolID string, from, to time.Time) ([]AttendanceTotals, error) {
	var out []AttendanceTotals
	err := r.db.WithContext(ctx).Table("attendance a").
		Select(`a.student_id, COUNT(DISTINCT a.date) AS marked,
		        SUM(CASE WHEN a.status IN ('PRESENT','LATE') THEN 1 WHEN a.status = 'HALF_DAY' THEN 0.5 ELSE 0 END) AS present`).
		Joins("JOIN users u ON u.id = a.student_id").
		Where("a.school_id = ? AND a.subject_id IS NULL AND a.date BETWEEN ? AND ? AND u.is_active = ?", schoolID, from, to, true).
		Group("a.student_id").Order("a.student_id").Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("AlertsRepository.AttendanceTotalsFor: %w", err)
	}
	return out, nil
}

// YearStart returns the start of the school's academic year that contains
// the day, or nil when no year does.
func (r *AlertsRepository) YearStart(ctx context.Context, schoolID string, day time.Time) (*time.Time, error) {
	var ys []model.AcademicYear
	err := r.db.WithContext(ctx).Where("school_id = ? AND start_date <= ? AND end_date >= ?", schoolID, day, day).
		Order("start_date DESC").Limit(1).Find(&ys).Error
	if err != nil {
		return nil, fmt.Errorf("AlertsRepository.YearStart: %w", err)
	}
	if len(ys) == 0 {
		return nil, nil
	}
	return &ys[0].StartDate, nil
}

// PendingExam is an exam whose results are incomplete or unpublished.
type PendingExam struct {
	ExamID    string    `json:"examId"`
	Name      string    `json:"name"`
	ClassName string    `json:"className"`
	ExamDate  time.Time `json:"examDate"`
	Students  int       `json:"students"`
	Results   int       `json:"results"`
	Published bool      `json:"published"`
}

// PendingExams lists exams held between from and to whose marks are not all
// entered or not yet published.
func (r *AlertsRepository) PendingExams(ctx context.Context, schoolID string, from, to time.Time) ([]PendingExam, error) {
	out := []PendingExam{}
	err := r.db.WithContext(ctx).Table("exams e").
		Select(`e.id AS exam_id, e.name, `+classNameSQL+` AS class_name, e.exam_date,
		        (SELECT COUNT(*) FROM students s JOIN users u ON u.id = s.user_id
		          WHERE s.class_id = e.class_id AND u.is_active = ?) AS students,
		        (SELECT COUNT(*) FROM exam_results x WHERE x.exam_id = e.id) AS results,
		        (e.published_at IS NOT NULL) AS published`, true).
		Joins("LEFT JOIN classes c ON c.id = e.class_id").
		Where("e.school_id = ? AND e.exam_date BETWEEN ? AND ?", schoolID, from, to).
		Order("e.exam_date, e.name").Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("AlertsRepository.PendingExams: %w", err)
	}
	pending := out[:0]
	for _, e := range out {
		if !e.Published || e.Results < e.Students {
			pending = append(pending, e)
		}
	}
	return pending, nil
}

// OutboxCount counts a school's (or, with schoolID "", all) outbox messages
// in a status created since a time.
func (r *AlertsRepository) OutboxCount(ctx context.Context, schoolID, status string, since time.Time) (int64, error) {
	var n int64
	q := r.db.WithContext(ctx).Model(&model.NotificationOutbox{}).Where("status = ? AND created_at >= ?", status, since)
	if schoolID != "" {
		q = q.Where("school_id = ?", schoolID)
	}
	if err := q.Count(&n).Error; err != nil {
		return 0, fmt.Errorf("AlertsRepository.OutboxCount: %w", err)
	}
	return n, nil
}

// OldestPending returns when the oldest pending outbox message was queued.
func (r *AlertsRepository) OldestPending(ctx context.Context) (*time.Time, error) {
	var rows []model.NotificationOutbox
	err := r.db.WithContext(ctx).Select("id", "created_at").Where("status = ?", model.OutboxPending).
		Order("created_at").Limit(1).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("AlertsRepository.OldestPending: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0].CreatedAt, nil
}

// LockedAccounts counts users locked out by failed sign-ins at the time.
func (r *AlertsRepository) LockedAccounts(ctx context.Context, at time.Time) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.User{}).Where("locked_until > ?", at).Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("AlertsRepository.LockedAccounts: %w", err)
	}
	return n, nil
}

// ActiveSchools counts active schools.
func (r *AlertsRepository) ActiveSchools(ctx context.Context) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.School{}).Where("is_active = ?", true).Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("AlertsRepository.ActiveSchools: %w", err)
	}
	return n, nil
}
