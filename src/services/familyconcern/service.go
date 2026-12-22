// Package familyconcern is a two-way thread about one child between the
// child's parents and the school. Either side opens it: a parent ("Riya
// is anxious about the maths test"), or a teacher or the principal ("Arjun
// has seemed withdrawn this week"). The other side is told at once, in the
// app and by email, and every reply and the closing are told the same way.
//
// Who sees a concern:
//   - the child's parents (linked, active, not barred by a court order);
//   - the class teacher of the child's division;
//   - the teacher who raised it;
//   - the principal (and the platform admin, who oversees the school).
//
// Other teachers, the accountant, custom roles and the student do not.
// Abuse goes to the complaint box or a child-protection concern, not here.
//
// Messages are encrypted at rest. Emails and notifications carry the
// child's first name and the subject only, never the message, because a
// family inbox may be shared.
package familyconcern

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
	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/familynotify"
	"vidhya-service/src/util"
)

// Parents checks a parent's link to a child.
type Parents interface {
	ExistsLink(ctx context.Context, parentID, studentID string) (bool, error)
	ActiveBlockExists(ctx context.Context, schoolID, parentID, studentID string) (bool, error)
}

// Teaching checks whether a teacher teaches a child.
type Teaching interface {
	TeacherTeachesStudent(ctx context.Context, teacherID, studentID string) (bool, error)
}

// Service handles family concerns.
type Service struct {
	repo     *repository.FamilyConcernRepository
	parents  Parents
	teaching Teaching
	notices  *familynotify.Notifier
	box      *util.SecretBox
	now      func() time.Time
}

// NewService creates a Service. key is PII_ENCRYPTION_KEY.
func NewService(repo *repository.FamilyConcernRepository, key string, parents Parents, teaching Teaching, notices *familynotify.Notifier) (*Service, error) {
	box, err := util.NewSecretBox("vidhya-family-concern:" + key)
	if err != nil {
		return nil, fmt.Errorf("familyconcern.NewService: %w", err)
	}
	return &Service{repo: repo, parents: parents, teaching: teaching, notices: notices, box: box, now: time.Now}, nil
}

// Viewer is the signed-in user.
type Viewer struct {
	UserID string
	Role   model.Role
}

// Concern is a concern with its messages (on Get) and the child's name.
type Concern struct {
	model.FamilyConcern
	ChildFirstName string                       `json:"childFirstName,omitempty"`
	Messages       []model.FamilyConcernMessage `json:"messages,omitempty"`
}

// RaiseRequest opens a concern.
type RaiseRequest struct {
	Topic   string `json:"topic"`
	Subject string `json:"subject"`
	Message string `json:"message"`
}

// MessageRequest is a reply.
type MessageRequest struct {
	Message string `json:"message"`
}

func invalid(msg string) error { return apperrors.WithMessage(apperrors.ErrInvalidPayload, msg) }

func checkMessage(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < 2 || n > 4000 {
		return "", invalid("message must be 2-4000 characters")
	}
	return s, nil
}

func (s *Service) checkRaise(req RaiseRequest) (RaiseRequest, error) {
	req.Topic = strings.ToUpper(strings.TrimSpace(req.Topic))
	if req.Topic == "" {
		req.Topic = "OTHER"
	}
	ok := false
	for _, t := range model.FamilyConcernTopics {
		ok = ok || t == req.Topic
	}
	if !ok {
		return req, invalid("topic must be one of " + strings.Join(model.FamilyConcernTopics, ", "))
	}
	req.Subject = strings.TrimSpace(req.Subject)
	if n := utf8.RuneCountInString(req.Subject); n < 3 || n > 150 {
		return req, invalid("subject must be 3-150 characters")
	}
	msg, err := checkMessage(req.Message)
	req.Message = msg
	return req, err
}

// mayRaise is the rule for opening a concern about a child.
func (s *Service) mayRaise(ctx context.Context, schoolID, studentID string, v Viewer) error {
	switch v.Role {
	case model.RoleAdmin, model.RolePrincipal:
		return nil
	case model.RoleTeacher:
		ok, err := s.teaching.TeacherTeachesStudent(ctx, v.UserID, studentID)
		if err != nil {
			return err
		}
		if !ok {
			return apperrors.WithMessage(apperrors.ErrForbidden, "teachers may raise a concern only about a child they teach")
		}
		return nil
	case model.RoleParent:
		ok, err := s.parentOf(ctx, schoolID, studentID, v)
		if err != nil {
			return err
		}
		if !ok {
			return apperrors.WithMessage(apperrors.ErrForbidden, "parents may only raise a concern about their own child")
		}
		return nil
	}
	return apperrors.ErrForbidden
}

// parentOf: linked to the child and not barred by a court order.
func (s *Service) parentOf(ctx context.Context, schoolID, studentID string, v Viewer) (bool, error) {
	blocked, err := s.parents.ActiveBlockExists(ctx, schoolID, v.UserID, studentID)
	if err != nil || blocked {
		return false, err
	}
	return s.parents.ExistsLink(ctx, v.UserID, studentID)
}

