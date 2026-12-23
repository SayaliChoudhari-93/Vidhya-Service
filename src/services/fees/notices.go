package fees

// Fee notices to parents, so money never surprises a family:
//   - a receipt notice the moment a payment is recorded (they know it
//     reached the school's books, with the receipt number);
//   - a notice if a payment is reversed (bounced cheque, entered by
//     mistake), with the reason;
//   - a reminder three days before an instalment falls due, saying what
//     late fee applies and when;
//   - a notice the day after the due date if it is still unpaid.
// Reminders run every morning at 08:00 IST; each (instalment, kind) is
// sent once (fee_notices). Sending never fails the payment.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
	"vidhya-service/src/services/familynotify"
)

// ReminderDaysBefore is how long before the due date families are reminded.
const ReminderDaysBefore = 3

// EnableFamilyNotices turns on fee notices to parents.
func (s *Service) EnableFamilyNotices(n *familynotify.Notifier) { s.notices = n }

func money(v float64) string { return fmt.Sprintf("₹%.2f", v) }

func (s *Service) noticePaid(ctx context.Context, schoolID string, p *model.FeePayment) {
	if s.notices == nil {
		return
	}
	body := fmt.Sprintf("We received %s for {child} on %s by %s. Receipt number %s.\n\nYou can see the payment and download the receipt in the app. If this is not what you paid, please contact the school office.",
		money(p.Amount), p.PaidOn.Format("2 January 2006"), p.Mode, p.ReceiptNo)
	_, err := s.notices.Parents(ctx, schoolID, []familynotify.ChildNotice{{StudentID: p.StudentUserID, Kind: model.NotifyFeePaid,
		Title: "Payment received for {child}: " + money(p.Amount), Body: body, LinkType: "FEE_PAYMENT", LinkID: p.ID}})
	if err != nil {
		logger.Log.ErrorCtx(ctx, "FEE_NOTICE_FAILED", "payment %s recorded but parents could not be told: %v", p.ID, err)
	}
}

func (s *Service) noticeReversed(ctx context.Context, schoolID string, p *model.FeePayment) {
	if s.notices == nil {
		return
	}
	body := fmt.Sprintf("The payment of %s for {child} (receipt %s, %s) was reversed by the school. Reason: %s\n\nThe amount is due again. Please contact the school office if you have questions.",
		money(p.Amount), p.ReceiptNo, p.PaidOn.Format("2 January 2006"), p.ReversalReason)
	_, err := s.notices.Parents(ctx, schoolID, []familynotify.ChildNotice{{StudentID: p.StudentUserID, Kind: model.NotifyFeeReversed,
		Title: "Payment reversed for {child}: " + money(p.Amount), Body: body, LinkType: "FEE_PAYMENT", LinkID: p.ID}})
	if err != nil {
		logger.Log.ErrorCtx(ctx, "FEE_NOTICE_FAILED", "payment %s reversed but parents could not be told: %v", p.ID, err)
	}
}

// lateFeeText says what late fee applies to an instalment due on due.
func lateFeeText(p *model.FeePolicy, due time.Time) string {
	if p == nil || p.LateFeeType == "NONE" || p.LateFeeAmount <= 0 {
		return "No late fee is charged."
	}
	from := due.AddDate(0, 0, p.LateFeeGraceDays+1).Format("2 January")
	amount := money(p.LateFeeAmount)
	if p.LateFeeType == "PER_DAY" {
		amount += " a day"
	}
	text := fmt.Sprintf("A late fee of %s applies from %s", amount, from)
	if p.LateFeeMax > 0 {
		text += fmt.Sprintf(" (at most %s)", money(p.LateFeeMax))
	}
	return text + "."
}

