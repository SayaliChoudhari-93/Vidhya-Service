package learning

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/familynotify"
)

// EnrolRequest asks to join a premium course.
type EnrolRequest struct {
	Note string `json:"note,omitempty"`
}

// DecideRequest approves, refuses or revokes an enrolment.
type DecideRequest struct {
	Reason string `json:"reason,omitempty"`
}

// Enrolment is an enrolment as the school sees it.
type Enrolment struct {
	model.LearningEnrolment
	StudentName   string `json:"studentName"`
	CourseTitle   string `json:"courseTitle"`
	GradeName     string `json:"gradeName,omitempty"`
	DecidedByName string `json:"decidedByName,omitempty"`
	// PaymentDue: approved, fee unpaid. PayOnline: it can be paid online.
	PaymentDue bool `json:"paymentDue"`
	PayOnline  bool `json:"payOnline,omitempty"`
}

// Enrol asks to join a premium course of the student's own standard. The
// principal and the student's class teacher are told. Asking again after a
// refusal or a revoke reopens the request.
func (s *Service) Enrol(ctx context.Context, schoolID, courseID string, v Viewer, req EnrolRequest) (*Enrolment, error) {
	if v.Role != model.RoleStudent {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only a student enrols")
	}
	c, a, err := s.loadCourse(ctx, schoolID, courseID, v)
	if err != nil {
		return nil, err
	}
	if c.Kind != model.CoursePremium {
		return nil, conflict("this course needs no enrolment: just watch it")
	}
	if a.student == nil {
		return nil, notFound("course")
	}
	note, err := text(req.Note, "note", 0, 400)
	if err != nil {
		return nil, err
	}
	e, err := s.repo.EnrolmentOf(ctx, schoolID, c.ID, v.UserID)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	switch {
	case e == nil:
		e = &model.LearningEnrolment{ID: uuid.NewString(), SchoolID: schoolID, CourseID: c.ID, StudentID: v.UserID, CreatedAt: now}
	case e.Status == model.EnrolmentRequested || e.Status == model.EnrolmentApproved:
		return nil, conflict("you have already asked for this course")
	}
	// A fee already paid (before a withdrawal) is kept: no second charge.
	e.Status, e.Note, e.Reason, e.DecidedBy, e.DecidedAt, e.UpdatedAt = model.EnrolmentRequested, note, "", nil, nil, now
	if err := s.repo.SaveEnrolment(ctx, e); err != nil {
		return nil, err
	}
	to, err := s.repo.Deciders(ctx, schoolID, v.UserID)
	if err != nil {
		return nil, err
	}
	names, err := s.repo.Names(ctx, []string{v.UserID})
	if err != nil {
		return nil, err
	}
	if s.notify != nil {
		_, _ = s.notify.People(ctx, schoolID, to, familynotify.Notice{Kind: model.NotifyEnrolmentRequested,
			Title: "Enrolment request: " + c.Title,
			Body: fmt.Sprintf("%s (%s) asks to join the premium course \"%s\". Approve or refuse it under Learning, Enrolment requests.",
				names[v.UserID], GradeName(*c.GradeLevel), c.Title),
			LinkType: "LEARNING_ENROLMENT", LinkID: e.ID, InAppOnly: true})
	}
	return s.enrolmentView(ctx, schoolID, e)
}

func (s *Service) enrolmentView(ctx context.Context, schoolID string, e *model.LearningEnrolment) (*Enrolment, error) {
	rows, err := s.enrolmentViews(ctx, schoolID, []model.LearningEnrolment{*e})
	if err != nil {
		return nil, err
	}
	return &rows[0], nil
}

func (s *Service) enrolmentViews(ctx context.Context, schoolID string, rows []model.LearningEnrolment) ([]Enrolment, error) {
	users := []string{}
	courses := map[string]*model.LearningCourse{}
	for _, e := range rows {
		users = append(users, e.StudentID)
		if e.DecidedBy != nil {
			users = append(users, *e.DecidedBy)
		}
		if _, ok := courses[e.CourseID]; !ok {
			c, err := s.repo.Course(ctx, e.CourseID)
			if err != nil {
				return nil, err
			}
			courses[e.CourseID] = c
		}
	}
	names, err := s.repo.Names(ctx, users)
	if err != nil {
		return nil, err
	}
	out := make([]Enrolment, 0, len(rows))
	for _, e := range rows {
		c := courses[e.CourseID]
		view := Enrolment{LearningEnrolment: e, StudentName: names[e.StudentID], CourseTitle: c.Title}
		view.PaymentDue = e.Status == model.EnrolmentApproved && !e.Paid()
		view.PayOnline = view.PaymentDue && s.PaysOnline()
		if c.GradeLevel != nil {
			view.GradeName = GradeName(*c.GradeLevel)
		}
		if e.DecidedBy != nil {
			view.DecidedByName = names[*e.DecidedBy]
		}
		out = append(out, view)
	}
	return out, nil
}

