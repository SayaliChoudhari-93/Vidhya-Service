package attendance

// Absence alerts: when a student is marked absent for the day, each of
// their parents gets an in-app notification and an email the same day.
// If the teacher then corrects the mark (absent -> present, late or half
// day), the family gets a short correction so they are not left worried.
//
// Rules, and why:
//   - Whole-day attendance only. Period-wise marks (subjectId set) would
//     send one message per lesson.
//   - Only a change INTO absent alerts. Saving the register again, with the
//     same marks, sends nothing more.
//   - Only for recent days (today and the two days before, in IST). A
//     teacher filling in last month's register must not wake every family.
//     Future dates never alert.
//   - No alert (and so no correction) when the school approved leave
//     covering that day: the family asked for the absence.
//   - Parents come from ContactsOf, which leaves out inactive parents and
//     those barred from the child by a court order.
//   - Each message names only that family's child.
//   - When the child has been absent several school days in a row (the
//     school's absenceAlertDays, 3 by default), the message says so and
//     asks the family to contact the school: kind ATTENDANCE_ABSENT_STREAK.
//   - Failing to send never fails the save: the register is what matters;
//     the error is logged with the request's ID.

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
)

// alertWindowDays is how many days back (today included) a mark alerts.
const alertWindowDays = 3

// ist is the time zone of every school served (India).
var ist = time.FixedZone("IST", 5*3600+1800)

// Contacts returns the active, unblocked parents of each student.
type Contacts interface {
	ContactsOf(ctx context.Context, schoolID string, studentIDs []string) (map[string][]repository.ParentContact, error)
}

// Inbox stores in-app notifications and knows the school's name.
type Inbox interface {
	AddNotifications(ctx context.Context, ns []model.UserNotification) error
	SchoolName(ctx context.Context, schoolID string) (string, error)
}

// Mailer queues an email in the outbox.
type Mailer interface {
	EnqueueEmail(ctx context.Context, schoolID *string, to string, msg notify.Message) error
}

// StreakSettings gives the school's "absent N days in a row" threshold.
type StreakSettings interface {
	Get(ctx context.Context, schoolID string) (model.SchoolSettings, error)
}

type familyAlerts struct {
	contacts Contacts
	inbox    Inbox
	mail     Mailer
	family   *repository.FamilyRepository
	settings StreakSettings
}

// EnableFamilyAlerts turns on absence alerts to parents. With family and
// settings set, a child absent several school days in a row gets a
// stronger message (settings.absenceAlertDays, the same threshold the
// principal's alert uses).
func (s *Service) EnableFamilyAlerts(contacts Contacts, inbox Inbox, mail Mailer, family *repository.FamilyRepository, settings StreakSettings) {
	s.alerts = &familyAlerts{contacts: contacts, inbox: inbox, mail: mail, family: family, settings: settings}
}

// absentStreak counts the school days in a row, ending on the newest mark,
// that the child was absent. A day on approved leave ends the run (the
// family knew), as does any day present, late or on half day. Days with no
// mark (weekends, holidays) are skipped because they have no row.
func absentStreak(rows []model.Attendance, leaves []model.LeaveRequest) int {
	n := 0
	for _, r := range rows {
		if r.Status != model.AttendanceAbsent {
			break
		}
		onLeave := false
		for _, l := range leaves {
			if !r.Date.Before(l.FromDate) && !r.Date.After(l.ToDate) {
				onLeave = true
				break
			}
		}
		if onLeave {
			break
		}
		n++
	}
	return n
}

// streakOf returns how many days in a row the student has been absent up
// to date, and the school's threshold; (0, 0) when it cannot tell.
func (s *Service) streakOf(ctx context.Context, schoolID, studentID string, date time.Time) (int, int) {
	a := s.alerts
	if a.family == nil || a.settings == nil {
		return 0, 0
	}
	st, err := a.settings.Get(ctx, schoolID)
	if err != nil || st.AbsenceAlertDays < 2 {
		return 0, 0
	}
	rows, err := a.family.RecentWholeDayAttendance(ctx, schoolID, studentID, date, 31)
	if err != nil || len(rows) == 0 {
		return 0, 0
	}
	leaves, err := a.family.ApprovedLeaves(ctx, schoolID, studentID, rows[len(rows)-1].Date, date)
	if err != nil {
		return 0, 0
	}
	return absentStreak(rows, leaves), st.AbsenceAlertDays
}

// change is one student's mark before and after a save.
type change struct {
	studentID     string
	before, after model.AttendanceStatus
}

