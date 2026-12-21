package activity

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/testutil"
)

func code(err error) string {
	if e, ok := err.(*apperrors.AppError); ok {
		return e.Code
	}
	return ""
}

func sp(s string) *string { return &s }
func ip(i int) *int       { return &i }

// School s1: principal p1, teachers t1 and t2, students a (class c6a,
// standard 6), b (c6b, standard 6) and z (c9, standard 9). School s2:
// teacher x. The clock starts on 2026-12-21 at 10:00 in India.
func setup(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Users(t, db, "s1", model.RolePrincipal, "p1")
	testutil.Users(t, db, "s1", model.RoleTeacher, "t1", "t2")
	testutil.Users(t, db, "s2", model.RoleTeacher, "x")
	testutil.Classes(t, db, "s1", "c6a", "c6b", "c9")
	for id, g := range map[string]int{"c6a": 6, "c6b": 6, "c9": 9} {
		require.NoError(t, db.Model(&model.Class{}).Where("id = ?", id).Update("grade_level", g).Error)
	}
	testutil.Students(t, db, "s1", "c6a", "a")
	testutil.Students(t, db, "s1", "c6b", "b")
	testutil.Students(t, db, "s1", "c9", "z")
	s := NewService(repository.NewActivityRepository(db))
	now := time.Date(2026, 12, 21, 4, 30, 0, 0, time.UTC) // 10:00 IST
	s.now = func() time.Time { return now }
	return s, &now
}

var (
	principal = Viewer{UserID: "p1", Role: model.RolePrincipal}
	teacher1  = Viewer{UserID: "t1", Role: model.RoleTeacher}
	studentA  = Viewer{UserID: "a", Role: model.RoleStudent}
	studentB  = Viewer{UserID: "b", Role: model.RoleStudent}
	studentZ  = Viewer{UserID: "z", Role: model.RoleStudent}
)

func newActivity(t *testing.T, s *Service, req ActivityRequest) *ActivityView {
	t.Helper()
	if req.Title == "" {
		req.Title = "Sports day"
	}
	if req.Category == "" {
		req.Category = model.ActivitySports
	}
	if req.StartDate == "" {
		req.StartDate = "2027-01-10"
	}
	a, err := s.Create(context.Background(), "s1", principal, req)
	require.NoError(t, err)
	return a
}