// ListEnrolments lists enrolments: all of the school for the principal and
// the admin, those of the class teacher's divisions for a teacher, the
// student's own, a parent's children's.
func (s *Service) ListEnrolments(ctx context.Context, schoolID string, v Viewer, status string) ([]Enrolment, error) {
	status = strings.ToUpper(strings.TrimSpace(status))
	if status != "" && status != model.EnrolmentRequested && status != model.EnrolmentApproved &&
		status != model.EnrolmentRejected && status != model.EnrolmentRevoked && status != "PAYMENT_DUE" && status != "PAID" {
		return nil, bad("status must be REQUESTED, APPROVED, PAYMENT_DUE, PAID, REJECTED or REVOKED")
	}
	var students []string
	switch v.Role {
	case model.RoleAdmin, model.RolePrincipal, model.RoleAccountant:
	case model.RoleTeacher:
		ids, err := s.repo.StudentsOfClassTeacher(ctx, schoolID, v.UserID)
		if err != nil {
			return nil, err
		}
		students = append([]string{}, ids...)
	case model.RoleStudent:
		students = []string{v.UserID}
	case model.RoleParent:
		kids, err := s.repo.ChildrenOf(ctx, schoolID, v.UserID)
		if err != nil {
			return nil, err
		}
		students = []string{}
		for _, k := range kids {
			students = append(students, k.UserID)
		}
	default:
		return []Enrolment{}, nil
	}
	rows, err := s.repo.Enrolments(ctx, schoolID, students, nil, status)
	if err != nil {
		return nil, err
	}
	return s.enrolmentViews(ctx, schoolID, rows)
}

// mayDecide reports whether v decides e: the principal, or the class
// teacher of the student's division.
func (s *Service) mayDecide(ctx context.Context, schoolID string, e *model.LearningEnrolment, v Viewer) (bool, error) {
	switch v.Role {
	case model.RolePrincipal:
		return true, nil
	case model.RoleTeacher:
		return s.repo.IsClassTeacherOf(ctx, schoolID, v.UserID, e.StudentID)
	}
	return false, nil
}

// Decide approves (to APPROVED), refuses (REJECTED) or revokes (REVOKED)
// an enrolment. The student is told.
func (s *Service) Decide(ctx context.Context, schoolID, id string, v Viewer, to string, req DecideRequest) (*Enrolment, error) {
	e, err := s.repo.Enrolment(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound("enrolment")
	}
	if err != nil {
		return nil, err
	}
	ok, err := s.mayDecide(ctx, schoolID, e, v)
	if err != nil {
		return nil, err
	}
	if !ok {
		if v.Role == model.RoleTeacher {
			return nil, notFound("enrolment")
		}
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "the principal or the student's class teacher decides")
	}
	reason, err := text(req.Reason, "reason", 0, 400)
	if err != nil {
		return nil, err
	}
	switch to {
	case model.EnrolmentApproved, model.EnrolmentRejected:
		if e.Status != model.EnrolmentRequested {
			return nil, conflict("only a waiting request can be approved or refused")
		}
	case model.EnrolmentRevoked:
		if e.Status != model.EnrolmentApproved {
			return nil, conflict("only an approved enrolment can be revoked")
		}
	default:
		return nil, bad("unknown decision")
	}
	now := s.now().UTC()
	by := v.UserID
	e.Status, e.Reason, e.DecidedBy, e.DecidedAt, e.UpdatedAt = to, reason, &by, &now, now
	if to == model.EnrolmentApproved && e.PaidAt == nil {
		// The fee is fixed at approval, at the course's price then.
		c, err := s.repo.Course(ctx, e.CourseID)
		if err != nil {
			return nil, err
		}
		e.AmountPaise = c.PricePaise
	}
	if err := s.repo.SaveEnrolment(ctx, e); err != nil {
		return nil, err
	}
	view, err := s.enrolmentView(ctx, schoolID, e)
	if err != nil {
		return nil, err
	}
	if st, err := s.repo.Recipient(ctx, schoolID, e.StudentID); err == nil && st != nil && s.notify != nil {
		word := map[string]string{model.EnrolmentApproved: "approved: you can watch it now",
			model.EnrolmentRejected: "not approved", model.EnrolmentRevoked: "withdrawn"}[to]
		if to == model.EnrolmentApproved && !e.Paid() {
			word = fmt.Sprintf("approved. Pay the course fee of %s to start watching (online, or at the school office)", Rupees(e.AmountPaise))
		}
		body := fmt.Sprintf("Your enrolment in \"%s\" was %s.", view.CourseTitle, word)
		if reason != "" {
			body += "\n\nReason: " + reason
		}
		_, _ = s.notify.People(ctx, schoolID, []repository.Recipient{*st}, familynotify.Notice{Kind: model.NotifyEnrolmentDecided,
			Title: "Course enrolment: " + view.CourseTitle, Body: body, LinkType: "LEARNING_COURSE", LinkID: e.CourseID, InAppOnly: true})
	}
	return view, nil
}

// StudentLearning is a student's courses and progress, for the student's
// parents, teachers, the principal and the admin.
func (s *Service) StudentLearning(ctx context.Context, schoolID, studentID string, v Viewer) ([]Course, error) {
	switch v.Role {
	case model.RoleAdmin, model.RolePrincipal, model.RoleTeacher:
	case model.RoleParent:
		kids, err := s.repo.ChildrenOf(ctx, schoolID, v.UserID)
		if err != nil {
			return nil, err
		}
		mine := false
		for _, k := range kids {
			mine = mine || k.UserID == studentID
		}
		if !mine {
			return nil, notFound("student")
		}
	case model.RoleStudent:
		if studentID != v.UserID {
			return nil, notFound("student")
		}
	default:
		return nil, apperrors.ErrForbidden
	}
	l, err := s.repo.LearnerOf(ctx, schoolID, studentID)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, notFound("student")
	}
	// The list is built as the student sees it.
	sv := Viewer{UserID: studentID, Role: model.RoleStudent}
	return s.ListCourses(ctx, schoolID, sv, ListFilter{})
}