// canSee is the read rule; see the package comment.
func (s *Service) canSee(ctx context.Context, c *model.FamilyConcern, v Viewer) (bool, error) {
	switch v.Role {
	case model.RoleAdmin, model.RolePrincipal:
		return true, nil
	case model.RoleTeacher:
		if c.RaisedBy != nil && *c.RaisedBy == v.UserID {
			return true, nil
		}
		return s.repo.IsClassTeacherOf(ctx, c.SchoolID, v.UserID, c.StudentUserID)
	case model.RoleParent:
		return s.parentOf(ctx, c.SchoolID, c.StudentUserID, v)
	}
	return false, nil
}

// Raise opens a concern about a child and tells the other side.
func (s *Service) Raise(ctx context.Context, schoolID, studentID string, v Viewer, req RaiseRequest) (*Concern, error) {
	req, err := s.checkRaise(req)
	if err != nil {
		return nil, err
	}
	if err := s.mayRaise(ctx, schoolID, studentID, v); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	uid := v.UserID
	c := &model.FamilyConcern{ID: uuid.NewString(), SchoolID: schoolID, StudentUserID: studentID, RaisedBy: &uid,
		RaisedByRole: v.Role, Topic: req.Topic, Subject: req.Subject, Status: model.FamilyConcernOpen, CreatedAt: now, UpdatedAt: now}
	m, err := s.message(c, v, req.Message, now)
	if err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, c, m); err != nil {
		return nil, fmt.Errorf("familyconcern.Raise: %w", err)
	}
	s.tell(ctx, c, v, "raised")
	return s.Get(ctx, schoolID, c.ID, v)
}

func (s *Service) message(c *model.FamilyConcern, v Viewer, body string, now time.Time) (*model.FamilyConcernMessage, error) {
	id := uuid.NewString()
	enc, err := s.box.SealFor(body, "message:"+id)
	if err != nil {
		return nil, fmt.Errorf("familyconcern: seal: %w", err)
	}
	uid := v.UserID
	return &model.FamilyConcernMessage{ID: id, ConcernID: c.ID, SchoolID: c.SchoolID, AuthorID: &uid, AuthorRole: v.Role, BodyEnc: enc, CreatedAt: now}, nil
}

// load returns the concern if v may see it; otherwise not found (so a
// concern's existence is not revealed).
func (s *Service) load(ctx context.Context, schoolID, id string, v Viewer) (*model.FamilyConcern, error) {
	c, err := s.repo.Get(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "concern not found")
	}
	if err != nil {
		return nil, fmt.Errorf("familyconcern.load: %w", err)
	}
	ok, err := s.canSee(ctx, c, v)
	if err != nil {
		return nil, fmt.Errorf("familyconcern.load: %w", err)
	}
	if !ok {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "concern not found")
	}
	return c, nil
}

