// Package emergency is the emergency button.
//
// Who raises: students, teachers, accountants, staff and the principal.
// Parents and the platform admin do not (they are not at the school).
//
// Who is alerted, at once, in the app and by email:
//   - every principal of the school;
//   - the student's class teacher, when a student raises it;
//   - the people the caller picks (up to MaxChosen): anyone working at the
//     school, and students; a student may pick only students of their own
//     division. Parents are never alerted, and nobody of another school.
//
// The person who raised it, or a principal, may alert more people later.
//
// Who sees it: the principals and the platform admin see every emergency
// of the school; anyone else only those they raised or were alerted about.
// Everyone else gets "not found". The note and the location are for the
// responders only; the audit log records who pressed the button, the kind
// and how many were alerted, never the note.
//
// Responding: anyone alerted (and any principal) acknowledges ("I am on my
// way"). The person who raised it or a principal closes it, with a note.
// One emergency open per person at a time: a second press while one is
// open is refused, so a stuck or playful finger does not flood everyone.
package emergency

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/familynotify"
)

// MaxChosen caps the people one call may pick.
const MaxChosen = 20

// Notifier delivers alerts in the app and by email.
type Notifier interface {
	People(ctx context.Context, schoolID string, to []repository.Recipient, msg familynotify.Notice) (int, error)
}

// Service runs the emergency button.
type Service struct {
	repo   *repository.EmergencyRepository
	notify Notifier
	now    func() time.Time
}

// NewService builds the service.
func NewService(repo *repository.EmergencyRepository, n Notifier) *Service {
	return &Service{repo: repo, notify: n, now: time.Now}
}

// Viewer is the caller.
type Viewer struct {
	UserID string
	Role   model.Role
}

func (v Viewer) seesAll() bool { return v.Role == model.RolePrincipal || v.Role == model.RoleAdmin }

// MayRaise tells whether a role may press the button.
func MayRaise(r model.Role) bool {
	switch r {
	case model.RoleStudent, model.RoleTeacher, model.RoleAccountant, model.RoleStaff, model.RolePrincipal:
		return true
	}
	return false
}

// RaiseRequest is the button press.
type RaiseRequest struct {
	Kind     string   `json:"kind"`
	Location string   `json:"location"`
	Note     string   `json:"note,omitempty"`
	People   []string `json:"people,omitempty"` // user ids to alert as well
}

// PeopleRequest alerts more people.
type PeopleRequest struct {
	People []string `json:"people"`
}

// CloseRequest closes an emergency.
type CloseRequest struct {
	Note string `json:"note,omitempty"`
}

// Person is someone alerted, with their name.
type Person struct {
	model.EmergencyPerson
	Name string     `json:"name"`
	Role model.Role `json:"role"`
}

// View is an emergency as shown.
type View struct {
	model.Emergency
	RaisedByName string   `json:"raisedByName"`
	People       []Person `json:"people"`
	// Alerted is how many people were told when this call ran (raise and
	// add people only).
	Alerted int `json:"alerted,omitempty"`
}

func text(s, field string, min, max int) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < min || n > max {
		if min > 0 {
			return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("%s must be %d to %d characters", field, min, max))
		}
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("%s must be at most %d characters", field, max))
	}
	return s, nil
}

// scopeClass is the division a student caller may pick classmates from.
func (s *Service) scopeClass(ctx context.Context, schoolID string, v Viewer) (string, error) {
	if v.Role != model.RoleStudent {
		return "", nil
	}
	c, err := s.repo.ClassOf(ctx, schoolID, v.UserID)
	if err != nil {
		return "", err
	}
	if c == "" {
		c = "-" // no division: no students to pick
	}
	return c, nil
}

