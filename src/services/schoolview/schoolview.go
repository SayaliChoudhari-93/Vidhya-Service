// Package schoolview holds the school-wide views the office works from:
// the timetable across every division, the exam calendar, a division's
// monthly attendance register and month-by-month trends. It also edits and
// deletes single timetable periods.
//
// Why: the office plans the week and the term for the whole school, not one
// division at a time; the monthly register is the paper record schools keep
// (and inspectors ask for); trends show whether attendance and collections
// are slipping before the term ends.
package schoolview

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// Service implements the views.
type Service struct {
	db  *gorm.DB
	now func() time.Time
}

// NewService creates a schoolview Service.
func NewService(db *gorm.DB) *Service { return &Service{db: db, now: time.Now} }

const classLabel = "c.name || CASE WHEN c.section IS NULL OR c.section = '' THEN '' ELSE '-' || c.section END"

// --- timetable ---

// SlotUpdate changes one period. Omitted fields keep their value; send
// teacherId "" to clear the teacher.
type SlotUpdate struct {
	DayOfWeek    *int    `json:"dayOfWeek,omitempty"`
	PeriodNumber *int    `json:"periodNumber,omitempty"`
	SubjectID    *string `json:"subjectId,omitempty"`
	TeacherID    *string `json:"teacherId,omitempty"`
	StartTime    *string `json:"startTime,omitempty"`
	EndTime      *string `json:"endTime,omitempty"`
}

func (s *Service) slot(ctx context.Context, schoolID, id string) (*model.TimetableSlot, error) {
	var slot model.TimetableSlot
	err := s.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).First(&slot).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "timetable period not found")
	}
	if err != nil {
		return nil, fmt.Errorf("schoolview.slot: %w", err)
	}
	return &slot, nil
}

// UpdateSlot changes one period of the school's timetable.
func (s *Service) UpdateSlot(ctx context.Context, schoolID, id string, req SlotUpdate) (*model.TimetableSlot, error) {
	slot, err := s.slot(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if req.DayOfWeek != nil {
		slot.DayOfWeek = *req.DayOfWeek
	}
	if req.PeriodNumber != nil {
		slot.PeriodNumber = *req.PeriodNumber
	}
	if req.SubjectID != nil {
		slot.SubjectID = *req.SubjectID
	}
	if req.TeacherID != nil {
		if *req.TeacherID == "" {
			slot.TeacherID = nil
		} else {
			t := *req.TeacherID
			slot.TeacherID = &t
		}
	}
	if req.StartTime != nil {
		slot.StartTime = *req.StartTime
	}
	if req.EndTime != nil {
		slot.EndTime = *req.EndTime
	}
	if slot.DayOfWeek < 0 || slot.DayOfWeek > 6 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "dayOfWeek must be 0 (Sunday) to 6 (Saturday)")
	}
	if slot.PeriodNumber < 1 || slot.PeriodNumber > 20 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "periodNumber must be 1 to 20")
	}
	if slot.SubjectID == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "subjectId cannot be empty")
	}
	for _, t := range []string{slot.StartTime, slot.EndTime} {
		if t == "" {
			continue
		}
		if _, err := time.Parse("15:04", t); err != nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "startTime and endTime must be HH:MM (24-hour)")
		}
	}
	if slot.StartTime != "" && slot.EndTime != "" && slot.EndTime <= slot.StartTime {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "endTime must be after startTime")
	}
	if err := repository.RequireExpert(ctx, s.db, slot.TeacherID, slot.SubjectID); err != nil {
		return nil, err
	}
	var clash int64
	if err := s.db.WithContext(ctx).Model(&model.TimetableSlot{}).
		Where("class_id = ? AND day_of_week = ? AND period_number = ? AND id <> ?", slot.ClassID, slot.DayOfWeek, slot.PeriodNumber, slot.ID).
		Count(&clash).Error; err != nil {
		return nil, fmt.Errorf("schoolview.UpdateSlot: %w", err)
	}
	if clash > 0 {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this division already has a lesson in that period")
	}
	if err := s.db.WithContext(ctx).Model(&model.TimetableSlot{}).Where("id = ? AND school_id = ?", slot.ID, schoolID).
		Updates(map[string]interface{}{"day_of_week": slot.DayOfWeek, "period_number": slot.PeriodNumber, "subject_id": slot.SubjectID,
			"teacher_id": slot.TeacherID, "start_time": slot.StartTime, "end_time": slot.EndTime}).Error; err != nil {
		return nil, fmt.Errorf("schoolview.UpdateSlot: %w", err)
	}
	return slot, nil
}

// DeleteSlot removes one period.
func (s *Service) DeleteSlot(ctx context.Context, schoolID, id string) error {
	res := s.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&model.TimetableSlot{})
	if res.Error != nil {
		return fmt.Errorf("schoolview.DeleteSlot: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return apperrors.WithMessage(apperrors.ErrNotFound, "timetable period not found")
	}
	return nil
}

