package meeting

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
	"vidhya-service/src/testutil"
)

// Unit tests of the meeting rules, with fake parent contacts and a fake
// mailer. The HTTP tests (src/web/meetings_http_test.go) cover who may call
// what; these cover the data rules.

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

type fakeContacts map[string][]repository.ParentContact

func (f fakeContacts) ContactsOf(_ context.Context, _ string, ids []string) (map[string][]repository.ParentContact, error) {
	out := map[string][]repository.ParentContact{}
	for _, id := range ids {
		out[id] = f[id]
	}
	return out, nil
}

type fakeMailer struct{ sent []notify.Message }

func (f *fakeMailer) EnqueueEmail(_ context.Context, _ *string, _ string, msg notify.Message) error {
	f.sent = append(f.sent, msg)
	return nil
}

var clock = time.Date(2027, 1, 4, 4, 30, 0, 0, time.UTC) // Mon 10:00 IST

func setup(t *testing.T) (*Service, *fakeMailer) {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RoleParent, "pa", "pb")
	testutil.Users(t, db, "s1", model.RoleTeacher, "t1")
	testutil.Classes(t, db, "s1", "c1", "c2")
	testutil.Classes(t, db, "s2", "c9")
	testutil.Students(t, db, "s1", "c1", "a", "b")
	testutil.Students(t, db, "s1", "c2", "c")
	testutil.Students(t, db, "s2", "c9", "z")
	mail := &fakeMailer{}
	contacts := fakeContacts{
		"a": {{UserID: "pa", FirstName: "Asha", Email: "pa@x.test"}},
		"b": {{UserID: "pa", FirstName: "Asha", Email: "pa@x.test"}, {UserID: "pb", FirstName: "Bala"}}, // pb has no email
	}
	s := NewService(repository.NewMeetingRepository(db), contacts, mail)
	s.SetClock(func() time.Time { return clock })
	return s, mail
}

func req(class string, start time.Time, slot int) CreateRequest {
	return CreateRequest{
		ClassID: class, Title: "Term 1 PTM", Agenda: []string{" Results ", "", "Attendance"},
		Location: "Room 12", StartsAt: start.Format(time.RFC3339), EndsAt: start.Add(time.Hour).Format(time.RFC3339),
		SlotMinutes: slot,
	}
}

func TestCreateSlotsAndOneMessagePerFamily(t *testing.T) {
	s, mail := setup(t)
	ctx := context.Background()
	start := clock.Add(48 * time.Hour)
	m, err := s.Create(ctx, "s1", "t1", req("c1", start, 20))
	require.NoError(t, err)
	require.Equal(t, model.MeetingInPerson, m.Mode, "default mode")
	require.Equal(t, []string{"Results", "Attendance"}, m.Agenda, "agenda trimmed, blanks dropped")
	require.Len(t, m.Invites, 2)
	require.True(t, m.Invites[0].SlotStart.Equal(start))
	require.True(t, m.Invites[1].SlotStart.Equal(start.Add(20*time.Minute)))
	require.True(t, m.Invites[1].SlotEnd.Equal(start.Add(40*time.Minute)))

	// pa is the parent of a and b: one email naming both children; pb has
	// no email but still gets the in-app notification.
	require.Len(t, mail.sent, 1)
	require.Contains(t, mail.sent[0].Subject, "Term 1 PTM")
	require.Contains(t, mail.sent[0].Body, "Dear Asha")
	require.Contains(t, mail.sent[0].Body, "Wed 6 Jan 2027, 10:00 AM IST")
	require.Equal(t, 2, strings.Count(mail.sent[0].Body, "your slot is"))
	in, err := s.ListInbox(ctx, "s1", "pb", false)
	require.NoError(t, err)
	require.EqualValues(t, 1, in.Unread)
	require.Equal(t, 1, strings.Count(in.Notifications[0].Body, "your slot is"), "pb is only b's parent")

	// Chosen students keep register order; a student of another division
	// is refused.
	r := req("c1", start, 0)
	r.StudentIDs = []string{"b"}
	m2, err := s.Create(ctx, "s1", "t1", r)
	require.NoError(t, err)
	require.Len(t, m2.Invites, 1)
	require.Nil(t, m2.Invites[0].SlotStart)
	r.StudentIDs = []string{"c"}
	_, err = s.Create(ctx, "s1", "t1", r)
	require.Equal(t, "INVALID_PAYLOAD", code(err))
}

