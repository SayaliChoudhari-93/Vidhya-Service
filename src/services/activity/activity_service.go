// Package activity runs co-curricular activities: cultural programmes,
// sports, debates, speech, quizzes, science exhibitions and research,
// clubs and the like.
//
// Life of an activity:
//
//	DRAFT ──publish──▶ PUBLISHED ──complete──▶ COMPLETED
//	  │                    │
//	  └──────cancel────────┴──▶ CANCELLED
//
// ADMIN and PRINCIPAL create, publish, cancel and delete activities and put
// teachers or STAFF in charge. In-charges edit the details, see every
// registration, register students on their behalf and record the results.
// Students register themselves (a parent may register their child) while
// registration is open. Results become visible to students and parents
// when the activity is completed.
package activity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// ist is the schools' time zone; "today" for registration windows is the
// date in India.
var ist = time.FixedZone("IST", 5*3600+1800)

// Viewer is who is asking, as the web layer resolved it.
type Viewer struct {
	UserID string
	Role   model.Role
	// Divisions limits which students a non-in-charge TEACHER or STAFF sees
	// in registration lists (the divisions they teach or their custom role
	// covers).
	Divisions repository.DivisionScope
	// ChildIDs are a PARENT's children in this school.
	ChildIDs []string
}

func (v Viewer) manager() bool { return v.Role == model.RoleAdmin || v.Role == model.RolePrincipal }

// Service implements co-curricular activities.
type Service struct {
	repo *repository.ActivityRepository
	now  func() time.Time
}

// NewService creates a Service.
func NewService(repo *repository.ActivityRepository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

func (s *Service) today() time.Time {
	y, m, d := s.now().In(ist).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// AudienceRequest names who an activity is for. Both empty: the whole school.
type AudienceRequest struct {
	// GradeLevels are whole standards (every division of class 6 and 7).
	GradeLevels []int `json:"gradeLevels,omitempty"`
	// ClassIDs are single divisions (6-A, 7-C).
	ClassIDs []string `json:"classIds,omitempty"`
}

// ActivityRequest creates an activity (as DRAFT).
type ActivityRequest struct {
	Title       string `json:"title"`
	Category    string `json:"category"`
	Description string `json:"description,omitempty"`
	Venue       string `json:"venue,omitempty"`
	StartDate   string `json:"startDate"`         // YYYY-MM-DD
	EndDate     string `json:"endDate,omitempty"` // defaults to startDate
	// RegistrationOpens defaults to the day it is published (today);
	// RegistrationCloses defaults to the day before startDate (or startDate
	// for a same-day event created on the day).
	RegistrationOpens    string          `json:"registrationOpens,omitempty"`
	RegistrationCloses   string          `json:"registrationCloses,omitempty"`
	Capacity             int             `json:"capacity,omitempty"`
	RegistrationQuestion string          `json:"registrationQuestion,omitempty"`
	Audience             AudienceRequest `json:"audience"`
	// InCharges are teachers, STAFF or the principal responsible for it.
	InCharges []InChargeRequest `json:"inCharges,omitempty"`
}

// UpdateActivityRequest changes an activity. Omitted fields keep their value.
// Audience and capacity can be changed only by ADMIN or PRINCIPAL.
type UpdateActivityRequest struct {
	Title                *string          `json:"title,omitempty"`
	Category             *string          `json:"category,omitempty"`
	Description          *string          `json:"description,omitempty"`
	Venue                *string          `json:"venue,omitempty"`
	StartDate            *string          `json:"startDate,omitempty"`
	EndDate              *string          `json:"endDate,omitempty"`
	RegistrationOpens    *string          `json:"registrationOpens,omitempty"`
	RegistrationCloses   *string          `json:"registrationCloses,omitempty"`
	Capacity             *int             `json:"capacity,omitempty"`
	RegistrationQuestion *string          `json:"registrationQuestion,omitempty"`
	Audience             *AudienceRequest `json:"audience,omitempty"`
}

// InChargeRequest puts a user in charge of an activity.
type InChargeRequest struct {
	UserID string `json:"userId"`
	Duty   string `json:"duty,omitempty"` // "coordinator", "judge", "discipline"
}

// SetInChargesRequest replaces an activity's in-charges.
type SetInChargesRequest struct {
	InCharges []InChargeRequest `json:"inCharges"`
}

// PublishRequest publishes a draft.
type PublishRequest struct {
	// Announce also posts an announcement to the activity's audience, which
	// students and parents see on their home page.
	Announce bool `json:"announce,omitempty"`
	// NotifyEmail also emails that announcement.
	NotifyEmail bool `json:"notifyEmail,omitempty"`
}

// CancelRequest cancels an activity.
type CancelRequest struct {
	Reason string `json:"reason"`
}

// RegisterRequest registers a student.
type RegisterRequest struct {
	// StudentUserID is required for a parent or staff registering a
	// student; a student registering themselves may leave it out.
	StudentUserID string `json:"studentUserId,omitempty"`
	// Response answers the activity's registration question.
	Response string `json:"response,omitempty"`
}

// ResultEntry records one student's attendance and result.
type ResultEntry struct {
	StudentUserID string `json:"studentUserId"`
	Attended      *bool  `json:"attended,omitempty"`
	// Position is WINNER, FIRST_RUNNER_UP, SECOND_RUNNER_UP,
	// SPECIAL_MENTION, PARTICIPATED, or "" to clear.
	Position *string `json:"position,omitempty"`
	Award    *string `json:"award,omitempty"`
	Remarks  *string `json:"remarks,omitempty"`
}

// ResultsRequest records results for registered students.
type ResultsRequest struct {
	Results []ResultEntry `json:"results"`
}

// ActivityView is an activity with its audience, in-charges and numbers.
type ActivityView struct {
	model.Activity
	Audience        []model.ActivityAudience     `json:"audience"`
	WholeSchool     bool                         `json:"wholeSchool"`
	InCharges       []repository.InChargeRow     `json:"inCharges"`
	RegisteredCount int                          `json:"registeredCount"`
	SpotsLeft       *int                         `json:"spotsLeft,omitempty"`
	RegistrationOn  bool                         `json:"registrationOpen"`
	YouAreInCharge  bool                         `json:"youAreInCharge,omitempty"`
	MyRegistrations []model.ActivityRegistration `json:"myRegistrations,omitempty"`
}

// ---------------------------------------------------------------- helpers

func invalid(msg string) error { return apperrors.WithMessage(apperrors.ErrInvalidPayload, msg) }

func parseDay(field, v string) (time.Time, error) {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(v))
	if err != nil {
		return time.Time{}, invalid(field + " must be YYYY-MM-DD")
	}
	return d, nil
}

func validCategory(c string) bool {
	for _, k := range model.ActivityCategories {
		if k == c {
			return true
		}
	}
	return false
}

func validPosition(p string) bool {
	if p == "" {
		return true
	}
	for _, k := range model.ResultPositions {
		if k == p {
			return true
		}
	}
	return false
}

func checkLen(field, v string, max int) error {
	if len(v) > max {
		return invalid(fmt.Sprintf("%s must be at most %d characters", field, max))
	}
	return nil
}

func (s *Service) load(ctx context.Context, schoolID, id string) (*model.Activity, error) {
	a, err := s.repo.GetActivity(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "activity not found")
	}
	if err != nil {
		return nil, fmt.Errorf("activity.load: %w", err)
	}
	return a, nil
}