// SlotView is a period with the names a timetable shows.
type SlotView struct {
	model.TimetableSlot
	ClassName   string `json:"className"`
	SubjectName string `json:"subjectName"`
	TeacherName string `json:"teacherName,omitempty"`
}

// SchoolTimetable lists every division's periods, optionally for one day
// (0-6, -1 for all) or one teacher.
func (s *Service) SchoolTimetable(ctx context.Context, schoolID string, day int, teacherID string) ([]SlotView, error) {
	q := s.db.WithContext(ctx).Table("timetable_slots t").
		Select("t.*, "+classLabel+" AS class_name, COALESCE(sub.name, '') AS subject_name, "+
			"COALESCE(TRIM(u.first_name || ' ' || u.last_name), '') AS teacher_name").
		Joins("JOIN classes c ON c.id = t.class_id").
		Joins("LEFT JOIN subjects sub ON sub.id = t.subject_id").
		Joins("LEFT JOIN users u ON u.id = t.teacher_id").
		Where("t.school_id = ?", schoolID)
	if day >= 0 {
		q = q.Where("t.day_of_week = ?", day)
	}
	if teacherID != "" {
		q = q.Where("t.teacher_id = ?", teacherID)
	}
	var rows []SlotView
	if err := q.Order("t.day_of_week, t.period_number, c.grade_level, c.name, c.section").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("schoolview.SchoolTimetable: %w", err)
	}
	if rows == nil {
		rows = []SlotView{}
	}
	return rows, nil
}

// --- exams ---

// ExamView is an exam with its division and subject names.
type ExamView struct {
	model.Exam
	ClassName   string `json:"className"`
	SubjectName string `json:"subjectName"`
}

// ParseDate reads a YYYY-MM-DD query value; empty gives the zero time.
func ParseDate(name, v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return time.Time{}, apperrors.WithMessage(apperrors.ErrInvalidPayload, name+" must be YYYY-MM-DD")
	}
	return t, nil
}

// SchoolExams lists the school's exams between from and to (inclusive,
// either open), optionally for one division.
func (s *Service) SchoolExams(ctx context.Context, schoolID string, from, to time.Time, classID string, limit, offset int) ([]ExamView, error) {
	if !from.IsZero() && !to.IsZero() && to.Before(from) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "to must not be before from")
	}
	q := s.db.WithContext(ctx).Table("exams e").
		Select("e.*, "+classLabel+" AS class_name, COALESCE(sub.name, '') AS subject_name").
		Joins("JOIN classes c ON c.id = e.class_id").
		Joins("LEFT JOIN subjects sub ON sub.id = e.subject_id").
		Where("e.school_id = ?", schoolID)
	if !from.IsZero() {
		q = q.Where("e.exam_date >= ?", from)
	}
	if !to.IsZero() {
		q = q.Where("e.exam_date < ?", to.AddDate(0, 0, 1))
	}
	if classID != "" {
		q = q.Where("e.class_id = ?", classID)
	}
	var rows []ExamView
	if err := q.Order("e.exam_date, c.grade_level, c.name, c.section").Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("schoolview.SchoolExams: %w", err)
	}
	if rows == nil {
		rows = []ExamView{}
	}
	return rows, nil
}

// --- monthly register ---

// RegisterRow is one student's month.
type RegisterRow struct {
	StudentID       string `json:"studentId"`
	Name            string `json:"name"`
	AdmissionNumber string `json:"admissionNumber,omitempty"`
	RollNumber      string `json:"rollNumber,omitempty"`
	// Days maps the day of the month ("1".."31") to the status marked.
	Days    map[string]model.AttendanceStatus `json:"days"`
	Present int                               `json:"present"`
	Absent  int                               `json:"absent"`
	Late    int                               `json:"late"`
	HalfDay int                               `json:"halfDay"`
	Leave   int                               `json:"leave"`
}

// Register is a division's attendance for one month.
type Register struct {
	ClassID     string        `json:"classId"`
	Month       string        `json:"month"`
	DaysInMonth int           `json:"daysInMonth"`
	MarkedDays  []int         `json:"markedDays"`
	Students    []RegisterRow `json:"students"`
}

// MonthlyRegister builds a division's daily attendance register for a
// month (YYYY-MM): one row per student now in the division.
func (s *Service) MonthlyRegister(ctx context.Context, schoolID, classID, month string) (*Register, error) {
	start, err := time.Parse("2006-01", month)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "month must be YYYY-MM")
	}
	end := start.AddDate(0, 1, 0)
	var students []struct{ UserID, FirstName, LastName, AdmissionNumber, RollNumber string }
	if err := s.db.WithContext(ctx).Table("students st").
		Select("st.user_id, u.first_name, u.last_name, st.admission_number, COALESCE(st.roll_number, '') AS roll_number").
		Joins("JOIN users u ON u.id = st.user_id").
		Where("st.school_id = ? AND st.class_id = ? AND u.deleted_at IS NULL", schoolID, classID).
		Order("st.roll_number, u.first_name").Scan(&students).Error; err != nil {
		return nil, fmt.Errorf("schoolview.MonthlyRegister: %w", err)
	}
	var marks []model.Attendance
	if err := s.db.WithContext(ctx).Select("student_id, date, status").
		Where("school_id = ? AND class_id = ? AND subject_id IS NULL AND date >= ? AND date < ?", schoolID, classID, start, end).
		Find(&marks).Error; err != nil {
		return nil, fmt.Errorf("schoolview.MonthlyRegister: %w", err)
	}
	rows := make([]RegisterRow, len(students))
	idx := map[string]int{}
	for i, st := range students {
		rows[i] = RegisterRow{StudentID: st.UserID, Name: strings.TrimSpace(st.FirstName + " " + st.LastName),
			AdmissionNumber: st.AdmissionNumber, RollNumber: st.RollNumber, Days: map[string]model.AttendanceStatus{}}
		idx[st.UserID] = i
	}
	marked := map[int]bool{}
	for _, m := range marks {
		i, ok := idx[m.StudentID]
		if !ok {
			continue // moved out of the division since
		}
		day := m.Date.Day()
		marked[day] = true
		row := &rows[i]
		row.Days[fmt.Sprint(day)] = m.Status
		switch m.Status {
		case model.AttendancePresent:
			row.Present++
		case model.AttendanceAbsent:
			row.Absent++
		case model.AttendanceLate:
			row.Late++
		case model.AttendanceHalfDay:
			row.HalfDay++
		case model.AttendanceLeave:
			row.Leave++
		}
	}
	days := end.AddDate(0, 0, -1).Day()
	out := &Register{ClassID: classID, Month: start.Format("2006-01"), DaysInMonth: days, MarkedDays: []int{}, Students: rows}
	for d := 1; d <= days; d++ {
		if marked[d] {
			out.MarkedDays = append(out.MarkedDays, d)
		}
	}
	return out, nil
}

// --- trends ---

// MonthTrend is one month of the school's figures.
type MonthTrend struct {
	Month string `json:"month"`
	// AttendancePercent counts PRESENT, LATE and HALF_DAY as attended; nil
	// when nothing was marked that month.
	AttendancePercent *float64 `json:"attendancePercent"`
	AttendanceMarks   int64    `json:"attendanceMarks"`
	FeesCollected     float64  `json:"feesCollected"`
	Payments          int64    `json:"payments"`
}

// Trends returns the last `months` months (1-12), oldest first, ending with
// the current month.
func (s *Service) Trends(ctx context.Context, schoolID string, months int) ([]MonthTrend, error) {
	if months < 1 || months > 12 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "months must be 1 to 12")
	}
	now := s.now().UTC()
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -(months - 1), 0)
	out := make([]MonthTrend, 0, months)
	for i := 0; i < months; i++ {
		start := first.AddDate(0, i, 0)
		end := start.AddDate(0, 1, 0)
		t := MonthTrend{Month: start.Format("2006-01")}
		var att struct{ Total, Attended int64 }
		if err := s.db.WithContext(ctx).Model(&model.Attendance{}).
			Select("COUNT(*) AS total, COALESCE(SUM(CASE WHEN status NOT IN (?, ?) THEN 1 ELSE 0 END), 0) AS attended", model.AttendanceAbsent, model.AttendanceLeave).
			Where("school_id = ? AND subject_id IS NULL AND date >= ? AND date < ?", schoolID, start, end).
			Scan(&att).Error; err != nil {
			return nil, fmt.Errorf("schoolview.Trends: %w", err)
		}
		t.AttendanceMarks = att.Total
		if att.Total > 0 {
			p := float64(int(float64(att.Attended)*1000/float64(att.Total))) / 10
			t.AttendancePercent = &p
		}
		var fee struct {
			Total float64
			N     int64
		}
		if err := s.db.WithContext(ctx).Model(&model.FeePayment{}).
			Select("COALESCE(SUM(amount), 0) AS total, COUNT(*) AS n").
			Where("school_id = ? AND status <> ? AND paid_on >= ? AND paid_on < ?", schoolID, model.PaymentReversed, start, end).
			Scan(&fee).Error; err != nil {
			return nil, fmt.Errorf("schoolview.Trends: %w", err)
		}
		t.FeesCollected, t.Payments = fee.Total, fee.N
		out = append(out, t)
	}
	return out, nil
}
