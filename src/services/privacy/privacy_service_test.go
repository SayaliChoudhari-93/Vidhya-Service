package privacy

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

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

type fakeSettings struct{ st model.SchoolSettings }

func (f fakeSettings) Get(context.Context, string) (model.SchoolSettings, error) { return f.st, nil }

type fakeContacts map[string][]repository.ParentContact

func (f fakeContacts) ContactsOf(_ context.Context, _ string, ids []string) (map[string][]repository.ParentContact, error) {
	out := map[string][]repository.ParentContact{}
	for _, id := range ids {
		out[id] = f[id]
	}
	return out, nil
}

type sentMail struct {
	to  string
	msg notify.Message
}

type fakeMailer struct{ sent []sentMail }

func (f *fakeMailer) EnqueueEmail(_ context.Context, _ *string, to string, msg notify.Message) error {
	f.sent = append(f.sent, sentMail{to, msg})
	return nil
}

var clock = time.Date(2027, 1, 10, 4, 0, 0, 0, time.UTC) // 09:30 IST

const body = "We collect your child's name, date of birth, contact details, attendance and marks to run the school."

func setup(t *testing.T) (*Service, *fakeMailer) {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RolePrincipal, "p1")
	testutil.Users(t, db, "s1", model.RoleParent, "par")
	testutil.Classes(t, db, "s1", "c1", "c2")
	testutil.Classes(t, db, "s2", "c9")
	testutil.Students(t, db, "s1", "c1", "a", "b")
	testutil.Students(t, db, "s1", "c2", "c")
	testutil.Students(t, db, "s2", "c9", "z")
	m := &fakeMailer{}
	contacts := fakeContacts{
		"a": {{UserID: "par", Email: "parent@x.test"}},
		"b": {{UserID: "par", Email: "parent@x.test"}}, // the same parent: one email
		"c": {{UserID: "q", Email: ""}},
	}
	st := fakeSettings{model.SchoolSettings{GrievanceOfficerName: "Mrs. Rao", GrievanceOfficerEmail: "g@s1.test"}}
	s := NewService(repository.NewPrivacyRepository(db), contacts, st, m)
	s.SetClock(func() time.Time { return clock })
	return s, m
}