func TestCreateValidation(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	start := clock.Add(24 * time.Hour)
	for name, mut := range map[string]func(*CreateRequest){
		"past": func(r *CreateRequest) { r.StartsAt = clock.Add(-time.Minute).Format(time.RFC3339) },
		"now":  func(r *CreateRequest) { r.StartsAt = clock.Format(time.RFC3339) },
		"over a year": func(r *CreateRequest) {
			r.StartsAt = clock.Add(400 * 24 * time.Hour).Format(time.RFC3339)
			r.EndsAt = clock.Add(400*24*time.Hour + time.Hour).Format(time.RFC3339)
		},
		"end before":     func(r *CreateRequest) { r.EndsAt = r.StartsAt },
		"too long":       func(r *CreateRequest) { r.EndsAt = start.Add(13 * time.Hour).Format(time.RFC3339) },
		"slots overflow": func(r *CreateRequest) { r.SlotMinutes = 31 },
		"negative slot":  func(r *CreateRequest) { r.SlotMinutes = -1 },
		"title":          func(r *CreateRequest) { r.Title = "  " },
		"control char":   func(r *CreateRequest) { r.Title = "PTM\x00" },
		"online http":    func(r *CreateRequest) { r.Mode = "online"; r.Location = "http://x" },
		"mode":           func(r *CreateRequest) { r.Mode = "VISIT" },
		"agenda count":   func(r *CreateRequest) { r.Agenda = make([]string, 21); fill(r.Agenda) },
	} {
		r := req("c1", start, 0)
		mut(&r)
		_, err := s.Create(ctx, "s1", "t1", r)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	// Another school's class and an empty division.
	_, err := s.Create(ctx, "s1", "t1", req("c9", start, 0))
	require.Equal(t, "NOT_FOUND", code(err))
	_, err = s.Create(ctx, "s2", "", req("c9", start, 0))
	require.NoError(t, err, "s2's own class works")
}

func fill(xs []string) {
	for i := range xs {
		xs[i] = "item"
	}
}

func TestUpdateCancelRespondOutcome(t *testing.T) {
	s, mail := setup(t)
	ctx := context.Background()
	start := clock.Add(48 * time.Hour)
	m, err := s.Create(ctx, "s1", "t1", req("c1", start, 10))
	require.NoError(t, err)
	sent := len(mail.sent)

	// Another school cannot reach it.
	_, err = s.Get(ctx, "s2", m.ID, Viewer{})
	require.Equal(t, "NOT_FOUND", code(err))
	// A family whose child is not invited does not see it.
	_, err = s.Get(ctx, "s1", m.ID, Viewer{StudentIDs: []string{"c"}})
	require.Equal(t, "NOT_FOUND", code(err))
	v, err := s.Get(ctx, "s1", m.ID, Viewer{StudentIDs: []string{"b"}})
	require.NoError(t, err)
	require.Len(t, v.Invites, 1)
	require.Nil(t, v.Counts)

	// Title only: no new messages. Move it: slots move, families told.
	title := "Term 1 parent-teacher meeting"
	_, err = s.Update(ctx, "s1", m.ID, UpdateRequest{Title: &title})
	require.NoError(t, err)
	require.Len(t, mail.sent, sent)
	later := start.Add(time.Hour).Format(time.RFC3339)
	laterEnd := start.Add(2 * time.Hour).Format(time.RFC3339)
	up, err := s.Update(ctx, "s1", m.ID, UpdateRequest{StartsAt: &later, EndsAt: &laterEnd})
	require.NoError(t, err)
	require.True(t, up.Invites[0].SlotStart.Equal(start.Add(time.Hour)))
	require.Len(t, mail.sent, sent+1)
	require.Contains(t, mail.sent[sent].Subject, "Meeting changed")
	// Slots must still fit.
	big := 45
	_, err = s.Update(ctx, "s1", m.ID, UpdateRequest{SlotMinutes: &big})
	require.Equal(t, "INVALID_PAYLOAD", code(err))

	// Respond.
	_, err = s.Respond(ctx, "s1", m.ID, "c", "pa", RespondRequest{Response: "ACCEPTED"})
	require.Equal(t, "NOT_FOUND", code(err))
	_, err = s.Respond(ctx, "s1", m.ID, "a", "pa", RespondRequest{Response: "SOON"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	r, err := s.Respond(ctx, "s1", m.ID, "a", "pa", RespondRequest{Response: "declined", Note: " Out of town "})
	require.NoError(t, err)
	require.Equal(t, model.InviteDeclined, r.Invites[0].Response)
	require.Equal(t, "Out of town", r.Invites[0].ParentNote)

	// Outcome: not before it starts; then only invited students, no repeats.
	o := OutcomeRequest{Outcomes: []Outcome{{StudentID: "b", Attended: true, Summary: "Doing well."}}}
	_, err = s.RecordOutcome(ctx, "s1", m.ID, o)
	require.Equal(t, "CONFLICT", code(err))
	s.SetClock(func() time.Time { return start.Add(3 * time.Hour) })
	_, err = s.Respond(ctx, "s1", m.ID, "a", "pa", RespondRequest{Response: "ACCEPTED"})
	require.Equal(t, "CONFLICT", code(err), "the meeting is over")
	_, err = s.RecordOutcome(ctx, "s1", m.ID, OutcomeRequest{Outcomes: []Outcome{{StudentID: "c"}}})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = s.RecordOutcome(ctx, "s1", m.ID, OutcomeRequest{Outcomes: []Outcome{{StudentID: "b"}, {StudentID: "b"}}})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = s.RecordOutcome(ctx, "s1", m.ID, OutcomeRequest{})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	sent = len(mail.sent)
	done, err := s.RecordOutcome(ctx, "s1", m.ID, o)
	require.NoError(t, err)
	require.Equal(t, model.MeetingCompleted, done.Status)
	require.Equal(t, 1, done.Counts.Attended)
	require.Len(t, mail.sent, sent+1, "b's parent with an email is told about notes")
	// A correction does not notify again.
	o.Outcomes[0].Summary = "Doing well; read more."
	_, err = s.RecordOutcome(ctx, "s1", m.ID, o)
	require.NoError(t, err)
	require.Len(t, mail.sent, sent+1)
	_, err = s.Cancel(ctx, "s1", m.ID, "late cancel")
	require.Equal(t, "CONFLICT", code(err))

	// Cancel another meeting.
	s.SetClock(func() time.Time { return clock })
	m2, err := s.Create(ctx, "s1", "t1", req("c1", start, 0))
	require.NoError(t, err)
	_, err = s.Cancel(ctx, "s1", m2.ID, "")
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	c, err := s.Cancel(ctx, "s1", m2.ID, "Exam schedule changed")
	require.NoError(t, err)
	require.Equal(t, model.MeetingCancelled, c.Status)
	require.Contains(t, mail.sent[len(mail.sent)-1].Body, "Exam schedule changed")
	_, err = s.RecordOutcome(ctx, "s1", m2.ID, o)
	require.Equal(t, "CONFLICT", code(err))

	// Lists: by division, by student, by status.
	all, err := s.List(ctx, "s1", repository.MeetingFilter{}, Viewer{})
	require.NoError(t, err)
	require.Len(t, all, 2)
	none, err := s.List(ctx, "s1", repository.MeetingFilter{ClassIDs: []string{}}, Viewer{})
	require.NoError(t, err)
	require.Empty(t, none)
	fam, err := s.List(ctx, "s1", repository.MeetingFilter{Status: model.MeetingCancelled}, Viewer{StudentIDs: []string{"a"}})
	require.NoError(t, err)
	require.Len(t, fam, 1)
	require.Len(t, fam[0].Invites, 1)
	other, err := s.List(ctx, "s1", repository.MeetingFilter{}, Viewer{StudentIDs: []string{"c"}})
	require.NoError(t, err)
	require.Empty(t, other)
}

func TestInbox(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	_, err := s.Create(ctx, "s1", "t1", req("c1", clock.Add(24*time.Hour), 0))
	require.NoError(t, err)
	in, err := s.ListInbox(ctx, "s1", "pa", false)
	require.NoError(t, err)
	require.Len(t, in.Notifications, 1)
	id := in.Notifications[0].ID
	require.Equal(t, "NOT_FOUND", code(s.MarkRead(ctx, "s1", "pb", id)), "someone else's notification")
	require.Equal(t, "NOT_FOUND", code(s.MarkRead(ctx, "s2", "pa", id)), "another school")
	require.NoError(t, s.MarkRead(ctx, "s1", "pa", id))
	n, err := s.UnreadCount(ctx, "s1", "pa")
	require.NoError(t, err)
	require.Zero(t, n)
	un, err := s.ListInbox(ctx, "s1", "pa", true)
	require.NoError(t, err)
	require.Empty(t, un.Notifications)
	k, err := s.MarkAllRead(ctx, "s1", "pb")
	require.NoError(t, err)
	require.EqualValues(t, 1, k)
}

func TestHoursMinutesReadsLikePeopleSayIt(t *testing.T) {
	for d, want := range map[time.Duration]string{
		20 * time.Minute:             "20 min",
		2 * time.Hour:                "2 h",
		3*time.Hour + 20*time.Minute: "3 h 20 min",
		3*time.Hour + 20*time.Minute + 29*time.Second: "3 h 20 min",
	} {
		if got := hoursMinutes(d); got != want {
			t.Errorf("hoursMinutes(%v) = %q, want %q", d, got, want)
		}
	}
}