// validateDetails checks text lengths, category and the date order.
func validateDetails(a *model.Activity) error {
	a.Title = strings.TrimSpace(a.Title)
	if a.Title == "" {
		return invalid("title is required")
	}
	for _, f := range []struct {
		name, v string
		max     int
	}{{"title", a.Title, 200}, {"description", a.Description, 5000}, {"venue", a.Venue, 200}, {"registrationQuestion", a.RegistrationQuestion, 300}} {
		if err := checkLen(f.name, f.v, f.max); err != nil {
			return err
		}
	}
	if !validCategory(a.Category) {
		return invalid("category must be one of " + strings.Join(model.ActivityCategories, ", "))
	}
	if a.EndDate.Before(a.StartDate) {
		return invalid("endDate must not be before startDate")
	}
	if a.RegistrationCloses.Before(a.RegistrationOpens) {
		return invalid("registrationCloses must not be before registrationOpens")
	}
	if a.RegistrationCloses.After(a.EndDate) {
		return invalid("registrationCloses must not be after endDate")
	}
	if a.Capacity < 0 || a.Capacity > 100000 {
		return invalid("capacity must be between 0 (no limit) and 100000")
	}
	return nil
}

// audienceRows validates an audience request and builds its rows.
func (s *Service) audienceRows(ctx context.Context, schoolID, activityID string, req AudienceRequest) ([]model.ActivityAudience, error) {
	if len(req.GradeLevels)+len(req.ClassIDs) > 200 {
		return nil, invalid("at most 200 standards and divisions")
	}
	rows := []model.ActivityAudience{}
	seenG := map[int]bool{}
	for _, g := range req.GradeLevels {
		if seenG[g] {
			continue
		}
		seenG[g] = true
		ok, err := s.repo.GradeHasDivisions(ctx, schoolID, g)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, invalid(fmt.Sprintf("this school has no division of standard %d", g))
		}
		g := g
		rows = append(rows, model.ActivityAudience{ID: uuid.NewString(), ActivityID: activityID, SchoolID: schoolID, GradeLevel: &g})
	}
	seenC := map[string]bool{}
	var classIDs []string
	for _, c := range req.ClassIDs {
		if c == "" || seenC[c] {
			continue
		}
		seenC[c] = true
		classIDs = append(classIDs, c)
	}
	ok, err := s.repo.ClassesInSchool(ctx, schoolID, classIDs)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, invalid("every classId must be a division of this school")
	}
	for _, c := range classIDs {
		c := c
		rows = append(rows, model.ActivityAudience{ID: uuid.NewString(), ActivityID: activityID, SchoolID: schoolID, ClassID: &c})
	}
	return rows, nil
}

