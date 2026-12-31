package complaint

// Resolving and meeting.
//
// A complaint is resolved by the person who filed it (they are satisfied,
// or no longer want it pursued) or by the principal (or a trustee, for a
// complaint about the principal). Either way it is then final.
//
// After reading a complaint the principal (or a trustee) sets up a meeting
// with the people concerned: anyone at the school but the platform admin,
// up to 20. Each invitee is told when and where in the app and by email,
// and that it is a confidential matter. The invitation never carries the
// complaint, its category or who filed it, and links to nothing, so a
// person the complaint is about learns only that they are asked to a
// meeting. Emails carry the complaint-box tag, so they stay out of other
// people's email log. Setting up a meeting moves an open complaint to "in
// progress" and tells the filer.

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
)

// Meeting limits.
const (
	MaxMeetingPeople   = 20
	MaxMeetingAhead    = 180 * 24 * time.Hour
	MaxMeetingLength   = 4 * time.Hour
	DefaultMeetingTime = 30 * time.Minute
)

// Meeting is a meeting set up from a complaint.
type Meeting struct {
	model.ComplaintMeeting
	CreatedByName string `json:"createdByName,omitempty"`
	// People are the invitees (left out of the filer's view).
	People []repository.ComplaintMeetingPersonRef `json:"people,omitempty"`
}

// MeetingRequest sets up a meeting. StartsAt and EndsAt are RFC 3339, e.g.
// 2027-01-09T10:00:00+05:30; EndsAt defaults to 30 minutes later.
type MeetingRequest struct {
	StartsAt string   `json:"startsAt"`
	EndsAt   string   `json:"endsAt,omitempty"`
	Location string   `json:"location"`
	Note     string   `json:"note,omitempty"` // for the invitees: no complaint details
	People   []string `json:"people"`
}

// CancelMeetingRequest cancels a meeting; the reason is sent to the invitees.
type CancelMeetingRequest struct {
	Reason string `json:"reason,omitempty"`
}

// ResolveRequest is the filer closing their own complaint.
type ResolveRequest struct {
	Note string `json:"note,omitempty"`
}

// attachMeetings fills c.Meetings. onlyFor != "" (the filer) keeps the
// meetings that person is invited to, without the other invitees.
func (s *Service) attachMeetings(ctx context.Context, schoolID string, c *Complaint, onlyFor string) error {
	ms, err := s.repo.Meetings(ctx, schoolID, c.ID)
	if err != nil || len(ms) == 0 {
		return err
	}
	ids := make([]string, 0, len(ms))
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	people, err := s.repo.MeetingPeople(ctx, schoolID, ids)
	if err != nil {
		return err
	}
	by := map[string][]repository.ComplaintMeetingPersonRef{}
	for _, p := range people {
		by[p.MeetingID] = append(by[p.MeetingID], p)
	}
	for _, m := range ms {
		out := Meeting{ComplaintMeeting: m, People: by[m.ID]}
		if onlyFor != "" {
			invited := false
			for _, p := range out.People {
				invited = invited || p.UserID == onlyFor
			}
			if !invited {
				continue
			}
			out.People, out.CreatedBy, out.CancelledBy = nil, nil, nil
		}
		c.Meetings = append(c.Meetings, out)
	}
	return nil
}

// actingHandler loads a complaint for a principal or trustee who acts on
// it (the admin only reads).
func (s *Service) actingHandler(ctx context.Context, schoolID, id string, v Viewer) (*Complaint, error) {
	c, err := s.get(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if c.AboutUserID != "" && c.AboutUserID == v.UserID {
		return nil, errNotFound
	}
	if err := s.mayHandle(ctx, c, v); err != nil {
		return nil, err
	}
	if v.Role == model.RoleAdmin {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "the platform admin reads complaints; the principal or a trustee acts on them")
	}
	return c, nil
}