// SendReminders sends today's due-soon and overdue notices for every
// active school. It returns how many families were told.
func (s *Service) SendReminders(ctx context.Context) (int, error) {
	if s.notices == nil {
		return 0, nil
	}
	ids, err := s.notices.Repo.ActiveSchools(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, id := range ids {
		n, err := s.SendSchoolReminders(ctx, id, daily.Today(s.now()))
		if err != nil {
			logger.Log.ErrorCtx(ctx, "FEE_REMINDERS_FAILED", "school %s: %v", id, err)
			continue
		}
		total += n
	}
	return total, nil
}

// SendSchoolReminders sends one school's notices for day: instalments due
// in ReminderDaysBefore days, and those that fell due yesterday unpaid.
func (s *Service) SendSchoolReminders(ctx context.Context, schoolID string, day time.Time) (int, error) {
	if s.notices == nil {
		return 0, nil
	}
	names, err := s.fees.FeeItemNames(ctx, schoolID)
	if err != nil {
		return 0, err
	}
	told := 0
	for _, step := range []struct {
		due  time.Time
		kind string
	}{{day.AddDate(0, 0, ReminderDaysBefore), model.NotifyFeeDueSoon}, {day.AddDate(0, 0, -1), model.NotifyFeeOverdue}} {
		rows, err := s.notices.Repo.OpenFeesDueOn(ctx, schoolID, step.due)
		if err != nil {
			return told, err
		}
		policy, err := s.policyOn(ctx, schoolID, step.due)
		if err != nil {
			return told, err
		}
		byStudent := map[string][]model.StudentFee{}
		for _, sf := range rows {
			if outstanding(&sf) <= 0 {
				continue
			}
			ok, err := s.notices.Repo.ClaimFeeNotice(ctx, sf.ID, step.kind, s.now().UTC())
			if err != nil {
				return told, err
			}
			if ok {
				byStudent[sf.StudentUserID] = append(byStudent[sf.StudentUserID], sf)
			}
		}
		students := make([]string, 0, len(byStudent))
		for id := range byStudent {
			students = append(students, id)
		}
		sort.Strings(students)
		var notices []familynotify.ChildNotice
		for _, sid := range students {
			notices = append(notices, reminder(step.kind, byStudent[sid], names, policy, step.due))
		}
		n, err := s.notices.Parents(ctx, schoolID, notices)
		if err != nil {
			return told, err
		}
		told += n
	}
	return told, nil
}

func reminder(kind string, rows []model.StudentFee, names map[string]string, p *model.FeePolicy, due time.Time) familynotify.ChildNotice {
	var total int64
	var lines []string
	for i := range rows {
		o := outstanding(&rows[i])
		total += o
		name := names[rows[i].FeeItemID]
		if name == "" {
			name = "Fee"
		}
		if rows[i].Period != "" {
			name += " (" + rows[i].Period + ")"
		}
		lines = append(lines, fmt.Sprintf("- %s: %s", name, money(rupees(o))))
	}
	day := due.Format("Monday 2 January")
	n := familynotify.ChildNotice{StudentID: rows[0].StudentUserID, Kind: kind, LinkType: "STUDENT_FEES", LinkID: rows[0].StudentUserID}
	if kind == model.NotifyFeeDueSoon {
		n.Title = fmt.Sprintf("Fees for {child} due on %s: %s", due.Format("2 Jan"), money(rupees(total)))
		n.Body = fmt.Sprintf("%s is due for {child} on %s:\n%s\n\n%s You can see all fees and receipts in the app.",
			money(rupees(total)), day, strings.Join(lines, "\n"), lateFeeText(p, due))
	} else {
		n.Title = fmt.Sprintf("Fees for {child} are overdue: %s", money(rupees(total)))
		n.Body = fmt.Sprintf("%s for {child} was due on %s and is not yet paid:\n%s\n\n%s If you have already paid, please contact the school office with your receipt.",
			money(rupees(total)), day, strings.Join(lines, "\n"), lateFeeText(p, due))
	}
	return n
}

// RunDailyReminders sends the reminders at 08:00 IST every day.
func (s *Service) RunDailyReminders(ctx context.Context) {
	daily.RunAt(ctx, 8, "fee-reminders", func(ctx context.Context) error {
		n, err := s.SendReminders(ctx)
		if n > 0 {
			logger.Log.InfoCtx(ctx, "Fee reminders: %d family notice(s)", n)
		}
		return err
	})
}
