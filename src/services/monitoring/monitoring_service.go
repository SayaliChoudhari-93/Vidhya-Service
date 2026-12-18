// Package monitoring builds a school's daily alerts for its principal and
// the platform health summary for the platform admin.
package monitoring

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/fees"
	"vidhya-service/src/services/settings"
)

// maxListed caps each alert list; the counts say how many there were.
const maxListed = 200

// minMarkedDays is how many marked days a student needs before a low
// attendance percentage is worth an alert.
const minMarkedDays = 10

// Service builds alerts.
type Service struct {
	repo     *repository.AlertsRepository
	feeRepo  *repository.FeeRepository
	fees     *fees.Service
	settings *settings.Service
	now      func() time.Time
}

// NewService creates a monitoring Service.
func NewService(repo *repository.AlertsRepository, feeRepo *repository.FeeRepository, feesSvc *fees.Service, settingsSvc *settings.Service) *Service {
	return &Service{repo: repo, feeRepo: feeRepo, fees: feesSvc, settings: settingsSvc, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// AbsenceAlert is a student absent several school days in a row.
type AbsenceAlert struct {
	repository.StudentInfo
	ConsecutiveAbsentDays int    `json:"consecutiveAbsentDays"`
	Since                 string `json:"since"`
}

// LowAttendanceAlert is a student below the school's minimum attendance.
type LowAttendanceAlert struct {
	repository.StudentInfo
	Percent    float64 `json:"percent"`
	DaysMarked int     `json:"daysMarked"`
}

// FeesOverdue totals money past its due date.
type FeesOverdue struct {
	Students int     `json:"students"`
	Amount   float64 `json:"amount"`
}

// Counts says how many of each alert there were before lists were capped.
type Counts struct {
	ClassesWithoutAttendance int `json:"classesWithoutAttendance"`
	LongAbsences             int `json:"longAbsences"`
	LowAttendance            int `json:"lowAttendance"`
	PendingResults           int `json:"pendingResults"`
}

// SchoolAlerts is what needs the principal's attention on a day.
type SchoolAlerts struct {
	Date string `json:"date"`
	// SchoolDay is false on Sundays and holidays, when unmarked attendance
	// is not an alert.
	SchoolDay                bool                     `json:"schoolDay"`
	AttendanceMinPercent     int                      `json:"attendanceMinPercent"`
	AbsenceAlertDays         int                      `json:"absenceAlertDays"`
	ClassesWithoutAttendance []repository.ClassRef    `json:"classesWithoutAttendance"`
	LongAbsences             []AbsenceAlert           `json:"longAbsences"`
	LowAttendance            []LowAttendanceAlert     `json:"lowAttendance"`
	PendingResults           []repository.PendingExam `json:"pendingResults"`
	FeesOverdue              *FeesOverdue             `json:"feesOverdue,omitempty"`
	FailedEmailsLast7Days    int64                    `json:"failedEmailsLast7Days"`
	Counts                   Counts                   `json:"counts"`
}

func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// SchoolAlerts builds the alerts for a school as of a day. Sections of
// switched-off modules are left empty.
func (s *Service) SchoolAlerts(ctx context.Context, schoolID string, day time.Time) (*SchoolAlerts, error) {
	day = dayOf(day)
	st, err := s.settings.Get(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	out := &SchoolAlerts{
		Date: day.Format("2006-01-02"), AttendanceMinPercent: st.AttendanceMinPercent, AbsenceAlertDays: st.AbsenceAlertDays,
		ClassesWithoutAttendance: []repository.ClassRef{}, LongAbsences: []AbsenceAlert{},
		LowAttendance: []LowAttendanceAlert{}, PendingResults: []repository.PendingExam{},
	}
	holiday, err := s.repo.IsHoliday(ctx, schoolID, day)
	if err != nil {
		return nil, err
	}
	out.SchoolDay = day.Weekday() != time.Sunday && !holiday

	if st.ModuleOn(model.ModuleAttendance) {
		if err := s.attendanceAlerts(ctx, schoolID, day, st, out); err != nil {
			return nil, err
		}
	}
	if st.ModuleOn(model.ModuleExams) {
		exams, err := s.repo.PendingExams(ctx, schoolID, day.AddDate(0, 0, -60), day.AddDate(0, 0, -7))
		if err != nil {
			return nil, err
		}
		out.Counts.PendingResults = len(exams)
		out.PendingResults = capList(exams)
	}
	if st.ModuleOn(model.ModuleFees) {
		rep, err := s.fees.Outstanding(ctx, schoolID, "", day)
		if err != nil {
			return nil, err
		}
		fo := &FeesOverdue{Amount: rep.TotalOverdue}
		for _, d := range rep.Students {
			if d.Overdue > 0 {
				fo.Students++
			}
		}
		out.FeesOverdue = fo
	}
	out.FailedEmailsLast7Days, err = s.repo.OutboxCount(ctx, schoolID, model.OutboxFailed, day.AddDate(0, 0, -7))
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) attendanceAlerts(ctx context.Context, schoolID string, day time.Time, st model.SchoolSettings, out *SchoolAlerts) error {
	if out.SchoolDay {
		classes, err := s.repo.ClassesWithoutAttendance(ctx, schoolID, day)
		if err != nil {
			return err
		}
		out.Counts.ClassesWithoutAttendance = len(classes)
		out.ClassesWithoutAttendance = capList(classes)
	}

	// Long absences: the most recent N marked days are all absent. Look
	// back far enough to cover weekends and holidays between them.
	marks, err := s.repo.DailyMarks(ctx, schoolID, day.AddDate(0, 0, -(st.AbsenceAlertDays*3+14)), day)
	if err != nil {
		return err
	}
	absences := LongAbsences(marks, st.AbsenceAlertDays)

	from := day.AddDate(0, 0, -90)
	if ys, err := s.repo.YearStart(ctx, schoolID, day); err != nil {
		return err
	} else if ys != nil {
		from = dayOf(*ys)
	}
	totals, err := s.repo.AttendanceTotalsFor(ctx, schoolID, from, day)
	if err != nil {
		return err
	}
	low := LowAttendance(totals, st.AttendanceMinPercent)

	ids := make([]string, 0, len(absences)+len(low))
	for _, a := range absences {
		ids = append(ids, a.UserID)
	}
	for _, l := range low {
		ids = append(ids, l.UserID)
	}
	info, err := s.feeRepo.StudentsInfo(ctx, schoolID, ids)
	if err != nil {
		return fmt.Errorf("monitoring.attendanceAlerts: %w", err)
	}
	for i := range absences {
		absences[i].StudentInfo = withID(info, absences[i].UserID)
	}
	for i := range low {
		low[i].StudentInfo = withID(info, low[i].UserID)
	}
	out.Counts.LongAbsences, out.Counts.LowAttendance = len(absences), len(low)
	out.LongAbsences, out.LowAttendance = capList(absences), capList(low)
	return nil
}

func withID(info map[string]repository.StudentInfo, id string) repository.StudentInfo {
	si, ok := info[id]
	if !ok {
		si.UserID = id
	}
	return si
}

// LongAbsences finds students whose most recent `days` marks (newest first
// per student, as DailyMarks returns them) are all ABSENT. The longest
// runs come first.
func LongAbsences(marks []repository.DayMark, days int) []AbsenceAlert {
	out := []AbsenceAlert{}
	for i := 0; i < len(marks); {
		j, run := i, 0
		var since time.Time
		for ; j < len(marks) && marks[j].StudentID == marks[i].StudentID; j++ {
			if run == j-i && marks[j].Status == model.AttendanceAbsent {
				run++
				since = marks[j].Date
			}
		}
		if run >= days {
			out = append(out, AbsenceAlert{StudentInfo: repository.StudentInfo{UserID: marks[i].StudentID},
				ConsecutiveAbsentDays: run, Since: since.Format("2006-01-02")})
		}
		i = j
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].ConsecutiveAbsentDays > out[b].ConsecutiveAbsentDays })
	return out
}

// LowAttendance finds students with enough marked days whose attendance is
// below minPercent. The lowest come first.
func LowAttendance(totals []repository.AttendanceTotals, minPercent int) []LowAttendanceAlert {
	out := []LowAttendanceAlert{}
	for _, t := range totals {
		if t.Marked < minMarkedDays {
			continue
		}
		pct := math.Round(t.Present/t.Marked*1000) / 10
		if pct < float64(minPercent) {
			out = append(out, LowAttendanceAlert{StudentInfo: repository.StudentInfo{UserID: t.StudentID},
				Percent: pct, DaysMarked: int(t.Marked)})
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Percent < out[b].Percent })
	return out
}

func capList[T any](in []T) []T {
	if len(in) > maxListed {
		return in[:maxListed]
	}
	return in
}

// OutboxHealth summarises the email queue.
type OutboxHealth struct {
	Pending              int64 `json:"pending"`
	OldestPendingMinutes *int  `json:"oldestPendingMinutes,omitempty"`
	SentLast24h          int64 `json:"sentLast24h"`
	FailedLast24h        int64 `json:"failedLast24h"`
}

// PlatformHealth is the platform admin's view of the whole deployment.
type PlatformHealth struct {
	Status         string       `json:"status"`
	Problems       []string     `json:"problems"`
	CheckedAt      time.Time    `json:"checkedAt"`
	ActiveSchools  int64        `json:"activeSchools"`
	LockedAccounts int64        `json:"lockedAccounts"`
	Outbox         OutboxHealth `json:"outbox"`
}

// stuckAfter is how old a pending email may get before it is a problem.
const stuckAfter = 30 * time.Minute

// PlatformHealth reports queue and account health across all schools.
func (s *Service) PlatformHealth(ctx context.Context) (*PlatformHealth, error) {
	now := s.now().UTC()
	h := &PlatformHealth{Status: "ok", Problems: []string{}, CheckedAt: now}
	var err error
	if h.ActiveSchools, err = s.repo.ActiveSchools(ctx); err != nil {
		return nil, err
	}
	if h.LockedAccounts, err = s.repo.LockedAccounts(ctx, now); err != nil {
		return nil, err
	}
	since := now.Add(-24 * time.Hour)
	if h.Outbox.Pending, err = s.repo.OutboxCount(ctx, "", model.OutboxPending, time.Time{}); err != nil {
		return nil, err
	}
	if h.Outbox.SentLast24h, err = s.repo.OutboxCount(ctx, "", model.OutboxSent, since); err != nil {
		return nil, err
	}
	if h.Outbox.FailedLast24h, err = s.repo.OutboxCount(ctx, "", model.OutboxFailed, since); err != nil {
		return nil, err
	}
	oldest, err := s.repo.OldestPending(ctx)
	if err != nil {
		return nil, err
	}
	if oldest != nil {
		m := int(now.Sub(*oldest) / time.Minute)
		h.Outbox.OldestPendingMinutes = &m
		if now.Sub(*oldest) > stuckAfter {
			h.Problems = append(h.Problems, fmt.Sprintf("emails have been waiting for %d minutes: check the email settings and the dispatcher", m))
		}
	}
	if h.Outbox.FailedLast24h > 0 {
		h.Problems = append(h.Problems, fmt.Sprintf("%d emails failed in the last 24 hours", h.Outbox.FailedLast24h))
	}
	if len(h.Problems) > 0 {
		h.Status = "degraded"
	}
	return h, nil
}

// OutboxBacklog reports how many emails are waiting and how long the oldest
// has waited, for the metrics endpoint.
func (s *Service) OutboxBacklog(ctx context.Context) (pending int64, oldestAge time.Duration, err error) {
	if pending, err = s.repo.OutboxCount(ctx, "", model.OutboxPending, time.Time{}); err != nil {
		return 0, 0, err
	}
	oldest, err := s.repo.OldestPending(ctx)
	if err != nil {
		return 0, 0, err
	}
	if oldest != nil {
		oldestAge = time.Since(*oldest)
	}
	return pending, oldestAge, nil
}