// chosen checks the people picked: every id must be someone the caller may
// alert, or the whole call is refused.
func (s *Service) chosen(ctx context.Context, schoolID string, v Viewer, ids []string) ([]repository.Recipient, error) {
	seen := map[string]bool{}
	uniq := []string{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] && id != v.UserID {
			seen[id] = true
			uniq = append(uniq, id)
		}
	}
	if len(uniq) > MaxChosen {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("pick at most %d people", MaxChosen))
	}
	class, err := s.scopeClass(ctx, schoolID, v)
	if err != nil {
		return nil, err
	}
	out, err := s.repo.Reachable(ctx, schoolID, class, v.UserID, uniq)
	if err != nil {
		return nil, err
	}
	if len(out) != len(uniq) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
			"some of the people picked cannot be alerted from here (only staff of this school, and students; a student may pick only classmates)")
	}
	return out, nil
}

// Raise presses the button.
func (s *Service) Raise(ctx context.Context, schoolID string, v Viewer, req RaiseRequest) (*View, error) {
	if !MayRaise(v.Role) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only students and people working at the school raise an emergency")
	}
	kind := strings.ToUpper(strings.TrimSpace(req.Kind))
	ok := false
	for _, k := range model.EmergencyKinds {
		ok = ok || k == kind
	}
	if !ok {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "kind must be one of "+strings.Join(model.EmergencyKinds, ", "))
	}
	loc, err := text(req.Location, "location", 2, 200)
	if err != nil {
		return nil, err
	}
	note, err := text(req.Note, "note", 0, 400)
	if err != nil {
		return nil, err
	}
	if open, err := s.repo.OpenBy(ctx, schoolID, v.UserID); err != nil {
		return nil, err
	} else if open != nil {
		return nil, apperrors.WithMessage(apperrors.ErrConflict,
			"you already have an open emergency ("+open.ID+"); add people to it or close it first")
	}
	picked, err := s.chosen(ctx, schoolID, v, req.People)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	e := &model.Emergency{ID: uuid.NewString(), SchoolID: schoolID, RaisedBy: v.UserID, RaisedRole: v.Role, Kind: kind,
		Location: loc, Note: note, Status: model.EmergencyOpen, CreatedAt: now, UpdatedAt: now}

	to := map[string]repository.Recipient{}
	reason := map[string]string{}
	add := func(p repository.Recipient, why string) {
		if p.UserID == v.UserID {
			return
		}
		if _, ok := to[p.UserID]; !ok {
			to[p.UserID], reason[p.UserID] = p, why
		}
	}
	principals, err := s.repo.Principals(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	for _, p := range principals {
		add(p, model.EmergencyReasonPrincipal)
	}
	if v.Role == model.RoleStudent {
		ct, err := s.repo.ClassTeacherOf(ctx, schoolID, v.UserID)
		if err != nil {
			return nil, err
		}
		if ct != nil {
			add(*ct, model.EmergencyReasonClassTeacher)
		}
	}
	for _, p := range picked {
		add(p, model.EmergencyReasonChosen)
	}
	people := make([]model.EmergencyPerson, 0, len(to))
	list := make([]repository.Recipient, 0, len(to))
	for id, p := range to {
		people = append(people, model.EmergencyPerson{EmergencyID: e.ID, UserID: id, SchoolID: schoolID, Reason: reason[id], AddedBy: v.UserID, CreatedAt: now})
		list = append(list, p)
	}
	if err := s.repo.Create(ctx, e, people); err != nil {
		return nil, err
	}
	n, err := s.alert(ctx, e, v, list)
	if err != nil {
		return nil, err
	}
	out, err := s.view(ctx, e)
	if err != nil {
		return nil, err
	}
	out.Alerted = n
	return out, nil
}