// inChargeRows validates in-charges: active TEACHER, STAFF or PRINCIPAL
// users of the school.
func (s *Service) inChargeRows(ctx context.Context, schoolID, activityID, by string, reqs []InChargeRequest) ([]model.ActivityInCharge, error) {
	if len(reqs) > 50 {
		return nil, invalid("at most 50 in-charges")
	}
	var ids []string
	seen := map[string]bool{}
	for _, r := range reqs {
		if r.UserID == "" {
			return nil, invalid("every in-charge needs a userId")
		}
		if err := checkLen("duty", r.Duty, 100); err != nil {
			return nil, err
		}
		if !seen[r.UserID] {
			seen[r.UserID] = true
			ids = append(ids, r.UserID)
		}
	}
	roles, err := s.repo.ActiveUsersByRole(ctx, schoolID, ids)
	if err != nil {
		return nil, err
	}
	rows := []model.ActivityInCharge{}
	now := s.now()
	done := map[string]bool{}
	for _, r := range reqs {
		if done[r.UserID] {
			continue
		}
		done[r.UserID] = true
		switch roles[r.UserID] {
		case model.RoleTeacher, model.RoleStaff, model.RolePrincipal:
		default:
			return nil, invalid("in-charges must be active teachers, staff or the principal of this school")
		}
		byID := by
		rows = append(rows, model.ActivityInCharge{ActivityID: activityID, UserID: r.UserID, SchoolID: schoolID,
			Duty: strings.TrimSpace(r.Duty), AssignedBy: &byID, CreatedAt: now})
	}
	return rows, nil
}

// eligible reports whether a student placed at p may join an activity with
// this audience.
func eligible(audience []model.ActivityAudience, p repository.StudentPlacement) bool {
	if len(audience) == 0 {
		return true
	}
	for _, a := range audience {
		if a.ClassID != nil && p.ClassID != nil && *a.ClassID == *p.ClassID {
			return true
		}
		if a.GradeLevel != nil && p.GradeLevel != nil && *a.GradeLevel == *p.GradeLevel {
			return true
		}
	}
	return false
}

func (s *Service) registrationOpen(a *model.Activity) bool {
	t := s.today()
	return a.Status == model.ActivityPublished && !t.Before(a.RegistrationOpens) && !t.After(a.RegistrationCloses)
}

// views decorates activities for the viewer.
func (s *Service) views(ctx context.Context, schoolID string, v Viewer, acts []model.Activity) ([]ActivityView, error) {
	ids := make([]string, len(acts))
	for i, a := range acts {
		ids[i] = a.ID
	}
	aud, err := s.repo.Audiences(ctx, schoolID, ids)
	if err != nil {
		return nil, err
	}
	ics, err := s.repo.InCharges(ctx, schoolID, ids)
	if err != nil {
		return nil, err
	}
	counts, err := s.repo.RegisteredCounts(ctx, schoolID, ids)
	if err != nil {
		return nil, err
	}
	var mine []model.ActivityRegistration
	switch v.Role {
	case model.RoleStudent:
		mine, err = s.repo.RegistrationsOf(ctx, schoolID, []string{v.UserID}, ids)
	case model.RoleParent:
		mine, err = s.repo.RegistrationsOf(ctx, schoolID, v.ChildIDs, ids)
	}
	if err != nil {
		return nil, err
	}
	out := make([]ActivityView, len(acts))
	for i, a := range acts {
		view := ActivityView{Activity: a, Audience: aud[a.ID], InCharges: ics[a.ID], RegisteredCount: counts[a.ID]}
		if view.Audience == nil {
			view.Audience = []model.ActivityAudience{}
		}
		if view.InCharges == nil {
			view.InCharges = []repository.InChargeRow{}
		}
		view.WholeSchool = len(view.Audience) == 0
		view.RegistrationOn = s.registrationOpen(&a)
		if a.Capacity > 0 {
			left := a.Capacity - view.RegisteredCount
			if left < 0 {
				left = 0
			}
			view.SpotsLeft = &left
		}
		for _, c := range view.InCharges {
			if c.UserID == v.UserID {
				view.YouAreInCharge = true
			}
		}
		for _, r := range mine {
			if r.ActivityID == a.ID {
				view.MyRegistrations = append(view.MyRegistrations, hideUnpublishedResult(a, r))
			}
		}
		out[i] = view
	}
	return out, nil
}

// hideUnpublishedResult clears a result students may not see yet.
func hideUnpublishedResult(a model.Activity, r model.ActivityRegistration) model.ActivityRegistration {
	if a.Status != model.ActivityCompleted {
		r.Position, r.Award, r.Remarks = "", "", ""
	}
	return r
}