func TestCreateValidationAndDefaults(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	for name, req := range map[string]ActivityRequest{
		"no title":         {Category: "QUIZ", StartDate: "2027-01-10"},
		"bad category":     {Title: "T", Category: "KARAOKE", StartDate: "2027-01-10"},
		"bad date":         {Title: "T", Category: "QUIZ", StartDate: "10-01-2027"},
		"past":             {Title: "T", Category: "QUIZ", StartDate: "2026-12-20"},
		"end before start": {Title: "T", Category: "QUIZ", StartDate: "2027-01-10", EndDate: "2027-01-09"},
		"closes after end": {Title: "T", Category: "QUIZ", StartDate: "2027-01-10", RegistrationCloses: "2027-01-11"},
		"closes before opens": {Title: "T", Category: "QUIZ", StartDate: "2027-01-10",
			RegistrationOpens: "2027-01-05", RegistrationCloses: "2027-01-04"},
		"negative capacity": {Title: "T", Category: "QUIZ", StartDate: "2027-01-10", Capacity: -1},
		"no such standard":  {Title: "T", Category: "QUIZ", StartDate: "2027-01-10", Audience: AudienceRequest{GradeLevels: []int{3}}},
		"other school in-charge": {Title: "T", Category: "QUIZ", StartDate: "2027-01-10",
			InCharges: []InChargeRequest{{UserID: "x"}}},
		"student in-charge": {Title: "T", Category: "QUIZ", StartDate: "2027-01-10", InCharges: []InChargeRequest{{UserID: "a"}}},
	} {
		_, err := s.Create(ctx, "s1", principal, req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}

	a := newActivity(t, s, ActivityRequest{Category: "sports"})
	require.Equal(t, model.ActivitySports, a.Category, "category is upper-cased")
	require.Equal(t, "2026-12-21", a.RegistrationOpens.Format("2006-01-02"), "opens today by default")
	require.Equal(t, "2027-01-09", a.RegistrationCloses.Format("2006-01-02"), "closes the day before by default")
	require.Equal(t, a.StartDate, a.EndDate)
	require.True(t, a.WholeSchool)
	require.False(t, a.RegistrationOn, "a draft is not open")

	same := newActivity(t, s, ActivityRequest{StartDate: "2026-12-21"})
	require.Equal(t, "2026-12-21", same.RegistrationCloses.Format("2006-01-02"), "a same-day event closes on the day")
}

func TestEligibility(t *testing.T) {
	six := 6
	c := "c9"
	in6a := repository.StudentPlacement{ClassID: sp("c6a"), GradeLevel: &six}
	none := repository.StudentPlacement{}
	require.True(t, eligible(nil, in6a))
	require.True(t, eligible(nil, none), "whole school includes students without a division")
	require.True(t, eligible([]model.ActivityAudience{{GradeLevel: &six}}, in6a))
	require.False(t, eligible([]model.ActivityAudience{{ClassID: &c}}, in6a))
	require.True(t, eligible([]model.ActivityAudience{{ClassID: &c}, {ClassID: sp("c6a")}}, in6a))
	require.False(t, eligible([]model.ActivityAudience{{GradeLevel: &six}}, none))
}

func TestRegistrationWindowAudienceAndCapacity(t *testing.T) {
	s, now := setup(t)
	ctx := context.Background()
	a := newActivity(t, s, ActivityRequest{RegistrationOpens: "2026-12-23", RegistrationCloses: "2027-01-05", Capacity: 1,
		Audience: AudienceRequest{GradeLevels: []int{6}}})
	_, err := s.Register(ctx, "s1", a.ID, studentA, RegisterRequest{})
	require.Equal(t, "NOT_FOUND", code(err), "a draft is invisible")
	_, err = s.Publish(ctx, "s1", a.ID, principal)
	require.NoError(t, err)

	_, err = s.Register(ctx, "s1", a.ID, studentA, RegisterRequest{})
	require.Equal(t, "CONFLICT", code(err), "not open yet")
	*now = now.AddDate(0, 0, 2)
	_, err = s.Register(ctx, "s1", a.ID, studentZ, RegisterRequest{})
	require.Equal(t, "NOT_FOUND", code(err), "standard 9 cannot see a standard 6 activity")
	_, err = s.Register(ctx, "s1", a.ID, principal, RegisterRequest{StudentUserID: "z"})
	require.Equal(t, "FORBIDDEN", code(err), "not even the principal can register an ineligible student")
	_, err = s.Register(ctx, "s1", a.ID, teacher1, RegisterRequest{StudentUserID: "a"})
	require.Equal(t, "FORBIDDEN", code(err), "a teacher not in charge cannot register students")

	reg, err := s.Register(ctx, "s1", a.ID, studentA, RegisterRequest{Response: "  100 m  "})
	require.NoError(t, err)
	require.Equal(t, "100 m", reg.Response)
	require.Equal(t, sp("c6a"), reg.ClassID)
	_, err = s.Register(ctx, "s1", a.ID, studentB, RegisterRequest{})
	require.Equal(t, "CONFLICT", code(err), "full")

	// Withdrawing frees the place; registering again reuses the row.
	require.NoError(t, s.Withdraw(ctx, "s1", a.ID, "a", studentA))
	require.Equal(t, "NOT_FOUND", code(s.Withdraw(ctx, "s1", a.ID, "a", studentA)))
	_, err = s.Register(ctx, "s1", a.ID, studentB, RegisterRequest{})
	require.NoError(t, err)
	_, err = s.Register(ctx, "s1", a.ID, studentA, RegisterRequest{})
	require.Equal(t, "CONFLICT", code(err))

	// After it closes students cannot register or withdraw; the principal can still register until it ends.
	*now = time.Date(2027, 1, 6, 4, 30, 0, 0, time.UTC)
	require.Equal(t, "CONFLICT", code(s.Withdraw(ctx, "s1", a.ID, "b", studentB)))
	require.NoError(t, s.Withdraw(ctx, "s1", a.ID, "b", principal))
	_, err = s.Register(ctx, "s1", a.ID, studentA, RegisterRequest{})
	require.Equal(t, "CONFLICT", code(err))
	_, err = s.Register(ctx, "s1", a.ID, principal, RegisterRequest{StudentUserID: "a"})
	require.NoError(t, err)
	*now = time.Date(2027, 1, 11, 4, 30, 0, 0, time.UTC)
	_, err = s.Register(ctx, "s1", a.ID, principal, RegisterRequest{StudentUserID: "b"})
	require.Equal(t, "CONFLICT", code(err), "ended")
}

// Two students racing for the last place: exactly one gets it.
func TestCapacityUnderConcurrency(t *testing.T) {
	if !testutil.UsingPostgres() {
		t.Skip("needs Postgres row locks")
	}
	s, _ := setup(t)
	ctx := context.Background()
	a := newActivity(t, s, ActivityRequest{Capacity: 1})
	_, err := s.Publish(ctx, "s1", a.ID, principal)
	require.NoError(t, err)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, v := range []Viewer{studentA, studentB} {
		wg.Add(1)
		go func(i int, v Viewer) {
			defer wg.Done()
			_, errs[i] = s.Register(ctx, "s1", a.ID, v, RegisterRequest{})
		}(i, v)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else {
			require.Equal(t, "CONFLICT", code(err))
		}
	}
	require.Equal(t, 1, ok)
}

func TestResultsHiddenUntilCompleted(t *testing.T) {
	s, now := setup(t)
	ctx := context.Background()
	a := newActivity(t, s, ActivityRequest{InCharges: []InChargeRequest{{UserID: "t2"}}})
	_, err := s.Publish(ctx, "s1", a.ID, principal)
	require.NoError(t, err)
	_, err = s.Register(ctx, "s1", a.ID, studentA, RegisterRequest{})
	require.NoError(t, err)
	t2 := Viewer{UserID: "t2", Role: model.RoleTeacher}
	entry := []ResultEntry{{StudentUserID: "a", Position: sp("winner"), Award: sp("Gold")}}

	_, err = s.Complete(ctx, "s1", a.ID, t2)
	require.Equal(t, "CONFLICT", code(err), "not started")
	*now = time.Date(2027, 1, 10, 4, 30, 0, 0, time.UTC)
	_, err = s.RecordResults(ctx, "s1", a.ID, teacher1, ResultsRequest{Results: entry})
	require.Equal(t, "FORBIDDEN", code(err))
	_, err = s.RecordResults(ctx, "s1", a.ID, t2, ResultsRequest{Results: append(entry, entry[0])})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "duplicate student")
	_, err = s.RecordResults(ctx, "s1", a.ID, t2, ResultsRequest{Results: []ResultEntry{{StudentUserID: "a", Award: sp(string(make([]byte, 101)))}}})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	got, err := s.RecordResults(ctx, "s1", a.ID, t2, ResultsRequest{Results: entry})
	require.NoError(t, err)
	require.Equal(t, model.PositionWinner, got[0].Position)

	hist, err := s.History(ctx, "s1", "a")
	require.NoError(t, err)
	require.Empty(t, hist[0].Registration.Position, "hidden before completion")
	board, err := s.Results(ctx, "s1", a.ID, studentA)
	require.NoError(t, err)
	require.Empty(t, board.Winners)

	_, err = s.Complete(ctx, "s1", a.ID, t2)
	require.NoError(t, err)
	hist, err = s.History(ctx, "s1", "a")
	require.NoError(t, err)
	require.Equal(t, model.PositionWinner, hist[0].Registration.Position)
	require.Equal(t, "Gold", hist[0].Registration.Award)
	board, err = s.Results(ctx, "s1", a.ID, studentA)
	require.NoError(t, err)
	require.Len(t, board.Winners, 1)

	// Corrections after completion are allowed; edits of details are not.
	_, err = s.RecordResults(ctx, "s1", a.ID, principal, ResultsRequest{Results: []ResultEntry{{StudentUserID: "a", Position: sp("")}}})
	require.NoError(t, err)
	_, err = s.Update(ctx, "s1", a.ID, principal, UpdateActivityRequest{Capacity: ip(3)})
	require.Equal(t, "CONFLICT", code(err))
}

