// Package attendance implements marking and retrieving student attendance.
package attendance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// MarkRequest is the payload for POST /attendance - marks (or corrects) one
// student's attendance for one day (and optionally one subject/period).
type MarkRequest struct {
	StudentID string  `json:"studentId"`
	ClassID   string  `json:"classId"`
	Date      string  `json:"date"` // YYYY-MM-DD
	Status    string  `json:"status"`
	SubjectID *string `json:"subjectId,omitempty"`
	Remarks   string  `json:"remarks,omitempty"`
	// AnyDate is set by the handler for the principal and the admin, who
	// may mark or correct any date. Others stay inside EditWindowDays.
	AnyDate bool `json:"-"`
}

// BulkMarkRequest marks attendance for an entire class at once - the common
// "take today's attendance" teacher workflow.
type BulkMarkRequest struct {
	ClassID   string      `json:"classId"`
	Date      string      `json:"date"`
	Entries   []BulkEntry `json:"entries"`
	SubjectID *string     `json:"subjectId,omitempty"`
	AnyDate   bool        `json:"-"` // see MarkRequest.AnyDate
}

// BulkEntry is one student's status within a BulkMarkRequest.
type BulkEntry struct {
	StudentID string `json:"studentId"`
	Status    string `json:"status"`
	Remarks   string `json:"remarks,omitempty"`
}

// Service implements attendance marking/retrieval.
type Service struct {
	repo   *repository.AttendanceRepository
	alerts *familyAlerts // nil: parents are not told (unit tests of marking only)
	now    func() time.Time
	// changes hears of each change to a mark that was already entered.
	changes ChangeLog
}

// EditWindowDays: teachers (and staff) mark or correct attendance only for
// today and the EditWindowDays days before (IST). Older dates need the
// principal or the admin, so a register cannot quietly be rewritten later.
const EditWindowDays = 3

// Change is one change to a student's attendance that was already entered,
// or a deletion (After is ""), for the audit log.
type Change struct {
	SchoolID  string  `json:"-"`
	RecordID  string  `json:"attendanceId"`
	StudentID string  `json:"studentId"`
	ClassID   string  `json:"classId"`
	Date      string  `json:"date"`
	SubjectID *string `json:"subjectId,omitempty"`
	Before    string  `json:"before"`
	After     string  `json:"after"`
}

// ChangeLog receives each attendance change after it is saved.
type ChangeLog func(ctx context.Context, c Change)

// OnChanged sets who hears about attendance changes (the audit log).
func (s *Service) OnChanged(f ChangeLog) { s.changes = f }

// inEditWindow reports whether date is today or one of the EditWindowDays
// days before it, in IST. Future dates are outside it too.
func (s *Service) inEditWindow(date time.Time) bool {
	today := s.now().In(ist)
	t := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	d := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	return !d.After(t) && !d.Before(t.AddDate(0, 0, -EditWindowDays))
}

func (s *Service) checkWindow(date time.Time, anyDate bool) error {
	if anyDate || s.inEditWindow(date) {
		return nil
	}
	return apperrors.WithMessage(apperrors.ErrForbidden, fmt.Sprintf(
		"attendance can be marked or corrected only for today and the %d days before; ask the principal to change %s",
		EditWindowDays, date.Format("2 Jan 2006")))
}

func (s *Service) report(ctx context.Context, rec *model.Attendance, before model.AttendanceStatus, after model.AttendanceStatus) {
	if s.changes == nil || before == "" || before == after {
		return
	}
	s.changes(ctx, Change{SchoolID: rec.SchoolID, RecordID: rec.ID, StudentID: rec.StudentID, ClassID: rec.ClassID,
		Date: rec.Date.Format("2006-01-02"), SubjectID: rec.SubjectID, Before: string(before), After: string(after)})
}

// NewService creates an attendance Service.
func NewService(repo *repository.AttendanceRepository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Mark records/updates a single attendance entry.
func (s *Service) Mark(ctx context.Context, schoolID, markedBy string, req MarkRequest) (*model.Attendance, error) {
	date, status, err := s.validate(req.Date, req.Status)
	if err != nil {
		return nil, err
	}
	if req.StudentID == "" || req.ClassID == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentId and classId are required")
	}
	if err := s.checkWindow(date, req.AnyDate); err != nil {
		return nil, err
	}

	if status == model.AttendanceAbsent && req.SubjectID == nil {
		onLeave, err := s.repo.OnApprovedLeave(ctx, schoolID, []string{req.StudentID}, date)
		if err != nil {
			return nil, fmt.Errorf("attendance.Mark: %w", err)
		}
		if onLeave[req.StudentID] {
			status = model.AttendanceLeave
		}
	}
	record := &model.Attendance{
		ID:        uuid.NewString(),
		SchoolID:  schoolID,
		StudentID: req.StudentID,
		ClassID:   req.ClassID,
		Date:      date,
		Status:    status,
		SubjectID: req.SubjectID,
		MarkedBy:  markedBy,
		Remarks:   req.Remarks,
	}
	previous, err := s.repo.Upsert(ctx, record)
	if err != nil {
		return nil, fmt.Errorf("attendance.Mark: %w", err)
	}
	s.report(ctx, record, previous, record.Status)
	s.alertFamilies(ctx, schoolID, date, record.SubjectID, []change{{studentID: record.StudentID, before: previous, after: record.Status}})
	return record, nil
}