// placements returns the placements of the viewer's students (self or
// children).
func (s *Service) placements(ctx context.Context, schoolID string, v Viewer) ([]repository.StudentPlacement, error) {
	var ids []string
	switch v.Role {
	case model.RoleStudent:
		ids = []string{v.UserID}
	case model.RoleParent:
		ids = v.ChildIDs
	}
	out := make([]repository.StudentPlacement, 0, len(ids))
	for _, id := range ids {
		p, err := s.repo.PlacementOf(ctx, schoolID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// canSee reports whether the viewer may see the activity at all.
func (s *Service) canSee(ctx context.Context, schoolID string, v Viewer, a *model.Activity, inCharge bool) (bool, error) {
	if v.manager() || inCharge {
		return true, nil
	}
	if a.Status == model.ActivityDraft {
		return false, nil
	}
	switch v.Role {
	case model.RoleTeacher, model.RoleStaff, model.RoleAccountant:
		return true, nil
	case model.RoleStudent, model.RoleParent:
		aud, err := s.repo.Audiences(ctx, schoolID, []string{a.ID})
		if err != nil {
			return false, err
		}
		ps, err := s.placements(ctx, schoolID, v)
		if err != nil {
			return false, err
		}
		for _, p := range ps {
			if eligible(aud[a.ID], p) {
				return true, nil
			}
		}
	}
	return false, nil
}

// access loads the activity and checks the viewer may see it. It returns
// whether the viewer is in charge.
func (s *Service) access(ctx context.Context, schoolID, id string, v Viewer) (*model.Activity, bool, error) {
	a, err := s.load(ctx, schoolID, id)
	if err != nil {
		return nil, false, err
	}
	inCharge, err := s.repo.IsInCharge(ctx, id, v.UserID)
	if err != nil {
		return nil, false, err
	}
	ok, err := s.canSee(ctx, schoolID, v, a, inCharge)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		// Not found rather than forbidden: a draft or another standard's
		// activity does not reveal that it exists.
		return nil, false, apperrors.WithMessage(apperrors.ErrNotFound, "activity not found")
	}
	return a, inCharge, nil
}

func (s *Service) one(ctx context.Context, schoolID string, v Viewer, a *model.Activity) (*ActivityView, error) {
	vs, err := s.views(ctx, schoolID, v, []model.Activity{*a})
	if err != nil {
		return nil, err
	}
	return &vs[0], nil
}

// ------------------------------------------------------------- managing

// Create adds a DRAFT activity.
func (s *Service) Create(ctx context.Context, schoolID string, v Viewer, req ActivityRequest) (*ActivityView, error) {
	start, err := parseDay("startDate", req.StartDate)
	if err != nil {
		return nil, err
	}
	end := start
	if req.EndDate != "" {
		if end, err = parseDay("endDate", req.EndDate); err != nil {
			return nil, err
		}
	}
	if start.Before(s.today()) {
		return nil, invalid("startDate must not be in the past")
	}
	opens := s.today()
	if req.RegistrationOpens != "" {
		if opens, err = parseDay("registrationOpens", req.RegistrationOpens); err != nil {
			return nil, err
		}
	}
	closes := start.AddDate(0, 0, -1)
	if closes.Before(opens) {
		closes = start
	}
	if req.RegistrationCloses != "" {
		if closes, err = parseDay("registrationCloses", req.RegistrationCloses); err != nil {
			return nil, err
		}
	}
	now := s.now()
	by := v.UserID
	a := &model.Activity{
		ID: uuid.NewString(), SchoolID: schoolID, Title: req.Title, Category: strings.ToUpper(strings.TrimSpace(req.Category)),
		Description: strings.TrimSpace(req.Description), Venue: strings.TrimSpace(req.Venue),
		StartDate: start, EndDate: end, RegistrationOpens: opens, RegistrationCloses: closes,
		Capacity: req.Capacity, RegistrationQuestion: strings.TrimSpace(req.RegistrationQuestion),
		Status: model.ActivityDraft, CreatedBy: &by, CreatedAt: now, UpdatedAt: now,
	}
	if err := validateDetails(a); err != nil {
		return nil, err
	}
	aud, err := s.audienceRows(ctx, schoolID, a.ID, req.Audience)
	if err != nil {
		return nil, err
	}
	ics, err := s.inChargeRows(ctx, schoolID, a.ID, v.UserID, req.InCharges)
	if err != nil {
		return nil, err
	}
	if err := s.repo.CreateActivity(ctx, a, aud); err != nil {
		return nil, err
	}
	if len(ics) > 0 {
		if err := s.repo.ReplaceInCharges(ctx, schoolID, a.ID, ics); err != nil {
			return nil, err
		}
	}
	return s.one(ctx, schoolID, v, a)
}

// Update changes the details of an activity that is not finished. ADMIN,
// PRINCIPAL and in-charges may edit; only ADMIN and PRINCIPAL change the
// audience or capacity.
func (s *Service) Update(ctx context.Context, schoolID, id string, v Viewer, req UpdateActivityRequest) (*ActivityView, error) {
	a, inCharge, err := s.access(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if !v.manager() && !inCharge {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal or an in-charge may edit this activity")
	}
	if !v.manager() && (req.Audience != nil || req.Capacity != nil) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal may change who an activity is for or its capacity")
	}
	if a.Status == model.ActivityCompleted || a.Status == model.ActivityCancelled {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "a completed or cancelled activity cannot be edited")
	}
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&a.Title, req.Title)
	set(&a.Description, req.Description)
	set(&a.Venue, req.Venue)
	set(&a.RegistrationQuestion, req.RegistrationQuestion)
	if req.Category != nil {
		a.Category = strings.ToUpper(strings.TrimSpace(*req.Category))
	}
	for _, d := range []struct {
		name string
		v    *string
		dst  *time.Time
	}{{"startDate", req.StartDate, &a.StartDate}, {"endDate", req.EndDate, &a.EndDate},
		{"registrationOpens", req.RegistrationOpens, &a.RegistrationOpens}, {"registrationCloses", req.RegistrationCloses, &a.RegistrationCloses}} {
		if d.v != nil {
			t, err := parseDay(d.name, *d.v)
			if err != nil {
				return nil, err
			}
			*d.dst = t
		}
	}
	if req.Capacity != nil {
		a.Capacity = *req.Capacity
	}
	if err := validateDetails(a); err != nil {
		return nil, err
	}
	var aud *[]model.ActivityAudience
	if req.Audience != nil {
		rows, err := s.audienceRows(ctx, schoolID, a.ID, *req.Audience)
		if err != nil {
			return nil, err
		}
		aud = &rows
	}
	if err := s.repo.SaveActivity(ctx, a, aud); err != nil {
		return nil, err
	}
	return s.one(ctx, schoolID, v, a)
}