func TestFeedAndList(t *testing.T) {
	s, now := setup(t)
	ctx := context.Background()
	six := newActivity(t, s, ActivityRequest{Title: "Debate", Audience: AudienceRequest{ClassIDs: []string{"c6a"}}})
	all := newActivity(t, s, ActivityRequest{Title: "Annual day", StartDate: "2027-01-20"})
	draft := newActivity(t, s, ActivityRequest{Title: "Draft"})
	for _, id := range []string{six.ID, all.ID} {
		_, err := s.Publish(ctx, "s1", id, principal)
		require.NoError(t, err)
	}
	feed, err := s.Feed(ctx, "s1", studentA)
	require.NoError(t, err)
	require.Len(t, feed, 2)
	feed, err = s.Feed(ctx, "s1", studentB)
	require.NoError(t, err)
	require.Len(t, feed, 1, "6-B is not in the debate's audience")
	parent := Viewer{UserID: "par", Role: model.RoleParent, ChildIDs: []string{"a", "b"}}
	feed, err = s.Feed(ctx, "s1", parent)
	require.NoError(t, err)
	require.Len(t, feed, 3, "one row per child and activity")
	feed, err = s.Feed(ctx, "s1", principal)
	require.NoError(t, err)
	require.Empty(t, feed)

	list, err := s.List(ctx, "s1", principal, ListFilter{}, 50, 0)
	require.NoError(t, err)
	require.Len(t, list, 3)
	list, err = s.List(ctx, "s1", teacher1, ListFilter{}, 50, 0)
	require.NoError(t, err)
	require.Len(t, list, 2, "teachers do not see drafts")
	list, err = s.List(ctx, "s1", studentB, ListFilter{}, 50, 0)
	require.NoError(t, err)
	require.Len(t, list, 1)
	list, err = s.List(ctx, "s1", studentA, ListFilter{}, 1, 1)
	require.NoError(t, err)
	require.Len(t, list, 1, "paging after visibility")
	require.Equal(t, "Annual day", list[0].Title)
	_, err = s.Get(ctx, "s2", six.ID, principal)
	require.Equal(t, "NOT_FOUND", code(err), "another school's activity")
	_, err = s.Get(ctx, "s1", draft.ID, studentA)
	require.Equal(t, "NOT_FOUND", code(err))

	// Once an activity has ended it leaves the feed.
	*now = time.Date(2027, 1, 11, 4, 30, 0, 0, time.UTC)
	feed, err = s.Feed(ctx, "s1", studentA)
	require.NoError(t, err)
	require.Len(t, feed, 1)
	require.Equal(t, "Annual day", feed[0].Activity.Title)
}
