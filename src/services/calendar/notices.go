package calendar

// Holiday notices to parents. A holiday added, moved or cancelled for a
// date in the next ShortNoticeDays days is short notice: every parent of
// the school is told in the app and by email, so no family brings a child
// to a closed school or keeps one home on a school day. Holidays further
// ahead are only in the calendar (loading the year's list tells nobody).

import (
	"context"
	"time"

	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
	"vidhya-service/src/services/familynotify"
)

// ShortNoticeDays is how far ahead a holiday change is told to families.
const ShortNoticeDays = 30

// EnableFamilyNotices turns on holiday notices to parents.
func (s *Service) EnableFamilyNotices(n *familynotify.Notifier) { s.notices = n }

// SetClock replaces the clock; for tests.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

func (s *Service) soon(d time.Time) bool {
	today := daily.Today(s.now())
	return !d.Before(today) && !d.After(today.AddDate(0, 0, ShortNoticeDays))
}

func (s *Service) tellHoliday(ctx context.Context, schoolID, kind, title, body, id string) {
	if s.notices == nil {
		return
	}
	if _, err := s.notices.Audience(ctx, schoolID, nil, nil, familynotify.Notice{
		Kind: kind, Title: title, Body: body, LinkType: "HOLIDAY", LinkID: id}); err != nil {
		logger.Log.ErrorCtx(ctx, "HOLIDAY_NOTICE_FAILED", "holiday %s saved but families could not be told: %v", id, err)
	}
}

func day(d time.Time) string { return d.Format("Monday 2 January 2006") }

func (s *Service) noticeCreated(ctx context.Context, h *model.Holiday) {
	if s.soon(h.Date) {
		s.tellHoliday(ctx, h.SchoolID, model.NotifyHoliday, "School closed on "+h.Date.Format("2 Jan")+": "+h.Name,
			"The school will be closed on "+day(h.Date)+" ("+h.Name+"). Please plan for your child to stay home that day.", h.ID)
	}
}

func (s *Service) noticeChanged(ctx context.Context, before, after model.Holiday) {
	if before.Date.Equal(after.Date) || !(s.soon(before.Date) || s.soon(after.Date)) {
		return
	}
	s.tellHoliday(ctx, after.SchoolID, model.NotifyHolidayChanged, "Holiday moved: "+after.Name,
		"The holiday \""+after.Name+"\" has moved from "+day(before.Date)+" to "+day(after.Date)+
			". School is open on "+day(before.Date)+" unless another holiday falls then.", after.ID)
}

func (s *Service) noticeCancelled(ctx context.Context, h model.Holiday) {
	if s.soon(h.Date) {
		s.tellHoliday(ctx, h.SchoolID, model.NotifyHolidayCancelled, "School open on "+h.Date.Format("2 Jan")+": holiday cancelled",
			"The holiday \""+h.Name+"\" on "+day(h.Date)+" has been cancelled. School is open as usual that day.", h.ID)
	}
}