// SetInCharges replaces the in-charges (ADMIN, PRINCIPAL).
func (s *Service) SetInCharges(ctx context.Context, schoolID, id string, v Viewer, req SetInChargesRequest) (*ActivityView, error) {
	a, err := s.load(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.inChargeRows(ctx, schoolID, id, v.UserID, req.InCharges)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReplaceInCharges(ctx, schoolID, id, rows); err != nil {
		return nil, err
	}
	return s.one(ctx, schoolID, v, a)
}

// Publish announces a draft and opens it for registration in its window.
func (s *Service) Publish(ctx context.Context, schoolID, id string, v Viewer) (*ActivityView, error) {
	a, err := s.load(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if a.Status != model.ActivityDraft {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "only a draft can be published")
	}
	if a.EndDate.Before(s.today()) {
		return nil, invalid("this activity has already ended; change its dates first")
	}
	now := s.now()
	a.Status, a.PublishedAt = model.ActivityPublished, &now
	if err := s.repo.SaveActivity(ctx, a, nil); err != nil {
		return nil, err
	}
	return s.one(ctx, schoolID, v, a)
}

// Cancel cancels a draft or published activity.
func (s *Service) Cancel(ctx context.Context, schoolID, id string, v Viewer, req CancelRequest) (*ActivityView, error) {
	a, err := s.load(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return nil, invalid("reason is required")
	}
	if err := checkLen("reason", reason, 500); err != nil {
		return nil, err
	}
	if a.Status == model.ActivityCompleted || a.Status == model.ActivityCancelled {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "a completed or cancelled activity cannot be cancelled")
	}
	a.Status, a.CancelReason = model.ActivityCancelled, reason
	if err := s.repo.SaveActivity(ctx, a, nil); err != nil {
		return nil, err
	}
	return s.one(ctx, schoolID, v, a)
}

// Delete removes a draft. A published activity is cancelled instead, so
// students who registered learn of it.
func (s *Service) Delete(ctx context.Context, schoolID, id string) error {
	a, err := s.load(ctx, schoolID, id)
	if err != nil {
		return err
	}
	if a.Status != model.ActivityDraft {
		return apperrors.WithMessage(apperrors.ErrConflict, "only a draft can be deleted; cancel a published activity instead")
	}
	return s.repo.DeleteActivity(ctx, schoolID, id)
}

// Complete closes the activity and publishes its results to students and
// parents (ADMIN, PRINCIPAL, in-charges).
func (s *Service) Complete(ctx context.Context, schoolID, id string, v Viewer) (*ActivityView, error) {
	a, inCharge, err := s.access(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if !v.manager() && !inCharge {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal or an in-charge may complete this activity")
	}
	if a.Status != model.ActivityPublished {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "only a published activity can be completed")
	}
	if s.today().Before(a.StartDate) {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the activity has not started yet")
	}
	now := s.now()
	a.Status, a.CompletedAt = model.ActivityCompleted, &now
	if err := s.repo.SaveActivity(ctx, a, nil); err != nil {
		return nil, err
	}
	return s.one(ctx, schoolID, v, a)
}

// ------------------------------------------------------------- reading

// ListFilter narrows List.
type ListFilter struct {
	Status   string // DRAFT, PUBLISHED, COMPLETED, CANCELLED or "UPCOMING"
	Category string
	From, To string // YYYY-MM-DD
	// InCharge limits to activities the viewer is in charge of.
	InCharge bool
}

// List returns the activities the viewer may see, soonest first.
func (s *Service) List(ctx context.Context, schoolID string, v Viewer, f ListFilter, limit, offset int) ([]ActivityView, error) {
	var rf repository.ActivityFilter
	switch st := strings.ToUpper(f.Status); st {
	case "":
	case "UPCOMING":
		rf.Statuses = []string{model.ActivityPublished}
		t := s.today()
		rf.From = &t
	case model.ActivityDraft, model.ActivityPublished, model.ActivityCompleted, model.ActivityCancelled:
		rf.Statuses = []string{st}
	default:
		return nil, invalid("status must be DRAFT, PUBLISHED, COMPLETED, CANCELLED or UPCOMING")
	}
	if f.Category != "" {
		rf.Category = strings.ToUpper(f.Category)
		if !validCategory(rf.Category) {
			return nil, invalid("unknown category")
		}
	}
	for _, d := range []struct {
		name, v string
		dst     **time.Time
	}{{"from", f.From, &rf.From}, {"to", f.To, &rf.To}} {
		if d.v != "" {
			t, err := parseDay(d.name, d.v)
			if err != nil {
				return nil, err
			}
			*d.dst = &t
		}
	}
	mineIDs, err := s.repo.InChargeActivityIDs(ctx, schoolID, v.UserID)
	if err != nil {
		return nil, err
	}
	if f.InCharge {
		rf.IDs = &mineIDs
	}
	inCharge := map[string]bool{}
	for _, id := range mineIDs {
		inCharge[id] = true
	}

	var placements []repository.StudentPlacement
	if v.Role == model.RoleStudent || v.Role == model.RoleParent {
		if placements, err = s.placements(ctx, schoolID, v); err != nil {
			return nil, err
		}
	}
	// Filter in pages: visibility of students depends on the audience.
	var visible []model.Activity
	const batch = 200
	skipped := 0
	for page := 0; len(visible) < limit; page++ {
		acts, err := s.repo.ListActivities(ctx, schoolID, rf, batch, page*batch)
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(acts))
		for i, a := range acts {
			ids[i] = a.ID
		}
		aud, err := s.repo.Audiences(ctx, schoolID, ids)
		if err != nil {
			return nil, err
		}
		for _, a := range acts {
			ok := v.manager() || inCharge[a.ID]
			if !ok && a.Status != model.ActivityDraft {
				switch v.Role {
				case model.RoleTeacher, model.RoleStaff, model.RoleAccountant:
					ok = true
				case model.RoleStudent, model.RoleParent:
					for _, p := range placements {
						if eligible(aud[a.ID], p) {
							ok = true
						}
					}
				}
			}
			if !ok {
				continue
			}
			if skipped < offset {
				skipped++
				continue
			}
			if len(visible) < limit {
				visible = append(visible, a)
			}
		}
		if len(acts) < batch || page >= 50 {
			break
		}
	}
	return s.views(ctx, schoolID, v, visible)
}

