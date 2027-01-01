// Package meeting schedules parent-teacher meetings (PTM) and keeps every
// person's in-app notification inbox.
//
// What it does, and why:
//
//   - A teacher of a division (class teacher or subject teacher) or the
//     principal schedules a meeting for the whole division or for chosen
//     students, with a title, an agenda (a list of points), a mode (in
//     person, online, phone), a place or link and a time. Schools usually
//     give each family a slot, so slotMinutes splits the meeting into
//     consecutive slots in roll-number order.
//   - Every active parent of each invited student gets an email (through the
//     notification outbox, so a mail outage never loses it) and an in-app
//     notification. A parent blocked by a court order (parent_access_blocks)
//     gets neither: ParentRepository.ContactsOf leaves them out.
//   - Parents accept or decline, with an optional note, until the meeting
//     ends. The teacher sees who is coming.
//   - A reschedule or a cancellation notifies the families again, so nobody
//     turns up to a meeting that moved.
//   - Afterwards the teacher records who attended and a short summary per
//     child; families with a summary get a notification and can read it.
//
// The web layer decides who may call what (handlers_meetings.go); this
// package checks the data: times, lengths, that every student is in the
// division, and that a meeting can only change while it is SCHEDULED.
package meeting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
)

// Limits. Text limits are in characters.
const (
	MaxTitle       = 200
	MaxAgendaItems = 20
	MaxAgendaItem  = 300
	MaxLocation    = 500
	MaxNote        = 500
	MaxSummary     = 2000
	MaxReason      = 500
	MaxInvitees    = 100            // one division at most
	MaxDuration    = 12 * time.Hour // a meeting is held within one school day
	MaxAhead       = 366 * 24 * time.Hour
	MaxSlotMinutes = 120
	InboxLimit     = 100
)

// ist is the time zone used in emails and notifications (every school is
// in India).
var ist = time.FixedZone("IST", 5*3600+1800)

// Mailer queues an email (notify.Outbox).
type Mailer interface {
	EnqueueEmail(ctx context.Context, schoolID *string, to string, msg notify.Message) error
}

// Contacts returns the active, unblocked parents of each student.
type Contacts interface {
	ContactsOf(ctx context.Context, schoolID string, studentIDs []string) (map[string][]repository.ParentContact, error)
}

// Service schedules meetings and keeps inboxes.
type Service struct {
	repo     *repository.MeetingRepository
	contacts Contacts
	mail     Mailer
	now      func() time.Time
}