// alert tells people. The emergency is saved first, so a mail failure
// never loses it.
func (s *Service) alert(ctx context.Context, e *model.Emergency, by Viewer, to []repository.Recipient) (int, error) {
	if s.notify == nil || len(to) == 0 {
		return 0, nil
	}
	names, err := s.repo.Names(ctx, e.SchoolID, []string{by.UserID})
	if err != nil {
		return 0, err
	}
	who := names[by.UserID].Name
	if who == "" {
		who = "Someone"
	}
	label := strings.ToLower(e.Kind)
	title := fmt.Sprintf("EMERGENCY (%s) at %s", label, e.Location)
	body := fmt.Sprintf("%s (%s) pressed the emergency button at %s IST.\n\nWhat: %s\nWhere: %s",
		who, strings.ToLower(string(by.Role)), e.CreatedAt.In(ist).Format("15:04, 2 Jan"), label, e.Location)
	if e.Note != "" {
		body += "\nNote: " + e.Note
	}
	body += "\n\nOpen the app now and press \"I am responding\" so others know help is coming."
	return s.notify.People(ctx, e.SchoolID, to, familynotify.Notice{Kind: model.NotifyEmergency, Title: title, Body: body,
		LinkType: "EMERGENCY", LinkID: e.ID})
}

var ist = time.FixedZone("IST", 5*3600+1800)

// load returns an emergency the viewer may see, or "not found".
func (s *Service) load(ctx context.Context, schoolID, id string, v Viewer) (*model.Emergency, []model.EmergencyPerson, error) {
	e, err := s.repo.Get(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, apperrors.WithMessage(apperrors.ErrNotFound, "emergency not found")
	}
	if err != nil {
		return nil, nil, err
	}
	people, err := s.repo.People(ctx, []string{e.ID})
	if err != nil {
		return nil, nil, err
	}
	if !v.seesAll() && e.RaisedBy != v.UserID && !alerted(people, v.UserID) {
		return nil, nil, apperrors.WithMessage(apperrors.ErrNotFound, "emergency not found")
	}
	return e, people, nil
}

func alerted(people []model.EmergencyPerson, userID string) bool {
	for _, p := range people {
		if p.UserID == userID {
			return true
		}
	}
	return false
}

// Get returns one emergency.
func (s *Service) Get(ctx context.Context, schoolID, id string, v Viewer) (*View, error) {
	e, _, err := s.load(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	return s.view(ctx, e)
}

// List returns the emergencies the viewer may see. status: "", ACTIVE
// (not closed), OPEN, ACKNOWLEDGED or CLOSED.
func (s *Service) List(ctx context.Context, schoolID string, v Viewer, status string) ([]View, error) {
	status = strings.ToUpper(strings.TrimSpace(status))
	switch status {
	case "", "ACTIVE", model.EmergencyOpen, model.EmergencyAcknowledged, model.EmergencyClosed:
	default:
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "status must be ACTIVE, OPEN, ACKNOWLEDGED or CLOSED")
	}
	viewer := v.UserID
	if v.seesAll() {
		viewer = ""
	}
	rows, err := s.repo.List(ctx, schoolID, viewer, status, 200)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(rows))
	for i := range rows {
		vw, err := s.view(ctx, &rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, *vw)
	}
	return out, nil
}

func (s *Service) view(ctx context.Context, e *model.Emergency) (*View, error) {
	people, err := s.repo.People(ctx, []string{e.ID})
	if err != nil {
		return nil, err
	}
	ids := []string{e.RaisedBy}
	for _, p := range people {
		ids = append(ids, p.UserID)
	}
	names, err := s.repo.Names(ctx, e.SchoolID, ids)
	if err != nil {
		return nil, err
	}
	out := &View{Emergency: *e, RaisedByName: names[e.RaisedBy].Name, People: make([]Person, 0, len(people))}
	for _, p := range people {
		out.People = append(out.People, Person{EmergencyPerson: p, Name: names[p.UserID].Name, Role: names[p.UserID].Role})
	}
	return out, nil
}