// Get returns one activity the viewer may see.
func (s *Service) Get(ctx context.Context, schoolID, id string, v Viewer) (*ActivityView, error) {
	a, _, err := s.access(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	return s.one(ctx, schoolID, v, a)
}

// ---------------------------------------------------------- registration

// Register enrols a student. Students register themselves and parents
// their children while registration is open; ADMIN, PRINCIPAL and the
// in-charges may also register a student late (until the activity ends).
func (s *Service) Register(ctx context.Context, schoolID, id string, v Viewer, req RegisterRequest) (*model.ActivityRegistration, error) {
	a, inCharge, err := s.access(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	studentID := req.StudentUserID
	staffSide := v.manager() || inCharge
	switch v.Role {
	case model.RoleStudent:
		if studentID == "" {
			studentID = v.UserID
		}
		if studentID != v.UserID {
			return nil, apperrors.WithMessage(apperrors.ErrForbidden, "students may only register themselves")
		}
	case model.RoleParent:
		found := false
		for _, c := range v.ChildIDs {
			found = found || c == studentID
		}
		if !found {
			return nil, apperrors.WithMessage(apperrors.ErrForbidden, "parents may only register their own children")
		}
	default:
		if !staffSide {
			return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal or an in-charge may register a student")
		}
		if studentID == "" {
			return nil, invalid("studentUserId is required")
		}
	}
	if a.Status != model.ActivityPublished {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this activity is not open for registration")
	}
	t := s.today()
	if staffSide && v.Role != model.RoleStudent && v.Role != model.RoleParent {
		if t.After(a.EndDate) {
			return nil, apperrors.WithMessage(apperrors.ErrConflict, "this activity has ended")
		}
	} else if t.Before(a.RegistrationOpens) || t.After(a.RegistrationCloses) {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, fmt.Sprintf("registration is open from %s to %s",
			a.RegistrationOpens.Format("2006-01-02"), a.RegistrationCloses.Format("2006-01-02")))
	}
	resp := strings.TrimSpace(req.Response)
	if err := checkLen("response", resp, 500); err != nil {
		return nil, err
	}
	if a.RegistrationQuestion != "" && resp == "" && (v.Role == model.RoleStudent || v.Role == model.RoleParent) {
		return nil, invalid("please answer: " + a.RegistrationQuestion)
	}
	p, err := s.repo.PlacementOf(ctx, schoolID, studentID)
	if err != nil {
		return nil, err
	}
	aud, err := s.repo.Audiences(ctx, schoolID, []string{id})
	if err != nil {
		return nil, err
	}
	if !eligible(aud[id], p) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "this activity is not for this student's standard or division")
	}
	existing, err := s.repo.GetRegistration(ctx, id, studentID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if existing != nil && existing.Status == model.RegistrationRegistered {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "already registered")
	}
	now := s.now()
	reg := &model.ActivityRegistration{
		ID: uuid.NewString(), ActivityID: id, SchoolID: schoolID, StudentUserID: studentID, ClassID: p.ClassID,
		Status: model.RegistrationRegistered, Response: resp, RegisteredBy: v.UserID, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.Register(ctx, reg, a.Capacity); err != nil {
		if errors.Is(err, repository.ErrActivityFull) {
			return nil, apperrors.WithMessage(apperrors.ErrConflict, "this activity is full")
		}
		return nil, fmt.Errorf("activity.Register: %w", err)
	}
	return reg, nil
}

// Withdraw cancels a registration. Students and parents may withdraw while
// registration is open; ADMIN, PRINCIPAL and in-charges until it completes.
func (s *Service) Withdraw(ctx context.Context, schoolID, id, studentID string, v Viewer) error {
	a, inCharge, err := s.access(ctx, schoolID, id, v)
	if err != nil {
		return err
	}
	switch v.Role {
	case model.RoleStudent:
		if studentID != v.UserID {
			return apperrors.WithMessage(apperrors.ErrForbidden, "students may only withdraw themselves")
		}
	case model.RoleParent:
		found := false
		for _, c := range v.ChildIDs {
			found = found || c == studentID
		}
		if !found {
			return apperrors.WithMessage(apperrors.ErrForbidden, "parents may only withdraw their own children")
		}
	default:
		if !v.manager() && !inCharge {
			return apperrors.WithMessage(apperrors.ErrForbidden, "only the principal or an in-charge may withdraw a student")
		}
	}
	if a.Status == model.ActivityCompleted {
		return apperrors.WithMessage(apperrors.ErrConflict, "the activity is completed")
	}
	if (v.Role == model.RoleStudent || v.Role == model.RoleParent) && s.today().After(a.RegistrationCloses) {
		return apperrors.WithMessage(apperrors.ErrConflict, "registration has closed; ask the in-charge")
	}
	reg, err := s.repo.GetRegistration(ctx, id, studentID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && reg.Status != model.RegistrationRegistered) {
		return apperrors.WithMessage(apperrors.ErrNotFound, "registration not found")
	}
	if err != nil {
		return err
	}
	now := s.now()
	reg.Status, reg.WithdrawnAt = model.RegistrationWithdrawn, &now
	return s.repo.SaveRegistration(ctx, reg)
}