// NewService builds the service.
func NewService(repo *repository.MeetingRepository, contacts Contacts, mail Mailer) *Service {
	return &Service{repo: repo, contacts: contacts, mail: mail, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// ------------------------------------------------------------- requests ---

// CreateRequest schedules a meeting.
type CreateRequest struct {
	ClassID     string   `json:"classId"`
	Title       string   `json:"title"`
	Agenda      []string `json:"agenda"`
	Mode        string   `json:"mode"`
	Location    string   `json:"location"`
	StartsAt    string   `json:"startsAt"` // RFC 3339, e.g. 2027-01-09T10:00:00+05:30
	EndsAt      string   `json:"endsAt"`
	SlotMinutes int      `json:"slotMinutes"`
	// StudentIDs invites these students of the division; empty invites
	// every student currently in it.
	StudentIDs []string `json:"studentIds,omitempty"`
}

// UpdateRequest edits or reschedules a meeting; omitted fields stay.
type UpdateRequest struct {
	Title       *string   `json:"title,omitempty"`
	Agenda      *[]string `json:"agenda,omitempty"`
	Mode        *string   `json:"mode,omitempty"`
	Location    *string   `json:"location,omitempty"`
	StartsAt    *string   `json:"startsAt,omitempty"`
	EndsAt      *string   `json:"endsAt,omitempty"`
	SlotMinutes *int      `json:"slotMinutes,omitempty"`
	// Reason, when given, is told to the families with the new time
	// ("The teacher is on exam duty"). Not stored on the meeting.
	Reason *string `json:"reason,omitempty"`
}

// RespondRequest is a parent's answer.
type RespondRequest struct {
	Response string `json:"response"` // ACCEPTED or DECLINED
	Note     string `json:"note,omitempty"`
}

// CancelRequest cancels a meeting; the reason is sent to every family.
type CancelRequest struct {
	Reason string `json:"reason"`
}

// Outcome is what happened for one student.
type Outcome struct {
	StudentID string `json:"studentId"`
	Attended  bool   `json:"attended"`
	Summary   string `json:"summary,omitempty"`
}

// OutcomeRequest records the meeting's outcome and completes it.
type OutcomeRequest struct {
	Outcomes []Outcome `json:"outcomes"`
}

// ------------------------------------------------------------- responses ---

// Invite is one invited student as the caller may see it.
type Invite struct {
	StudentID   string     `json:"studentId"`
	StudentName string     `json:"studentName"`
	SlotStart   *time.Time `json:"slotStart,omitempty"`
	SlotEnd     *time.Time `json:"slotEnd,omitempty"`
	Response    string     `json:"response"`
	RespondedAt *time.Time `json:"respondedAt,omitempty"`
	ParentNote  string     `json:"parentNote,omitempty"`
	Attended    *bool      `json:"attended,omitempty"`
	Summary     string     `json:"summary,omitempty"`
}

// Counts summarise the answers (for the teacher's screen).
type Counts struct {
	Invited  int `json:"invited"`
	Accepted int `json:"accepted"`
	Declined int `json:"declined"`
	Pending  int `json:"pending"`
	Attended int `json:"attended"`
}

// Meeting is a meeting with its agenda and the invites the caller may see.
type Meeting struct {
	model.Meeting
	Agenda  []string `json:"agenda"`
	Invites []Invite `json:"invites"`
	// Counts is filled for staff and teachers only.
	Counts *Counts `json:"counts,omitempty"`
}

// Viewer says whose view of a meeting to build.
type Viewer struct {
	// StudentIDs, when not nil, limits invites to these students (a parent's
	// children, a student themself). nil = every invite (staff, teachers).
	StudentIDs []string
}

// sees reports whether the viewer is staff (sees every invite).
func (v Viewer) staff() bool { return v.StudentIDs == nil }

// ---------------------------------------------------------------- create ---

// Create schedules a meeting, invites the students and notifies parents.
func (s *Service) Create(ctx context.Context, schoolID, organizerID string, req CreateRequest) (*Meeting, error) {
	label, err := s.repo.ClassLabel(ctx, schoolID, req.ClassID)
	if err != nil {
		return nil, notFound(err, "class not found")
	}
	m := &model.Meeting{
		ID: uuid.NewString(), SchoolID: schoolID, ClassID: req.ClassID,
		Status: model.MeetingScheduled, CreatedAt: s.now().UTC(),
	}
	m.UpdatedAt = m.CreatedAt
	if organizerID != "" {
		m.OrganizerID = &organizerID
	}
	upd := UpdateRequest{Title: &req.Title, Agenda: &req.Agenda, Mode: &req.Mode, Location: &req.Location,
		StartsAt: &req.StartsAt, EndsAt: &req.EndsAt, SlotMinutes: &req.SlotMinutes}
	if m.Mode == "" && req.Mode == "" {
		def := model.MeetingInPerson
		upd.Mode = &def
	}
	if err := s.apply(m, upd); err != nil {
		return nil, err
	}

	// Who is invited: the division, or chosen students of it.
	inDivision, err := s.repo.CurrentStudents(ctx, schoolID, req.ClassID)
	if err != nil {
		return nil, err
	}
	ids := inDivision
	if len(req.StudentIDs) > 0 {
		in := map[string]bool{}
		for _, id := range inDivision {
			in[id] = true
		}
		chosen := map[string]bool{}
		for _, id := range req.StudentIDs {
			if !in[id] {
				return nil, invalid("every student must currently be in this class division")
			}
			chosen[id] = true
		}
		// Keep register order for slots.
		ids = ids[:0:0]
		for _, id := range inDivision {
			if chosen[id] {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil, invalid("the class division has no students to invite")
	}
	if len(ids) > MaxInvitees {
		return nil, invalid(fmt.Sprintf("at most %d students per meeting", MaxInvitees))
	}
	if err := fitSlots(m, len(ids)); err != nil {
		return nil, err
	}
	invites := make([]model.MeetingInvite, len(ids))
	for i, id := range ids {
		invites[i] = model.MeetingInvite{MeetingID: m.ID, SchoolID: schoolID, StudentUserID: id, Response: model.InvitePending}
	}
	assignSlots(m, invites)
	if err := s.repo.CreateWithInvites(ctx, m, invites); err != nil {
		return nil, translate(err)
	}
	if err := s.notify(ctx, m, label, ids, model.NotifyMeetingInvite, ""); err != nil {
		return nil, err
	}
	return s.Get(ctx, schoolID, m.ID, Viewer{})
}

// apply validates and copies the fields of req that are set.
func (s *Service) apply(m *model.Meeting, req UpdateRequest) error {
	if req.Title != nil {
		if err := checkText(req.Title, 3, MaxTitle, "title"); err != nil {
			return err
		}
		m.Title = *req.Title
	}
	if req.Agenda != nil {
		agenda, err := cleanAgenda(*req.Agenda)
		if err != nil {
			return err
		}
		b, _ := json.Marshal(agenda)
		m.AgendaJSON = string(b)
	}
	if req.Mode != nil {
		mode := strings.ToUpper(strings.TrimSpace(*req.Mode))
		switch mode {
		case model.MeetingInPerson, model.MeetingOnline, model.MeetingPhone:
			m.Mode = mode
		default:
			return invalid("mode must be IN_PERSON, ONLINE or PHONE")
		}
	}
	if req.Location != nil {
		if err := checkText(req.Location, 0, MaxLocation, "location"); err != nil {
			return err
		}
		m.Location = *req.Location
	}
	if m.Mode == model.MeetingOnline && !strings.HasPrefix(m.Location, "https://") {
		// A link families click must be https; anything else is a phishing risk.
		return invalid("an ONLINE meeting needs an https:// meeting link in location")
	}
	if req.StartsAt != nil {
		t, err := parseTime(*req.StartsAt, "startsAt")
		if err != nil {
			return err
		}
		m.StartsAt = t
	}
	if req.EndsAt != nil {
		t, err := parseTime(*req.EndsAt, "endsAt")
		if err != nil {
			return err
		}
		m.EndsAt = t
	}
	if req.SlotMinutes != nil {
		if *req.SlotMinutes < 0 || *req.SlotMinutes > MaxSlotMinutes {
			return invalid(fmt.Sprintf("slotMinutes must be 0 to %d", MaxSlotMinutes))
		}
		m.SlotMinutes = *req.SlotMinutes
	}
	if req.StartsAt != nil || req.EndsAt != nil {
		now := s.now()
		switch {
		case !m.EndsAt.After(m.StartsAt):
			return invalid("endsAt must be after startsAt")
		case m.EndsAt.Sub(m.StartsAt) > MaxDuration:
			return invalid("a meeting can last at most 12 hours")
		case !m.StartsAt.After(now):
			return invalid("startsAt must be in the future")
		case m.StartsAt.Sub(now) > MaxAhead:
			return invalid("a meeting can be scheduled at most a year ahead")
		}
	}
	return nil
}

// fitSlots checks that n slots fit in the meeting.
func fitSlots(m *model.Meeting, n int) error {
	if m.SlotMinutes == 0 {
		return nil
	}
	need := time.Duration(n*m.SlotMinutes) * time.Minute
	if need > m.EndsAt.Sub(m.StartsAt) {
		return invalid(fmt.Sprintf("%d slots of %d minutes need %s; lengthen the meeting or shorten the slots",
			n, m.SlotMinutes, hoursMinutes(need)))
	}
	return nil
}

// assignSlots gives each invite its slot, in order (nil slots when the
// meeting has no slots: everybody comes at the start).
func assignSlots(m *model.Meeting, invites []model.MeetingInvite) {
	for i := range invites {
		if m.SlotMinutes == 0 {
			invites[i].SlotStart, invites[i].SlotEnd = nil, nil
			continue
		}
		start := m.StartsAt.Add(time.Duration(i*m.SlotMinutes) * time.Minute).UTC()
		end := start.Add(time.Duration(m.SlotMinutes) * time.Minute)
		invites[i].SlotStart, invites[i].SlotEnd = &start, &end
	}
}

// ----------------------------------------------------------------- read ---

// Get returns a meeting as the viewer may see it.
func (s *Service) Get(ctx context.Context, schoolID, id string, v Viewer) (*Meeting, error) {
	m, err := s.repo.Get(ctx, schoolID, id)
	if err != nil {
		return nil, notFound(err, "meeting not found")
	}
	rows, err := s.repo.Invites(ctx, schoolID, id, v.StudentIDs)
	if err != nil {
		return nil, err
	}
	if !v.staff() && len(rows) == 0 {
		// A family whose child is not invited does not learn the meeting exists.
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "meeting not found")
	}
	return build(m, rows, v), nil
}

// List returns meetings with the invites the viewer may see.
func (s *Service) List(ctx context.Context, schoolID string, f repository.MeetingFilter, v Viewer) ([]Meeting, error) {
	if !v.staff() {
		f.StudentIDs = v.StudentIDs
	}
	ms, err := s.repo.List(ctx, schoolID, f)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ms))
	for i := range ms {
		ids[i] = ms[i].ID
	}
	inv, err := s.repo.InvitesOf(ctx, schoolID, ids, v.StudentIDs)
	if err != nil {
		return nil, err
	}
	out := make([]Meeting, 0, len(ms))
	for i := range ms {
		out = append(out, *build(&ms[i], inv[ms[i].ID], v))
	}
	return out, nil
}

func build(m *model.Meeting, rows []repository.InviteRow, v Viewer) *Meeting {
	out := &Meeting{Meeting: *m, Agenda: []string{}, Invites: make([]Invite, 0, len(rows))}
	_ = json.Unmarshal([]byte(m.AgendaJSON), &out.Agenda)
	c := Counts{}
	for _, r := range rows {
		out.Invites = append(out.Invites, Invite{
			StudentID: r.StudentUserID, StudentName: strings.TrimSpace(r.FirstName + " " + r.LastName),
			SlotStart: r.SlotStart, SlotEnd: r.SlotEnd, Response: r.Response, RespondedAt: r.RespondedAt,
			ParentNote: r.ParentNote, Attended: r.Attended, Summary: r.Summary,
		})
		c.Invited++
		switch r.Response {
		case model.InviteAccepted:
			c.Accepted++
		case model.InviteDeclined:
			c.Declined++
		default:
			c.Pending++
		}
		if r.Attended != nil && *r.Attended {
			c.Attended++
		}
	}
	if v.staff() {
		out.Counts = &c
	}
	return out
}

// --------------------------------------------------------------- change ---

// Update edits or reschedules a SCHEDULED meeting. A change of time, place
// or mode notifies every invited family again.
func (s *Service) Update(ctx context.Context, schoolID, id string, req UpdateRequest) (*Meeting, error) {
	m, err := s.scheduled(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	before := *m
	if err := s.apply(m, req); err != nil {
		return nil, err
	}
	reason := ""
	if req.Reason != nil {
		reason = *req.Reason
		if err := checkText(&reason, 0, MaxReason, "reason"); err != nil {
			return nil, err
		}
	}
	rows, err := s.repo.Invites(ctx, schoolID, id, nil)
	if err != nil {
		return nil, err
	}
	if err := fitSlots(m, len(rows)); err != nil {
		return nil, err
	}
	m.UpdatedAt = s.now().UTC()
	if err := s.repo.Save(ctx, m); err != nil {
		return nil, translate(err)
	}
	moved := !m.StartsAt.Equal(before.StartsAt) || !m.EndsAt.Equal(before.EndsAt) || m.SlotMinutes != before.SlotMinutes
	if moved {
		invites := make([]model.MeetingInvite, len(rows))
		for i, r := range rows {
			invites[i] = r.MeetingInvite
		}
		assignSlots(m, invites)
		// A new date or time asks every family again: an answer given for
		// the old time no longer holds.
		reask := !m.StartsAt.Equal(before.StartsAt) || !m.EndsAt.Equal(before.EndsAt)
		if err := s.repo.SetSlots(ctx, schoolID, id, invites, reask); err != nil {
			return nil, err
		}
	}
	if moved || m.Location != before.Location || m.Mode != before.Mode {
		label, err := s.repo.ClassLabel(ctx, schoolID, m.ClassID)
		if err != nil {
			return nil, err
		}
		if err := s.notify(ctx, m, label, studentIDs(rows), model.NotifyMeetingUpdated, reason); err != nil {
			return nil, err
		}
	}
	return s.Get(ctx, schoolID, id, Viewer{})
}

// Cancel cancels a SCHEDULED meeting and tells every invited family.
func (s *Service) Cancel(ctx context.Context, schoolID, id, reason string) (*Meeting, error) {
	m, err := s.scheduled(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if err := checkText(&reason, 3, MaxReason, "reason"); err != nil {
		return nil, err
	}
	m.Status, m.CancelReason, m.UpdatedAt = model.MeetingCancelled, reason, s.now().UTC()
	if err := s.repo.Save(ctx, m); err != nil {
		return nil, translate(err)
	}
	rows, err := s.repo.Invites(ctx, schoolID, id, nil)
	if err != nil {
		return nil, err
	}
	label, err := s.repo.ClassLabel(ctx, schoolID, m.ClassID)
	if err != nil {
		return nil, err
	}
	if err := s.notify(ctx, m, label, studentIDs(rows), model.NotifyMeetingCancelled, reason); err != nil {
		return nil, err
	}
	return s.Get(ctx, schoolID, id, Viewer{})
}

// Respond records a parent's answer for one child. The web layer has
// already checked that the parent is linked to the student.
func (s *Service) Respond(ctx context.Context, schoolID, id, studentID, parentID string, req RespondRequest) (*Meeting, error) {
	m, err := s.scheduled(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if !s.now().Before(m.EndsAt) {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the meeting is over")
	}
	resp := strings.ToUpper(strings.TrimSpace(req.Response))
	if resp != model.InviteAccepted && resp != model.InviteDeclined {
		return nil, invalid("response must be ACCEPTED or DECLINED")
	}
	if err := checkText(&req.Note, 0, MaxNote, "note"); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	ok, err := s.repo.UpdateInvite(ctx, schoolID, id, studentID, map[string]interface{}{
		"response": resp, "parent_note": req.Note, "responded_by": parentID, "responded_at": now,
	})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "this student is not invited to the meeting")
	}
	return s.Get(ctx, schoolID, id, Viewer{StudentIDs: []string{studentID}})
}

// RecordOutcome records attendance and summaries and completes the meeting.
// It may be called again to correct them. Families that get a summary for
// the first time are notified.
func (s *Service) RecordOutcome(ctx context.Context, schoolID, id string, req OutcomeRequest) (*Meeting, error) {
	m, err := s.repo.Get(ctx, schoolID, id)
	if err != nil {
		return nil, notFound(err, "meeting not found")
	}
	if m.Status == model.MeetingCancelled {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the meeting was cancelled")
	}
	if s.now().Before(m.StartsAt) {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the meeting has not started yet")
	}
	if len(req.Outcomes) == 0 || len(req.Outcomes) > MaxInvitees {
		return nil, invalid(fmt.Sprintf("send 1 to %d outcomes", MaxInvitees))
	}
	rows, err := s.repo.Invites(ctx, schoolID, id, nil)
	if err != nil {
		return nil, err
	}
	had := map[string]string{}
	for _, r := range rows {
		had[r.StudentUserID] = r.Summary
	}
	var newSummary []string
	seen := map[string]bool{}
	for i := range req.Outcomes {
		o := &req.Outcomes[i]
		prev, invited := had[o.StudentID]
		if !invited {
			return nil, invalid("every outcome must name an invited student")
		}
		if seen[o.StudentID] {
			return nil, invalid("a student is named twice")
		}
		seen[o.StudentID] = true
		if err := checkText(&o.Summary, 0, MaxSummary, "summary"); err != nil {
			return nil, err
		}
		if o.Summary != "" && prev == "" {
			newSummary = append(newSummary, o.StudentID)
		}
	}
	for _, o := range req.Outcomes {
		attended := o.Attended
		if _, err := s.repo.UpdateInvite(ctx, schoolID, id, o.StudentID, map[string]interface{}{
			"attended": &attended, "summary": o.Summary,
		}); err != nil {
			return nil, err
		}
	}
	if m.Status != model.MeetingCompleted {
		m.Status, m.UpdatedAt = model.MeetingCompleted, s.now().UTC()
		if err := s.repo.Save(ctx, m); err != nil {
			return nil, translate(err)
		}
	}
	if len(newSummary) > 0 {
		label, err := s.repo.ClassLabel(ctx, schoolID, m.ClassID)
		if err != nil {
			return nil, err
		}
		if err := s.notify(ctx, m, label, newSummary, model.NotifyMeetingSummary, ""); err != nil {
			return nil, err
		}
	}
	return s.Get(ctx, schoolID, id, Viewer{})
}

// ClassOf returns the meeting's division (for the web layer's checks).
func (s *Service) ClassOf(ctx context.Context, schoolID, id string) (string, error) {
	m, err := s.repo.Get(ctx, schoolID, id)
	if err != nil {
		return "", notFound(err, "meeting not found")
	}
	return m.ClassID, nil
}

func (s *Service) scheduled(ctx context.Context, schoolID, id string) (*model.Meeting, error) {
	m, err := s.repo.Get(ctx, schoolID, id)
	if err != nil {
		return nil, notFound(err, "meeting not found")
	}
	if m.Status != model.MeetingScheduled {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the meeting is "+strings.ToLower(m.Status))
	}
	return m, nil
}

// --------------------------------------------------------- notification ---

// notify sends each parent of the students one email and one in-app
// notification. A parent of two invited children gets one message naming
// both. Students with no reachable parent are skipped silently: the
// teacher's screen shows their invite as PENDING.
func (s *Service) notify(ctx context.Context, m *model.Meeting, label string, studentIDs []string, kind, reason string) error {
	if len(studentIDs) == 0 {
		return nil
	}
	contacts, err := s.contacts.ContactsOf(ctx, m.SchoolID, studentIDs)
	if err != nil {
		return err
	}
	school, err := s.repo.SchoolName(ctx, m.SchoolID)
	if err != nil {
		return err
	}
	rows, err := s.repo.Invites(ctx, m.SchoolID, m.ID, studentIDs)
	if err != nil {
		return err
	}
	byStudent := map[string]repository.InviteRow{}
	for _, r := range rows {
		byStudent[r.StudentUserID] = r
	}
	type family struct {
		contact  repository.ParentContact
		children []repository.InviteRow
	}
	families := map[string]*family{}
	for _, sid := range studentIDs {
		for _, c := range contacts[sid] {
			f := families[c.UserID]
			if f == nil {
				f = &family{contact: c}
				families[c.UserID] = f
			}
			if r, ok := byStudent[sid]; ok {
				f.children = append(f.children, r)
			}
		}
	}
	parentIDs := make([]string, 0, len(families))
	for id := range families {
		parentIDs = append(parentIDs, id)
	}
	sort.Strings(parentIDs)
	now := s.now().UTC()
	inbox := make([]model.UserNotification, 0, len(families))
	schoolID := m.SchoolID
	for _, pid := range parentIDs {
		f := families[pid]
		title, body := message(m, label, f.children, kind, reason)
		inbox = append(inbox, model.UserNotification{
			ID: uuid.NewString(), SchoolID: m.SchoolID, UserID: pid, Kind: kind,
			Title: title, Body: body, LinkType: "MEETING", LinkID: m.ID, CreatedAt: now,
		})
		if f.contact.Email != "" {
			mail := notify.MeetingEmail(school, f.contact.FirstName, title, body)
			if err := s.mail.EnqueueEmail(ctx, &schoolID, f.contact.Email, mail); err != nil {
				return err
			}
		}
	}
	return s.repo.AddNotifications(ctx, inbox)
}

// message writes the notification text for one family.
func message(m *model.Meeting, label string, children []repository.InviteRow, kind, reason string) (title, body string) {
	when := m.StartsAt.In(ist).Format("Mon 2 Jan 2006, 3:04 PM")
	var b strings.Builder
	switch kind {
	case model.NotifyMeetingInvite:
		title = "Parent-teacher meeting: " + m.Title
		fmt.Fprintf(&b, "You are invited to a parent-teacher meeting for %s on %s IST.\n", label, when)
	case model.NotifyMeetingUpdated:
		title = "Meeting changed: " + m.Title
		fmt.Fprintf(&b, "The parent-teacher meeting for %s has changed. It is now on %s IST.\n", label, when)
		if reason != "" {
			fmt.Fprintf(&b, "Reason: %s\n", reason)
		}
		b.WriteString("Please confirm again whether you can come.\n")
	case model.NotifyMeetingCancelled:
		title = "Meeting cancelled: " + m.Title
		fmt.Fprintf(&b, "The parent-teacher meeting for %s on %s IST is cancelled. Reason: %s\n", label, when, reason)
		return title, b.String()
	case model.NotifyMeetingSummary:
		title = "Meeting notes: " + m.Title
		fmt.Fprintf(&b, "The teacher has shared notes from the parent-teacher meeting for %s. Open the app to read them.\n", label)
		return title, b.String()
	}
	switch m.Mode {
	case model.MeetingOnline:
		fmt.Fprintf(&b, "Online meeting link: %s\n", m.Location)
	case model.MeetingPhone:
		b.WriteString("The teacher will call you.")
		if m.Location != "" {
			b.WriteString(" " + m.Location)
		}
		b.WriteString("\n")
	default:
		if m.Location != "" {
			fmt.Fprintf(&b, "Place: %s\n", m.Location)
		}
	}
	for _, c := range children {
		name := strings.TrimSpace(c.FirstName + " " + c.LastName)
		if c.SlotStart != nil {
			fmt.Fprintf(&b, "%s: your slot is %s to %s.\n", name,
				c.SlotStart.In(ist).Format("3:04 PM"), c.SlotEnd.In(ist).Format("3:04 PM"))
		}
	}
	var agenda []string
	_ = json.Unmarshal([]byte(m.AgendaJSON), &agenda)
	if len(agenda) > 0 {
		b.WriteString("Agenda:\n")
		for i, a := range agenda {
			fmt.Fprintf(&b, "%d. %s\n", i+1, a)
		}
	}
	b.WriteString("Please accept or decline in the app.")
	return title, b.String()
}

// ---------------------------------------------------------------- inbox ---

// Inbox is a person's notifications with the unread count.
type Inbox struct {
	Unread        int64                    `json:"unread"`
	Notifications []model.UserNotification `json:"notifications"`
}

// ListInbox returns a person's newest notifications.
func (s *Service) ListInbox(ctx context.Context, schoolID, userID string, unreadOnly bool) (*Inbox, error) {
	ns, err := s.repo.Inbox(ctx, schoolID, userID, unreadOnly, InboxLimit)
	if err != nil {
		return nil, err
	}
	n, err := s.repo.UnreadCount(ctx, schoolID, userID)
	if err != nil {
		return nil, err
	}
	return &Inbox{Unread: n, Notifications: ns}, nil
}

// UnreadCount returns the badge number.
func (s *Service) UnreadCount(ctx context.Context, schoolID, userID string) (int64, error) {
	return s.repo.UnreadCount(ctx, schoolID, userID)
}

// MarkRead marks one notification read; another person's is "not found".
func (s *Service) MarkRead(ctx context.Context, schoolID, userID, id string) error {
	ok, err := s.repo.NotificationExists(ctx, schoolID, userID, id)
	if err != nil {
		return err
	}
	if !ok {
		return apperrors.WithMessage(apperrors.ErrNotFound, "notification not found")
	}
	_, err = s.repo.MarkRead(ctx, schoolID, userID, id, s.now().UTC())
	return err
}

// MarkAllRead marks every notification of the person read.
func (s *Service) MarkAllRead(ctx context.Context, schoolID, userID string) (int64, error) {
	return s.repo.MarkRead(ctx, schoolID, userID, "", s.now().UTC())
}

// -------------------------------------------------------------- helpers ---

func studentIDs(rows []repository.InviteRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.StudentUserID
	}
	return out
}

func cleanAgenda(items []string) ([]string, error) {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if err := checkText(&it, 0, MaxAgendaItem, "agenda item"); err != nil {
			return nil, err
		}
		if it != "" {
			out = append(out, it)
		}
	}
	if len(out) > MaxAgendaItems {
		return nil, invalid(fmt.Sprintf("at most %d agenda items", MaxAgendaItems))
	}
	return out, nil
}

func parseTime(v, name string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(v))
	if err != nil {
		return time.Time{}, invalid(name + " must be an RFC 3339 time, e.g. 2027-01-09T10:00:00+05:30")
	}
	return t.UTC(), nil
}

func invalid(msg string) error { return apperrors.WithMessage(apperrors.ErrInvalidPayload, msg) }

// checkText trims v and checks its length and that it has no control
// characters other than newlines and tabs.
func checkText(v *string, min, max int, name string) error {
	*v = strings.TrimSpace(*v)
	n := utf8.RuneCountInString(*v)
	if n < min || n > max {
		if min == 0 {
			return invalid(fmt.Sprintf("%s must be at most %d characters", name, max))
		}
		return invalid(fmt.Sprintf("%s must be %d to %d characters", name, min, max))
	}
	for _, r := range *v {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return invalid(name + " contains control characters")
		}
	}
	return nil
}

func notFound(err error, msg string) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperrors.WithMessage(apperrors.ErrNotFound, msg)
	}
	return err
}

func translate(err error) error { return apperrors.TranslateDBError(err) }

// hoursMinutes reads a duration the way people say it: "3 h 20 min".
func hoursMinutes(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	switch {
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}