// alertKind returns the notification due for a change, or "".
func alertKind(c change) string {
	switch {
	case c.after == model.AttendanceAbsent && c.before != model.AttendanceAbsent:
		return model.NotifyAbsent
	case c.before == model.AttendanceAbsent && c.after != model.AttendanceAbsent:
		return model.NotifyAbsenceCorrected
	}
	return ""
}

// inWindow reports whether a register date is recent enough to alert.
func inWindow(date, now time.Time) bool {
	today := now.In(ist)
	t := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	d := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	return !d.After(t) && t.Sub(d) < alertWindowDays*24*time.Hour
}

// alertFamilies sends what the changes call for. It never returns an error.
func (s *Service) alertFamilies(ctx context.Context, schoolID string, date time.Time, subjectID *string, changes []change) {
	if s.alerts == nil || subjectID != nil || !inWindow(date, s.now()) {
		return
	}
	kinds := map[string]string{}
	ids := make([]string, 0, len(changes))
	for _, c := range changes {
		if k := alertKind(c); k != "" {
			kinds[c.studentID] = k
			ids = append(ids, c.studentID)
		}
	}
	if len(ids) == 0 {
		return
	}
	sort.Strings(ids)
	if err := s.sendAlerts(ctx, schoolID, date, ids, kinds); err != nil {
		logger.Log.ErrorCtx(ctx, "ABSENCE_ALERT_FAILED", "attendance saved but the parents of %d student(s) could not be told: %v", len(ids), err)
	}
}

func (s *Service) sendAlerts(ctx context.Context, schoolID string, date time.Time, ids []string, kinds map[string]string) error {
	onLeave, err := s.repo.OnApprovedLeave(ctx, schoolID, ids, date)
	if err != nil {
		return err
	}
	names, err := s.repo.StudentFirstNames(ctx, schoolID, ids)
	if err != nil {
		return err
	}
	contacts, err := s.alerts.contacts.ContactsOf(ctx, schoolID, ids)
	if err != nil {
		return err
	}
	school, err := s.alerts.inbox.SchoolName(ctx, schoolID)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	inbox := []model.UserNotification{}
	for _, sid := range ids {
		kind := kinds[sid]
		if onLeave[sid] {
			continue // no alert went out, so no correction is due either
		}
		title, body := absenceMessage(kind, names[sid], date)
		if kind == model.NotifyAbsent {
			if n, min := s.streakOf(ctx, schoolID, sid, date); min > 0 && n >= min {
				kind = model.NotifyAbsentStreak
				title, body = streakMessage(names[sid], n, date)
			}
		}
		for _, p := range contacts[sid] {
			inbox = append(inbox, model.UserNotification{
				ID: uuid.NewString(), SchoolID: schoolID, UserID: p.UserID, Kind: kind,
				Title: title, Body: body, LinkType: "STUDENT_ATTENDANCE", LinkID: sid, CreatedAt: now,
			})
			if p.Email != "" {
				sch := schoolID
				if err := s.alerts.mail.EnqueueEmail(ctx, &sch, p.Email, notify.AbsenceEmail(school, p.FirstName, title, body)); err != nil {
					return err
				}
			}
		}
	}
	if err := s.alerts.inbox.AddNotifications(ctx, inbox); err != nil {
		return err
	}
	logger.Log.InfoCtx(ctx, "absence alerts: %d notification(s) for %d student(s)", len(inbox), len(ids))
	return nil
}

// streakMessage is the stronger message for several absences in a row.
func streakMessage(child string, days int, date time.Time) (title, body string) {
	if child == "" {
		child = "Your child"
	}
	return fmt.Sprintf("%s has been absent %d school days in a row", child, days),
		fmt.Sprintf("%s has been marked absent for %d school days in a row, up to %s.\n\nIf %s is unwell or away, please tell the class teacher or apply for leave in the app. If you did not know, please contact the school today.",
			child, days, date.Format("Monday 2 January 2006"), child)
}

// absenceMessage writes the text a parent sees.
func absenceMessage(kind, child string, date time.Time) (title, body string) {
	if child == "" {
		child = "Your child"
	}
	day := date.Format("Monday 2 January 2006")
	if kind == model.NotifyAbsenceCorrected {
		return fmt.Sprintf("Correction: %s was not absent on %s", child, date.Format("2 Jan")),
			fmt.Sprintf("We told you earlier that %s was marked absent on %s. The class teacher has corrected the register; please ignore the earlier message.", child, day)
	}
	return fmt.Sprintf("%s was marked absent on %s", child, date.Format("2 Jan")),
		fmt.Sprintf("%s was marked absent from school on %s.\n\nIf you know about this, you can apply for leave in the app. If you expected %s to be at school, please contact the school straight away.", child, day, child)
}