// DivisionCount is how many students of one division registered.
type DivisionCount struct {
	ClassID   *string `json:"classId,omitempty"`
	ClassName string  `json:"className,omitempty"`
	Section   string  `json:"section,omitempty"`
	Count     int     `json:"count"`
}

// RegistrationsView is the enrolment of an activity.
type RegistrationsView struct {
	ActivityID string `json:"activityId"`
	// Total counts every registration in the school, whatever the viewer
	// may see by name.
	Total         int                          `json:"total"`
	ByDivision    []DivisionCount              `json:"byDivision"`
	Registrations []repository.RegistrationRow `json:"registrations"`
}

// Registrations lists who registered. ADMIN, PRINCIPAL and in-charges see
// everyone; a TEACHER or STAFF sees the students of their own divisions;
// an ACCOUNTANT sees the numbers only.
func (s *Service) Registrations(ctx context.Context, schoolID, id string, v Viewer, withWithdrawn bool) (*RegistrationsView, error) {
	_, inCharge, err := s.access(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	scope := v.Divisions
	switch {
	case v.manager() || inCharge:
		scope = repository.AllDivisions
	case v.Role == model.RoleTeacher || v.Role == model.RoleStaff:
	case v.Role == model.RoleAccountant:
		scope = repository.DivisionScope{}
	default:
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "students and parents cannot list registrations")
	}
	all, err := s.repo.ListRegistrations(ctx, schoolID, id, repository.AllDivisions, false)
	if err != nil {
		return nil, err
	}
	view := &RegistrationsView{ActivityID: id, Total: len(all), ByDivision: []DivisionCount{}}
	idx := map[string]int{}
	for _, r := range all {
		key := ""
		if r.ClassID != nil {
			key = *r.ClassID
		}
		i, ok := idx[key]
		if !ok {
			i = len(view.ByDivision)
			idx[key] = i
			view.ByDivision = append(view.ByDivision, DivisionCount{ClassID: r.ClassID, ClassName: r.ClassName, Section: r.Section})
		}
		view.ByDivision[i].Count++
	}
	rows, err := s.repo.ListRegistrations(ctx, schoolID, id, scope, withWithdrawn)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []repository.RegistrationRow{}
	}
	view.Registrations = rows
	return view, nil
}

// RecordResults records attendance and positions (ADMIN, PRINCIPAL,
// in-charges) once the activity has started. Corrections after completion
// are allowed and audited.
func (s *Service) RecordResults(ctx context.Context, schoolID, id string, v Viewer, req ResultsRequest) ([]model.ActivityRegistration, error) {
	a, inCharge, err := s.access(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if !v.manager() && !inCharge {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal or an in-charge may record results")
	}
	if a.Status != model.ActivityPublished && a.Status != model.ActivityCompleted {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "results can be recorded only for a published or completed activity")
	}
	if s.today().Before(a.StartDate) {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the activity has not started yet")
	}
	if len(req.Results) == 0 || len(req.Results) > 5000 {
		return nil, invalid("give between 1 and 5000 results")
	}
	// Validate everything first so a bad row changes nothing.
	regs := make([]*model.ActivityRegistration, len(req.Results))
	seen := map[string]bool{}
	for i, e := range req.Results {
		if seen[e.StudentUserID] {
			return nil, invalid("a student appears twice")
		}
		seen[e.StudentUserID] = true
		reg, err := s.repo.GetRegistration(ctx, id, e.StudentUserID)
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && reg.Status != model.RegistrationRegistered) {
			return nil, invalid("student " + e.StudentUserID + " is not registered for this activity")
		}
		if err != nil {
			return nil, err
		}
		if e.Position != nil {
			p := strings.ToUpper(strings.TrimSpace(*e.Position))
			if !validPosition(p) {
				return nil, invalid("position must be one of " + strings.Join(model.ResultPositions, ", "))
			}
			reg.Position = p
		}
		if e.Award != nil {
			if err := checkLen("award", *e.Award, 100); err != nil {
				return nil, err
			}
			reg.Award = strings.TrimSpace(*e.Award)
		}
		if e.Remarks != nil {
			if err := checkLen("remarks", *e.Remarks, 500); err != nil {
				return nil, err
			}
			reg.Remarks = strings.TrimSpace(*e.Remarks)
		}
		if e.Attended != nil {
			reg.Attended = e.Attended
		}
		regs[i] = reg
	}
	out := make([]model.ActivityRegistration, len(regs))
	for i, reg := range regs {
		if err := s.repo.SaveRegistration(ctx, reg); err != nil {
			return nil, err
		}
		out[i] = *reg
	}
	return out, nil
}

// ResultsBoard is the published results of an activity.
type ResultsBoard struct {
	Activity    model.Activity         `json:"activity"`
	Published   bool                   `json:"published"`
	Winners     []repository.ResultRow `json:"winners"`
	FirstRunner []repository.ResultRow `json:"firstRunnersUp"`
	SecondRun   []repository.ResultRow `json:"secondRunnersUp"`
	Special     []repository.ResultRow `json:"specialMentions"`
}

// Results returns the winners board. Students, parents, teachers,
// accountants and STAFF see it once the activity is completed; ADMIN,
// PRINCIPAL and in-charges see it while results are being entered.
func (s *Service) Results(ctx context.Context, schoolID, id string, v Viewer) (*ResultsBoard, error) {
	a, inCharge, err := s.access(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	board := &ResultsBoard{Activity: *a, Published: a.Status == model.ActivityCompleted,
		Winners: []repository.ResultRow{}, FirstRunner: []repository.ResultRow{}, SecondRun: []repository.ResultRow{}, Special: []repository.ResultRow{}}
	if !board.Published && !v.manager() && !inCharge {
		return board, nil
	}
	rows, err := s.repo.Results(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		switch r.Position {
		case model.PositionWinner:
			board.Winners = append(board.Winners, r)
		case model.PositionFirstRunnerUp:
			board.FirstRunner = append(board.FirstRunner, r)
		case model.PositionSecondRunnerUp:
			board.SecondRun = append(board.SecondRun, r)
		case model.PositionSpecialMention:
			board.Special = append(board.Special, r)
		}
	}
	return board, nil
}

// StudentActivity is one activity in a student's feed or history.
type StudentActivity struct {
	StudentUserID    string                      `json:"studentUserId"`
	Activity         model.Activity              `json:"activity"`
	RegistrationOpen bool                        `json:"registrationOpen"`
	SpotsLeft        *int                        `json:"spotsLeft,omitempty"`
	Registration     *model.ActivityRegistration `json:"registration,omitempty"`
}

// Feed returns, for a student (or each child of a parent), the published
// activities they can join that have not ended, and those completed in the
// last 30 days (to show results). This drives the banner on the student's
// home page.
func (s *Service) Feed(ctx context.Context, schoolID string, v Viewer) ([]StudentActivity, error) {
	var students []string
	switch v.Role {
	case model.RoleStudent:
		students = []string{v.UserID}
	case model.RoleParent:
		students = v.ChildIDs
	default:
		return []StudentActivity{}, nil // the feed is for students and parents
	}
	t := s.today()
	from := t.AddDate(0, 0, -30)
	acts, err := s.repo.ListActivities(ctx, schoolID, repository.ActivityFilter{
		Statuses: []string{model.ActivityPublished, model.ActivityCompleted}, From: &from}, 500, 0)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(acts))
	for i, a := range acts {
		ids[i] = a.ID
	}
	aud, err := s.repo.Audiences(ctx, schoolID, ids)
	if err != nil {
		return nil, err
	}
	counts, err := s.repo.RegisteredCounts(ctx, schoolID, ids)
	if err != nil {
		return nil, err
	}
	regs, err := s.repo.RegistrationsOf(ctx, schoolID, students, ids)
	if err != nil {
		return nil, err
	}
	out := []StudentActivity{}
	for _, sid := range students {
		p, err := s.repo.PlacementOf(ctx, schoolID, sid)
		if err != nil {
			return nil, err
		}
		for _, a := range acts {
			if !eligible(aud[a.ID], p) {
				continue
			}
			if a.Status == model.ActivityPublished && a.EndDate.Before(t) {
				continue
			}
			item := StudentActivity{StudentUserID: sid, Activity: a, RegistrationOpen: s.registrationOpen(&a)}
			if a.Capacity > 0 {
				left := a.Capacity - counts[a.ID]
				if left < 0 {
					left = 0
				}
				item.SpotsLeft = &left
			}
			for _, r := range regs {
				if r.ActivityID == a.ID && r.StudentUserID == sid {
					r := hideUnpublishedResult(a, r)
					item.Registration = &r
				}
			}
			if a.Status == model.ActivityCompleted && item.Registration == nil {
				continue // past activities only matter to those who took part
			}
			out = append(out, item)
		}
	}
	return out, nil
}

// History returns every activity a student registered for, newest first,
// with published results: their co-curricular record.
func (s *Service) History(ctx context.Context, schoolID, studentID string) ([]StudentActivity, error) {
	regs, err := s.repo.StudentRegistrations(ctx, schoolID, studentID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(regs))
	for i, r := range regs {
		ids[i] = r.ActivityID
	}
	acts, err := s.repo.ListActivities(ctx, schoolID, repository.ActivityFilter{IDs: &ids}, len(ids)+1, 0)
	if err != nil {
		return nil, err
	}
	byID := map[string]model.Activity{}
	for _, a := range acts {
		byID[a.ID] = a
	}
	out := []StudentActivity{}
	for _, r := range regs {
		a, ok := byID[r.ActivityID]
		if !ok || a.Status == model.ActivityDraft {
			continue
		}
		r := hideUnpublishedResult(a, r)
		out = append(out, StudentActivity{StudentUserID: studentID, Activity: a, Registration: &r})
	}
	return out, nil
}