func TestNotices(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	_, err := s.CurrentNotice(ctx, "s1", "en")
	require.Equal(t, "NOT_FOUND", code(err))

	for name, req := range map[string]PublishNoticeRequest{
		"none":        {},
		"no English":  {Texts: []NoticeText{{Language: "hi", Title: "सूचना", Body: body}}},
		"unknown":     {Texts: []NoticeText{{Language: "en", Title: "Notice", Body: body}, {Language: "xx", Title: "Notice", Body: body}}},
		"short body":  {Texts: []NoticeText{{Language: "en", Title: "Notice", Body: "short"}}},
		"short title": {Texts: []NoticeText{{Language: "en", Title: "N", Body: body}}},
		"twice":       {Texts: []NoticeText{{Language: "en", Title: "Notice", Body: body}, {Language: "EN", Title: "Notice", Body: body}}},
		"control":     {Texts: []NoticeText{{Language: "en", Title: "Notice\x07", Body: body}}},
	} {
		_, err := s.PublishNotice(ctx, "s1", "p1", req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}

	v, err := s.PublishNotice(ctx, "s1", "p1", PublishNoticeRequest{Texts: []NoticeText{
		{Language: " EN ", Title: "Notice", Body: body}, {Language: "ta", Title: "அறிவிப்பு", Body: body}}})
	require.NoError(t, err)
	require.Equal(t, 1, v.Version)
	v2, err := s.PublishNotice(ctx, "s1", "p1", PublishNoticeRequest{Texts: []NoticeText{{Language: "en", Title: "Notice v2", Body: body}}})
	require.NoError(t, err)
	require.Equal(t, 2, v2.Version)

	// Version 2 has no Tamil text: English is shown.
	cur, err := s.CurrentNotice(ctx, "s1", "ta")
	require.NoError(t, err)
	require.Equal(t, "en", cur.Language)
	require.Equal(t, "Notice v2", cur.Title)
	require.Equal(t, []string{"en"}, cur.Languages)
	require.Equal(t, "Mrs. Rao", cur.GrievanceOfficer.Name)

	// Another school has none.
	_, err = s.CurrentNotice(ctx, "s2", "en")
	require.Equal(t, "NOT_FOUND", code(err))
	all, err := s.Notices(ctx, "s1")
	require.NoError(t, err)
	require.Len(t, all, 2)
	ok, err := s.NoticeExists(ctx, "s1", 1)
	require.NoError(t, err)
	require.True(t, ok)
	ok, _ = s.NoticeExists(ctx, "s2", 1)
	require.False(t, ok)
}

func TestGrievanceContactString(t *testing.T) {
	require.Equal(t, "the school office", GrievanceContact{}.String())
	require.Equal(t, "Mrs. Rao, g@x.test", GrievanceContact{Name: "Mrs. Rao", Email: "g@x.test"}.String())
}

func TestDataRequestLifecycle(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()

	_, err := s.Submit(ctx, "s1", "par", model.RoleParent, "a", SubmitRequest{RequestType: "WHATEVER", Details: "Please fix this now"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = s.Submit(ctx, "s1", "par", model.RoleParent, "a", SubmitRequest{RequestType: "ERASURE", Details: "short"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = s.Submit(ctx, "s1", "par", model.RoleParent, "a", SubmitRequest{RequestType: "GRIEVANCE", Details: strings.Repeat("x", 2001)})
	require.Equal(t, "INVALID_PAYLOAD", code(err))

	r, err := s.Submit(ctx, "s1", "par", model.RoleParent, "a", SubmitRequest{RequestType: "access"})
	require.NoError(t, err)
	require.Equal(t, model.DataRequestAccess, r.RequestType)
	require.Equal(t, "2027-04-10", r.DueOn.Format("2006-01-02"))
	require.Equal(t, model.DataRequestOpen, r.Status)

	// Another school cannot see or answer it.
	_, err = s.Request(ctx, "s2", r.ID)
	require.Equal(t, "NOT_FOUND", code(err))
	_, err = s.UpdateRequest(ctx, "s2", r.ID, "p1", UpdateRequestStatus{Status: "IN_PROGRESS"})
	require.Equal(t, "NOT_FOUND", code(err))

	// Overdue after 90 days, not before.
	clock = clock.AddDate(0, 0, 90)
	got, err := s.Request(ctx, "s1", r.ID)
	require.NoError(t, err)
	require.False(t, got.Overdue)
	clock = clock.AddDate(0, 0, 1)
	got, _ = s.Request(ctx, "s1", r.ID)
	require.True(t, got.Overdue)
	defer func() { clock = clock.AddDate(0, 0, -91) }()

	_, err = s.UpdateRequest(ctx, "s1", r.ID, "p1", UpdateRequestStatus{Status: "REJECTED", Resolution: "no"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	done, err := s.UpdateRequest(ctx, "s1", r.ID, "p1", UpdateRequestStatus{Status: "RESOLVED", Resolution: "Sent the export by email"})
	require.NoError(t, err)
	require.False(t, done.Overdue, "a closed request is not overdue")
	require.NotNil(t, done.ResolvedAt)
	_, err = s.UpdateRequest(ctx, "s1", r.ID, "p1", UpdateRequestStatus{Status: "IN_PROGRESS"})
	require.Equal(t, "CONFLICT", code(err))

	mine, err := s.Requests(ctx, "s1", repository.RequestFilter{RequesterID: "par"})
	require.NoError(t, err)
	require.Len(t, mine, 1)
	open, err := s.Requests(ctx, "s1", repository.RequestFilter{OpenOnly: true})
	require.NoError(t, err)
	require.Empty(t, open)
}

func TestIncidentDeadlinesAndClosing(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	detected := clock.Add(-2 * time.Hour)

	_, err := s.CreateIncident(ctx, "s1", "p1", IncidentRequest{Title: "Lost", Severity: "LOW"})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "title too short")
	_, err = s.CreateIncident(ctx, "s1", "p1", IncidentRequest{Title: "Laptop lost", Severity: "TERRIBLE"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = s.CreateIncident(ctx, "s1", "p1", IncidentRequest{Title: "Laptop lost", Severity: "LOW", DetectedAt: clock.AddDate(-2, 0, 0)})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "more than a year ago")

	i, err := s.CreateIncident(ctx, "s1", "p1", IncidentRequest{Title: "Office laptop stolen", Severity: "critical", DetectedAt: detected})
	require.NoError(t, err)
	require.Equal(t, detected.Add(6*time.Hour), i.CertInDueBy)
	require.Equal(t, detected.Add(72*time.Hour), i.BoardDueBy)
	require.False(t, i.CertInOverdue)

	// Detected at "now" when not given.
	j, err := s.CreateIncident(ctx, "s1", "p1", IncidentRequest{Title: "Phishing email", Severity: "LOW"})
	require.NoError(t, err)
	require.Equal(t, clock, j.DetectedAt.UTC())

	clock = clock.Add(5 * time.Hour)
	defer func() { clock = clock.Add(-5 * time.Hour) }()
	got, err := s.Incident(ctx, "s1", i.ID)
	require.NoError(t, err)
	require.True(t, got.CertInOverdue)

	closed := model.IncidentClosed
	_, err = s.UpdateIncident(ctx, "s1", i.ID, UpdateIncidentRequest{Status: &closed})
	require.Equal(t, "CONFLICT", code(err))
	before := detected.Add(-time.Minute)
	_, err = s.UpdateIncident(ctx, "s1", i.ID, UpdateIncidentRequest{CertInReportedAt: &before})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "reported before it was detected")
	at, ref := clock, "CERT-In/1"
	up, err := s.UpdateIncident(ctx, "s1", i.ID, UpdateIncidentRequest{CertInReportedAt: &at, CertInReference: &ref, BoardReportedAt: &at, BoardReference: &ref})
	require.NoError(t, err)
	require.False(t, up.CertInOverdue)
	up, err = s.UpdateIncident(ctx, "s1", i.ID, UpdateIncidentRequest{Status: &closed})
	require.NoError(t, err)
	require.Equal(t, model.IncidentClosed, up.Status)
	_, err = s.UpdateIncident(ctx, "s1", i.ID, UpdateIncidentRequest{BoardReference: &ref})
	require.Equal(t, "CONFLICT", code(err))

	_, err = s.Incident(ctx, "s2", i.ID)
	require.Equal(t, "NOT_FOUND", code(err))
	list, err := s.Incidents(ctx, "s1")
	require.NoError(t, err)
	require.Len(t, list, 2)
}

func TestNotifyFamiliesOncePerParent(t *testing.T) {
	s, m := setup(t)
	ctx := context.Background()
	i, err := s.CreateIncident(ctx, "s1", "p1", IncidentRequest{Title: "Class list leaked", Severity: "HIGH"})
	require.NoError(t, err)
	msg := "A class list with parents' phone numbers was shared by mistake."

	_, err = s.NotifyFamilies(ctx, "s1", i.ID, NotifyFamiliesRequest{StudentIDs: []string{"a"}, Message: "too short"})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = s.NotifyFamilies(ctx, "s1", i.ID, NotifyFamiliesRequest{Message: msg})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "no students named")
	_, err = s.NotifyFamilies(ctx, "s1", i.ID, NotifyFamiliesRequest{StudentIDs: []string{"a", "z"}, Message: msg})
	require.Equal(t, "NOT_FOUND", code(err), "a student of another school")
	_, err = s.NotifyFamilies(ctx, "s2", i.ID, NotifyFamiliesRequest{StudentIDs: []string{"z"}, Message: msg})
	require.Equal(t, "NOT_FOUND", code(err), "an incident of another school")
	require.Empty(t, m.sent)

	res, err := s.NotifyFamilies(ctx, "s1", i.ID, NotifyFamiliesRequest{ClassIDs: []string{"c1"}, Message: msg})
	require.NoError(t, err)
	require.Equal(t, 2, res.Students)
	require.Equal(t, 1, res.EmailsQueued, "one parent of two affected children gets one email")
	require.Len(t, m.sent, 1)
	require.Equal(t, "parent@x.test", m.sent[0].to)
	require.Contains(t, m.sent[0].msg.Subject+m.sent[0].msg.Body, "Class list leaked")
	require.Contains(t, m.sent[0].msg.Body, "Mrs. Rao", "the email says whom to contact")

	res, err = s.NotifyFamilies(ctx, "s1", i.ID, NotifyFamiliesRequest{AllStudents: true, Message: msg})
	require.NoError(t, err)
	require.Equal(t, 3, res.Students)
	require.Equal(t, 2, res.AlreadyNotified)
	require.Equal(t, 0, res.EmailsQueued)
	require.Equal(t, []string{"c"}, res.WithoutContact)
	require.Len(t, m.sent, 1)

	got, err := s.Incident(ctx, "s1", i.ID)
	require.NoError(t, err)
	require.EqualValues(t, 3, got.StudentsNotified)
}