// Acknowledge records that the viewer is responding.
func (s *Service) Acknowledge(ctx context.Context, schoolID, id string, v Viewer) (*View, error) {
	e, people, err := s.load(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if e.Status == model.EmergencyClosed {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this emergency is closed")
	}
	if v.Role == model.RoleAdmin {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "the platform admin oversees emergencies but does not respond to them")
	}
	now := s.now().UTC()
	if !alerted(people, v.UserID) {
		if v.Role != model.RolePrincipal {
			return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only people alerted about this emergency respond to it")
		}
		// A principal who joined the school after it was raised.
		if _, err := s.repo.AddPeople(ctx, []model.EmergencyPerson{{EmergencyID: e.ID, UserID: v.UserID, SchoolID: schoolID,
			Reason: model.EmergencyReasonPrincipal, AddedBy: v.UserID, CreatedAt: now}}); err != nil {
			return nil, err
		}
	}
	if _, err := s.repo.Acknowledge(ctx, e.ID, v.UserID, now); err != nil {
		return nil, err
	}
	if e.Status == model.EmergencyOpen {
		e.Status, e.UpdatedAt = model.EmergencyAcknowledged, now
		if err := s.repo.SetStatus(ctx, e); err != nil {
			return nil, err
		}
	}
	return s.view(ctx, e)
}

// mayManage: the person who raised it, or a principal.
func mayManage(e *model.Emergency, v Viewer) bool {
	return e.RaisedBy == v.UserID || v.Role == model.RolePrincipal
}

// AddPeople alerts more people.
func (s *Service) AddPeople(ctx context.Context, schoolID, id string, v Viewer, req PeopleRequest) (*View, error) {
	e, _, err := s.load(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if !mayManage(e, v) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the person who raised the emergency or the principal adds people")
	}
	if e.Status == model.EmergencyClosed {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this emergency is closed")
	}
	if len(req.People) == 0 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "people must not be empty")
	}
	picked, err := s.chosen(ctx, schoolID, v, req.People)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	rows := make([]model.EmergencyPerson, 0, len(picked))
	for _, p := range picked {
		if p.UserID == e.RaisedBy {
			continue
		}
		rows = append(rows, model.EmergencyPerson{EmergencyID: e.ID, UserID: p.UserID, SchoolID: schoolID, Reason: model.EmergencyReasonChosen, AddedBy: v.UserID, CreatedAt: now})
	}
	added, err := s.repo.AddPeople(ctx, rows)
	if err != nil {
		return nil, err
	}
	fresh := []repository.Recipient{}
	for _, a := range added {
		for _, p := range picked {
			if p.UserID == a.UserID {
				fresh = append(fresh, p)
			}
		}
	}
	n, err := s.alert(ctx, e, v, fresh)
	if err != nil {
		return nil, err
	}
	out, err := s.view(ctx, e)
	if err != nil {
		return nil, err
	}
	out.Alerted = n
	return out, nil
}

// Close ends an emergency.
func (s *Service) Close(ctx context.Context, schoolID, id string, v Viewer, req CloseRequest) (*View, error) {
	e, _, err := s.load(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if !mayManage(e, v) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the person who raised the emergency or the principal closes it")
	}
	if e.Status == model.EmergencyClosed {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this emergency is already closed")
	}
	note, err := text(req.Note, "note", 0, 400)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	by := v.UserID
	e.Status, e.ClosedBy, e.ClosedAt, e.CloseNote, e.UpdatedAt = model.EmergencyClosed, &by, &now, note, now
	if err := s.repo.SetStatus(ctx, e); err != nil {
		return nil, err
	}
	return s.view(ctx, e)
}

// People finds whom the viewer may alert, by name.
func (s *Service) People(ctx context.Context, schoolID string, v Viewer, q string) ([]repository.PersonRef, error) {
	if !MayRaise(v.Role) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only those who raise emergencies search for people to alert")
	}
	q = strings.TrimSpace(q)
	if n := utf8.RuneCountInString(q); n < 2 || n > 60 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "q must be 2 to 60 characters")
	}
	class, err := s.scopeClass(ctx, schoolID, v)
	if err != nil {
		return nil, err
	}
	return s.repo.Search(ctx, schoolID, class, v.UserID, q, 20)
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }
