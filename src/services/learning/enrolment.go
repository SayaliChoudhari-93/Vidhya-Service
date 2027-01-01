package learning

import (
	"context"
	"strings"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
)

// The school's own paid courses (kind PREMIUM with a school) were replaced
// by the platform's Premium package and Premium Pro (pro.go). Their
// enrolments and the fees recorded for them stay readable as history.

// Enrolment is an enrolment as the school sees it.
type Enrolment struct {
	model.LearningEnrolment
	StudentName   string `json:"studentName"`
	CourseTitle   string `json:"courseTitle"`
	GradeName     string `json:"gradeName,omitempty"`
	DecidedByName string `json:"decidedByName,omitempty"`
	// PaymentDue: approved, fee unpaid (history).
	PaymentDue bool `json:"paymentDue"`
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

// StudentLearning is a student's courses and progress, for the student's
// parents, teachers, the principal and the admin. Premium Pro courses are
// the student's own business with the company: teachers and the principal
// do not see them.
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
	rows, err := s.ListCourses(ctx, schoolID, sv, ListFilter{})
	if err != nil {
		return nil, err
	}
	if v.Role == model.RolePrincipal || v.Role == model.RoleTeacher {
		rows = withoutPro(rows)
	}
	return rows, nil
}

// withoutPro drops Premium Pro courses from a list (for school staff).
func withoutPro(rows []Course) []Course {
	out := rows[:0]
	for _, c := range rows {
		if c.Kind != model.CoursePremiumPro {
			out = append(out, c)
		}
	}
	return out
}