// Get returns a concern with its messages.
func (s *Service) Get(ctx context.Context, schoolID, id string, v Viewer) (*Concern, error) {
	c, err := s.load(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	msgs, err := s.repo.Messages(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	for i := range msgs {
		body, err := s.box.OpenFor(msgs[i].BodyEnc, "message:"+msgs[i].ID)
		if err != nil {
			return nil, fmt.Errorf("familyconcern.Get: open: %w", err)
		}
		msgs[i].Body = body
	}
	out := &Concern{FamilyConcern: *c, Messages: msgs}
	out.ChildFirstName = s.childName(ctx, c)
	return out, nil
}

func (s *Service) childName(ctx context.Context, c *model.FamilyConcern) string {
	if s.notices == nil {
		return ""
	}
	names, err := s.notices.Repo.StudentFirstNames(ctx, c.SchoolID, []string{c.StudentUserID})
	if err != nil {
		return ""
	}
	return names[c.StudentUserID]
}

// List returns the concerns the viewer may see.
func (s *Service) List(ctx context.Context, schoolID string, v Viewer, status, studentID string) ([]model.FamilyConcern, error) {
	status = strings.ToUpper(strings.TrimSpace(status))
	if status != "" && status != model.FamilyConcernOpen && status != model.FamilyConcernClosed {
		return nil, invalid("status must be OPEN or CLOSED")
	}
	f := repository.FamilyConcernFilter{Status: status, StudentID: studentID}
	switch v.Role {
	case model.RoleAdmin, model.RolePrincipal:
		f.AllOfSchool = true
	case model.RoleTeacher:
		f.TeacherID = v.UserID
	case model.RoleParent:
		f.ParentID = v.UserID
	default:
		return nil, apperrors.ErrForbidden
	}
	return s.repo.List(ctx, schoolID, f)
}

// Reply adds a message to an open concern and tells the other side.
func (s *Service) Reply(ctx context.Context, schoolID, id string, v Viewer, req MessageRequest) (*Concern, error) {
	body, err := checkMessage(req.Message)
	if err != nil {
		return nil, err
	}
	c, err := s.load(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if c.Status == model.FamilyConcernClosed {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this concern is closed; raise a new one")
	}
	m, err := s.message(c, v, body, s.now().UTC())
	if err != nil {
		return nil, err
	}
	if err := s.repo.AddMessage(ctx, c, m); err != nil {
		return nil, fmt.Errorf("familyconcern.Reply: %w", err)
	}
	s.tell(ctx, c, v, "replied")
	return s.Get(ctx, schoolID, id, v)
}

// Close closes a concern, with an optional last message. Either side may
// close it.
func (s *Service) Close(ctx context.Context, schoolID, id string, v Viewer, req MessageRequest) (*Concern, error) {
	c, err := s.load(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if c.Status == model.FamilyConcernClosed {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this concern is already closed")
	}
	now := s.now().UTC()
	if strings.TrimSpace(req.Message) != "" {
		body, err := checkMessage(req.Message)
		if err != nil {
			return nil, err
		}
		m, err := s.message(c, v, body, now)
		if err != nil {
			return nil, err
		}
		if err := s.repo.AddMessage(ctx, c, m); err != nil {
			return nil, fmt.Errorf("familyconcern.Close: %w", err)
		}
	}
	uid := v.UserID
	c.Status, c.ClosedAt, c.ClosedBy, c.UpdatedAt = model.FamilyConcernClosed, &now, &uid, now
	if err := s.repo.Save(ctx, c); err != nil {
		return nil, err
	}
	s.tell(ctx, c, v, "closed")
	return s.Get(ctx, schoolID, id, v)
}

// tell sends the notice for an event to everyone on the thread except
// the actor. A parent's action goes to the school side; a staff member's
// to the parents (and to the other staff on the thread). Failures are
// logged; the action stands.
func (s *Service) tell(ctx context.Context, c *model.FamilyConcern, actor Viewer, event string) {
	if s.notices == nil {
		return
	}
	if err := s.tellStaff(ctx, c, actor, event); err != nil {
		logger.Log.ErrorCtx(ctx, "FAMILY_CONCERN_NOTICE_FAILED", "concern %s (%s): staff: %v", c.ID, event, err)
	}
	if actor.Role != model.RoleParent {
		title, body := parentText(c, event)
		_, err := s.notices.Parents(ctx, c.SchoolID, []familynotify.ChildNotice{{StudentID: c.StudentUserID,
			Kind: kindOf(event), Title: title, Body: body, LinkType: "FAMILY_CONCERN", LinkID: c.ID}})
		if err != nil {
			logger.Log.ErrorCtx(ctx, "FAMILY_CONCERN_NOTICE_FAILED", "concern %s (%s): parents: %v", c.ID, event, err)
		}
	}
}

func kindOf(event string) string {
	if event == "raised" {
		return model.NotifyFamilyConcern
	}
	return model.NotifyFamilyConcernReply
}

func (s *Service) tellStaff(ctx context.Context, c *model.FamilyConcern, actor Viewer, event string) error {
	r := s.notices.Repo
	var to []repository.Recipient
	if ct, err := r.ClassTeacherOf(ctx, c.SchoolID, c.StudentUserID); err != nil {
		return err
	} else if ct != nil {
		to = append(to, *ct)
	}
	principals, err := r.Principals(ctx, c.SchoolID)
	if err != nil {
		return err
	}
	to = append(to, principals...)
	if c.RaisedBy != nil && c.RaisedByRole == model.RoleTeacher {
		raiser, err := r.People(ctx, c.SchoolID, []string{*c.RaisedBy})
		if err != nil {
			return err
		}
		to = append(to, raiser...)
	}
	var others []repository.Recipient
	for _, p := range to {
		if p.UserID != actor.UserID {
			others = append(others, p)
		}
	}
	child := s.childName(ctx, c)
	if child == "" {
		child = "a child"
	}
	who := "A parent"
	if actor.Role != model.RoleParent {
		who = "A colleague"
	}
	var title string
	switch event {
	case "raised":
		title = fmt.Sprintf("%s raised a concern about %s: %s", who, child, c.Subject)
	case "replied":
		title = fmt.Sprintf("New reply about %s: %s", child, c.Subject)
	default:
		title = fmt.Sprintf("Concern about %s closed: %s", child, c.Subject)
	}
	body := fmt.Sprintf("Topic: %s. Open the concern in the app to read it and reply.", strings.ToLower(c.Topic))
	_, err = s.notices.People(ctx, c.SchoolID, others, familynotify.Notice{Kind: kindOf(event), Title: title, Body: body, LinkType: "FAMILY_CONCERN", LinkID: c.ID})
	return err
}

// parentText is what parents see when the school raises, replies or closes.
func parentText(c *model.FamilyConcern, event string) (title, body string) {
	switch event {
	case "raised":
		return "The school would like to talk with you about {child}: " + c.Subject,
			"The school has written to you about {child} (topic: " + strings.ToLower(c.Topic) + "). Please read the message in the app and reply there; the class teacher and the principal will see your answer."
	case "replied":
		return "The school replied about {child}: " + c.Subject,
			"There is a new reply about {child}. Please read it in the app."
	}
	return "Concern about {child} closed: " + c.Subject,
		"The school has closed this conversation about {child}. You can read it in the app, and raise a new concern at any time."
}