// ResolveByFiler lets the person who filed a complaint close it, with an
// optional note. Anyone else is told it does not exist. The principal and
// trustees are told (category only).
func (s *Service) ResolveByFiler(ctx context.Context, schoolID, id string, v Viewer, req ResolveRequest) (*Complaint, error) {
	row, err := s.repo.Get(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	c := row.Complaint
	if c.FiledBy == nil || *c.FiledBy != v.UserID {
		return nil, errNotFound
	}
	if c.Status == model.ComplaintResolved {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this complaint is resolved")
	}
	if strings.TrimSpace(req.Note) != "" {
		if err := checkText(&req.Note, 0, MaxNote, "note"); err != nil {
			return nil, err
		}
		enc, err := s.box.SealFor(req.Note, ctxFilerNote+":"+id)
		if err != nil {
			return nil, err
		}
		c.FilerNoteEnc = &enc
	}
	now := s.now().UTC()
	actor := v.UserID
	c.Status, c.ResolvedAt, c.ResolvedByFiler, c.UpdatedBy, c.UpdatedAt = model.ComplaintResolved, &now, true, &actor, now
	if err := s.repo.Save(ctx, &c); err != nil {
		return nil, err
	}
	principals, trustees, err := s.recipients(ctx, schoolID, c.AboutPrincipal)
	if err == nil {
		label := strings.ToLower(strings.ReplaceAll(c.Category, "_", " "))
		err = s.send(ctx, schoolID, append(principals, trustees...), model.NotifyComplaintClosedByFiler,
			"A complaint was closed by the person who filed it: "+label,
			"The person who filed a complaint ("+label+") has marked it resolved. Open the complaint box in the app to read their note.", c.ID)
	}
	if err != nil {
		logger.Log.ErrorCtx(ctx, "COMPLAINT_NOTICE_FAILED", "complaint %s closed by its filer but the handlers could not be told: %v", id, err)
	}
	return s.Get(ctx, schoolID, id, v)
}

// Invitees finds people to invite to a complaint meeting, by name: anyone
// at the school but the platform admin and the caller.
func (s *Service) Invitees(ctx context.Context, schoolID string, v Viewer, q string) ([]repository.PersonRef, error) {
	ok, _, err := s.handles(ctx, v)
	if err != nil {
		return nil, err
	}
	if !ok || v.Role == model.RoleAdmin {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal or a trustee sets up a meeting from a complaint")
	}
	q = strings.TrimSpace(q)
	if n := utf8.RuneCountInString(q); n < 2 || n > 60 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "q must be 2 to 60 characters")
	}
	roles := []model.Role{model.RolePrincipal, model.RoleTeacher, model.RoleAccountant, model.RoleStaff, model.RoleStudent, model.RoleParent}
	return s.repo.SearchPeople(ctx, schoolID, q, roles, v.UserID, 20)
}

func parseMeetingTimes(start, end string, now time.Time) (time.Time, time.Time, error) {
	bad := func(msg string) (time.Time, time.Time, error) {
		return time.Time{}, time.Time{}, apperrors.WithMessage(apperrors.ErrInvalidPayload, msg)
	}
	st, err := time.Parse(time.RFC3339, strings.TrimSpace(start))
	if err != nil {
		return bad("startsAt must be a date and time like 2027-01-09T10:00:00+05:30")
	}
	en := st.Add(DefaultMeetingTime)
	if strings.TrimSpace(end) != "" {
		if en, err = time.Parse(time.RFC3339, strings.TrimSpace(end)); err != nil {
			return bad("endsAt must be a date and time like 2027-01-09T10:30:00+05:30")
		}
	}
	switch {
	case !st.After(now):
		return bad("the meeting must be in the future")
	case st.After(now.Add(MaxMeetingAhead)):
		return bad("the meeting must be within 180 days")
	case !en.After(st):
		return bad("endsAt must be after startsAt")
	case en.Sub(st) > MaxMeetingLength:
		return bad("a meeting lasts at most 4 hours")
	}
	return st.UTC(), en.UTC(), nil
}

// ScheduleMeeting sets up a meeting from a complaint and invites people.
func (s *Service) ScheduleMeeting(ctx context.Context, schoolID, id string, v Viewer, req MeetingRequest) (*Meeting, error) {
	c, err := s.actingHandler(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if c.Status == model.ComplaintResolved {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this complaint is resolved")
	}
	now := s.now().UTC()
	st, en, err := parseMeetingTimes(req.StartsAt, req.EndsAt, now)
	if err != nil {
		return nil, err
	}
	if err := checkText(&req.Location, 2, 200, "location"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Note) != "" {
		if err := checkText(&req.Note, 0, 400, "note"); err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	var people []string
	var to []repository.Recipient
	for _, uid := range req.People {
		uid = strings.TrimSpace(uid)
		if uid == "" || seen[uid] {
			continue
		}
		seen[uid] = true
		if uid == v.UserID {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "you are at the meeting already; invite the others")
		}
		p, err := s.repo.SchoolMember(ctx, schoolID, uid)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "every person invited must be an active member of this school")
		}
		if err != nil {
			return nil, err
		}
		people = append(people, uid)
		to = append(to, *p)
	}
	if len(people) == 0 || len(people) > MaxMeetingPeople {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "invite 1 to 20 people")
	}
	actor := v.UserID
	m := &model.ComplaintMeeting{
		ID: uuid.NewString(), SchoolID: schoolID, ComplaintID: id, StartsAt: st, EndsAt: en,
		Location: req.Location, Note: strings.TrimSpace(req.Note), Status: model.ComplaintMeetingScheduled,
		CreatedBy: &actor, CreatedAt: now,
	}
	if err := s.repo.CreateMeeting(ctx, m, people); err != nil {
		return nil, err
	}
	if c.Status == model.ComplaintOpen {
		if row, err := s.repo.Get(ctx, schoolID, id); err == nil {
			cur := row.Complaint
			cur.Status, cur.UpdatedBy, cur.UpdatedAt = model.ComplaintInProgress, &actor, now
			if err := s.repo.Save(ctx, &cur); err != nil {
				return nil, err
			}
			if err := s.tellFiler(ctx, &cur); err != nil {
				logger.Log.ErrorCtx(ctx, "COMPLAINT_NOTICE_FAILED", "complaint %s in progress but the filer could not be told: %v", id, err)
			}
		}
	}
	host := s.hostName(ctx, schoolID, v)
	when := st.In(ist).Format("Monday 2 January 2006, 3:04 PM") + " to " + en.In(ist).Format("3:04 PM") + " IST"
	body := host + " would like to meet you.\n\nWhen: " + when + "\nWhere: " + m.Location
	if m.Note != "" {
		body += "\n\n" + m.Note
	}
	body += "\n\nThis is about a confidential matter. Please keep this message to yourself, and tell the school office if you cannot come."
	if err := s.invite(ctx, schoolID, to, model.NotifyComplaintMeeting, "Meeting with "+host, body); err != nil {
		logger.Log.ErrorCtx(ctx, "COMPLAINT_MEETING_NOTICE_FAILED", "meeting %s set up but the invitees could not be told: %v", m.ID, err)
	}
	return s.meeting(ctx, schoolID, id, m.ID)
}

// CancelMeeting cancels a scheduled meeting and tells the invitees.
func (s *Service) CancelMeeting(ctx context.Context, schoolID, id, meetingID string, v Viewer, req CancelMeetingRequest) (*Meeting, error) {
	if _, err := s.actingHandler(ctx, schoolID, id, v); err != nil {
		return nil, err
	}
	m, err := s.repo.Meeting(ctx, schoolID, id, meetingID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "meeting not found")
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Reason) != "" {
		if err := checkText(&req.Reason, 0, 400, "reason"); err != nil {
			return nil, err
		}
	}
	now := s.now().UTC()
	actor := v.UserID
	m.CancelledBy, m.CancelledAt, m.CancelReason = &actor, &now, strings.TrimSpace(req.Reason)
	ok, err := s.repo.CancelMeeting(ctx, m)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this meeting is already cancelled")
	}
	to, err := s.repo.MeetingRecipients(ctx, schoolID, meetingID)
	if err == nil {
		host := s.hostName(ctx, schoolID, v)
		body := "The meeting with " + host + " on " + m.StartsAt.In(ist).Format("Monday 2 January 2006, 3:04 PM") + " IST is cancelled."
		if m.CancelReason != "" {
			body += "\n\n" + m.CancelReason
		}
		err = s.invite(ctx, schoolID, to, model.NotifyComplaintMeetingCancelled, "Meeting cancelled", body)
	}
	if err != nil {
		logger.Log.ErrorCtx(ctx, "COMPLAINT_MEETING_NOTICE_FAILED", "meeting %s cancelled but the invitees could not be told: %v", meetingID, err)
	}
	return s.meeting(ctx, schoolID, id, meetingID)
}

func (s *Service) meeting(ctx context.Context, schoolID, id, meetingID string) (*Meeting, error) {
	m, err := s.repo.Meeting(ctx, schoolID, id, meetingID)
	if err != nil {
		return nil, err
	}
	people, err := s.repo.MeetingPeople(ctx, schoolID, []string{meetingID})
	if err != nil {
		return nil, err
	}
	return &Meeting{ComplaintMeeting: *m, People: people}, nil
}

// hostName is how invitees see who asked for the meeting: "the principal"
// or a trustee's name.
func (s *Service) hostName(ctx context.Context, schoolID string, v Viewer) string {
	if v.Role == model.RolePrincipal {
		return "The principal"
	}
	if p, err := s.repo.Person(ctx, schoolID, v.UserID); err == nil && p.FirstName != "" {
		return p.FirstName + " (school management)"
	}
	return "The school management"
}

// invite tells invitees in the app and by email. Unlike send, the in-app
// notice links to nothing: invitees may not read the complaint.
func (s *Service) invite(ctx context.Context, schoolID string, to []repository.Recipient, kind, title, body string) error {
	if len(to) == 0 {
		return nil
	}
	school, err := s.inbox.SchoolName(ctx, schoolID)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	ns := make([]model.UserNotification, 0, len(to))
	for _, p := range to {
		ns = append(ns, model.UserNotification{ID: uuid.NewString(), SchoolID: schoolID, UserID: p.UserID, Kind: kind, Title: title, Body: body, CreatedAt: now})
		if p.Email != "" {
			sch := schoolID
			if err := s.mail.EnqueueEmail(ctx, &sch, p.Email, notify.ComplaintEmail(school, p.FirstName, title, body)); err != nil {
				return err
			}
		}
	}
	return s.inbox.AddNotifications(ctx, ns)
}