// MarkBulk records attendance for a whole class in one call.
func (s *Service) MarkBulk(ctx context.Context, schoolID, markedBy string, req BulkMarkRequest) ([]model.Attendance, error) {
	date, _, err := s.validate(req.Date, string(model.AttendancePresent))
	if err != nil {
		return nil, err
	}
	if req.ClassID == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "classId is required")
	}
	if len(req.Entries) == 0 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "entries must not be empty")
	}
	if err := s.checkWindow(date, req.AnyDate); err != nil {
		return nil, err
	}

	// A student on approved leave is recorded as LEAVE, not ABSENT, when
	// the roll is marked (whole-day attendance only).
	onLeave := map[string]bool{}
	if req.SubjectID == nil {
		ids := make([]string, 0, len(req.Entries))
		for _, e := range req.Entries {
			ids = append(ids, e.StudentID)
		}
		if onLeave, err = s.repo.OnApprovedLeave(ctx, schoolID, ids, date); err != nil {
			return nil, fmt.Errorf("attendance.MarkBulk: %w", err)
		}
	}
	results := make([]model.Attendance, 0, len(req.Entries))
	changes := make([]change, 0, len(req.Entries))
	for _, entry := range req.Entries {
		status := model.AttendanceStatus(entry.Status)
		if !status.IsValid() {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("invalid status %q for student %q", entry.Status, entry.StudentID))
		}
		if status == model.AttendanceAbsent && onLeave[entry.StudentID] {
			status = model.AttendanceLeave
		}
		record := &model.Attendance{
			ID:        uuid.NewString(),
			SchoolID:  schoolID,
			StudentID: entry.StudentID,
			ClassID:   req.ClassID,
			Date:      date,
			Status:    status,
			SubjectID: req.SubjectID,
			MarkedBy:  markedBy,
			Remarks:   entry.Remarks,
		}
		previous, err := s.repo.Upsert(ctx, record)
		if err != nil {
			return nil, fmt.Errorf("attendance.MarkBulk: student %s: %w", entry.StudentID, err)
		}
		s.report(ctx, record, previous, record.Status)
		results = append(results, *record)
		changes = append(changes, change{studentID: record.StudentID, before: previous, after: record.Status})
	}
	s.alertFamilies(ctx, schoolID, date, req.SubjectID, changes)
	return results, nil
}

// ListForStudent returns a student's attendance records within a date range.
// Defaults to the current month if from/to are empty.
func (s *Service) ListForStudent(ctx context.Context, studentID, fromStr, toStr string) ([]model.Attendance, error) {
	from, to, err := parseRange(fromStr, toStr)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListForStudent(ctx, studentID, from, to)
	if err != nil {
		return nil, fmt.Errorf("attendance.ListForStudent: %w", err)
	}
	return rows, nil
}

// Summary computes a student's attendance percentage within a date range.
func (s *Service) Summary(ctx context.Context, studentID, fromStr, toStr string) (*model.AttendanceSummary, error) {
	from, to, err := parseRange(fromStr, toStr)
	if err != nil {
		return nil, err
	}
	summary, err := s.repo.Summary(ctx, studentID, from, to)
	if err != nil {
		return nil, fmt.Errorf("attendance.Summary: %w", err)
	}
	return summary, nil
}

// ListForClassOnDate lists a class's full attendance register for one day.
func (s *Service) ListForClassOnDate(ctx context.Context, classID, dateStr string) ([]model.Attendance, error) {
	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "date must be in YYYY-MM-DD format")
	}
	rows, err := s.repo.ListForClassOnDate(ctx, classID, date)
	if err != nil {
		return nil, fmt.Errorf("attendance.ListForClassOnDate: %w", err)
	}
	return rows, nil
}

// Delete removes an attendance record by ID, inside the edit window unless
// anyDate (principal, admin).
func (s *Service) Delete(ctx context.Context, id string, anyDate bool) error {
	rec, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.ErrNotFound
		}
		return fmt.Errorf("attendance.Delete: lookup: %w", err)
	}
	if err := s.checkWindow(rec.Date, anyDate); err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("attendance.Delete: %w", err)
	}
	s.report(ctx, rec, rec.Status, "")
	return nil
}

func (s *Service) validate(dateStr, statusStr string) (time.Time, model.AttendanceStatus, error) {
	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return time.Time{}, "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "date must be in YYYY-MM-DD format")
	}
	status := model.AttendanceStatus(statusStr)
	if !status.IsValid() {
		return time.Time{}, "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "status must be one of PRESENT, ABSENT, LATE, HALF_DAY, LEAVE")
	}
	return date, status, nil
}

func parseRange(fromStr, toStr string) (time.Time, time.Time, error) {
	now := time.Now()
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	to := now

	if fromStr != "" {
		parsed, err := time.Parse("2006-01-02", fromStr)
		if err != nil {
			return time.Time{}, time.Time{}, apperrors.WithMessage(apperrors.ErrInvalidPayload, "from must be in YYYY-MM-DD format")
		}
		from = parsed
	}
	if toStr != "" {
		parsed, err := time.Parse("2006-01-02", toStr)
		if err != nil {
			return time.Time{}, time.Time{}, apperrors.WithMessage(apperrors.ErrInvalidPayload, "to must be in YYYY-MM-DD format")
		}
		to = parsed
	}
	return from, to, nil
}
