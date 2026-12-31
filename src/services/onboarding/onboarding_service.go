// Package onboarding provisions a complete school in one atomic call: the
// school itself, its principal, academic year, subjects, teachers, classes
// (with class teacher and subject-teacher assignments) and grading bands.
//
// Everything runs inside a single database transaction - if any part fails
// (duplicate email, bad date, unknown subject...) nothing is written, so a
// half-onboarded school can never exist. Users are created WITHOUT a
// password; each receives an invitation email (queued in the same
// transaction via the outbox) with a one-time "set your password" link, so
// the platform operator never knows anyone's password.
package onboarding

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/academic"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/services/calendar"
	"vidhya-service/src/services/grading"
	"vidhya-service/src/services/school"
	"vidhya-service/src/services/teacher"
	"vidhya-service/src/util"
)

// Payload size limits keep a single request bounded.
const (
	maxTeachers = 500
	maxClasses  = 300
	maxSubjects = 100
	maxBands    = 20
)

// Request is the payload for POST /v1/onboarding/schools.
type Request struct {
	School       school.CreateRequest            `json:"school"`
	Principal    PersonRequest                   `json:"principal"`
	AcademicYear *calendar.CreateYearRequest     `json:"academicYear,omitempty"`
	Subjects     []academic.CreateSubjectRequest `json:"subjects,omitempty"`
	Teachers     []TeacherRequest                `json:"teachers,omitempty"`
	Classes      []ClassRequest                  `json:"classes,omitempty"`
	GradingBands []grading.CreateBandRequest     `json:"gradingBands,omitempty"`
}

// PersonRequest describes a user to invite. No password is accepted.
type PersonRequest struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
}

// TeacherRequest describes a teacher to invite.
type TeacherRequest struct {
	PersonRequest
	EmployeeNumber string `json:"employeeNumber"`
}

// ClassRequest describes a class. Teachers are referenced by email and
// subjects by name because neither has an ID before onboarding.
type ClassRequest struct {
	Name              string                `json:"name"`
	Section           string                `json:"section"`
	AcademicYear      string                `json:"academicYear,omitempty"` // defaults to academicYear.name
	ClassTeacherEmail string                `json:"classTeacherEmail,omitempty"`
	Subjects          []ClassSubjectRequest `json:"subjects,omitempty"`
}

// ClassSubjectRequest assigns a subject (by name) and optional teacher.
type ClassSubjectRequest struct {
	Subject      string `json:"subject"`
	TeacherEmail string `json:"teacherEmail,omitempty"`
}

// Result summarises what was created.
type Result struct {
	SchoolID       string            `json:"schoolId"`
	SchoolCode     string            `json:"schoolCode"`
	PrincipalID    string            `json:"principalId"`
	AcademicYearID string            `json:"academicYearId,omitempty"`
	Subjects       map[string]string `json:"subjects"` // name -> id
	Teachers       map[string]string `json:"teachers"` // email -> userId
	Classes        []CreatedClass    `json:"classes"`
	GradingBands   int               `json:"gradingBands"`
	InvitesQueued  int               `json:"invitesQueued"`
}

// CreatedClass is one created class.
type CreatedClass struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Section string `json:"section"`
}

// Service implements school onboarding.
type Service struct {
	db      *gorm.DB
	authSvc *auth.Service
}

// NewService creates an onboarding Service.
func NewService(db *gorm.DB, authSvc *auth.Service) *Service {
	return &Service{db: db, authSvc: authSvc}
}

// Onboard validates the whole payload first, then creates everything in one
// transaction.
func (s *Service) Onboard(ctx context.Context, req Request) (*Result, error) {
	if err := validate(&req); err != nil {
		return nil, err
	}

	var result *Result
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		result, err = s.onboardTx(ctx, tx, req)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) onboardTx(ctx context.Context, tx *gorm.DB, req Request) (*Result, error) {
	authTx := s.authSvc.WithDB(tx)
	pilotRepo := repository.NewPilotRepository(tx)
	schoolSvc := school.NewService(repository.NewSchoolRepository(tx))
	academicSvc := academic.NewService(repository.NewAcademicRepository(tx))
	teacherSvc := teacher.NewService(repository.NewTeacherRepository(tx), repository.NewUserRepository(tx), authTx)
	calendarSvc := calendar.NewService(pilotRepo)
	gradingSvc := grading.NewService(pilotRepo)

	res := &Result{Subjects: map[string]string{}, Teachers: map[string]string{}}

	// 1. School
	sch, err := schoolSvc.Create(ctx, req.School)
	if err != nil {
		return nil, wrap("school", err)
	}
	res.SchoolID, res.SchoolCode = sch.ID, sch.Code
	schoolID := sch.ID

	// 2. Principal (invited)
	p := req.Principal
	principal, err := authTx.CreateUser(ctx, auth.CreateUserRequest{
		SchoolID: &schoolID, SchoolName: sch.Name, Role: model.RolePrincipal,
		FirstName: p.FirstName, LastName: p.LastName, Email: p.Email, Phone: p.Phone,
	})
	if err != nil {
		return nil, wrap("principal", err)
	}
	if err := schoolSvc.SetPrincipal(ctx, schoolID, principal.ID); err != nil {
		return nil, wrap("principal", err)
	}
	res.PrincipalID = principal.ID
	res.InvitesQueued++

	// 3. Academic year
	defaultYear := ""
	if req.AcademicYear != nil {
		y := *req.AcademicYear
		y.IsCurrent = true
		year, err := calendarSvc.CreateAcademicYear(ctx, schoolID, y)
		if err != nil {
			return nil, wrap("academicYear", err)
		}
		res.AcademicYearID = year.ID
		defaultYear = year.Name
	}

	// 4. Subjects
	for i, sub := range req.Subjects {
		created, err := academicSvc.CreateSubject(ctx, schoolID, sub)
		if err != nil {
			return nil, wrap(fmt.Sprintf("subjects[%d]", i), err)
		}
		res.Subjects[created.Name] = created.ID
	}

	// 5. Teachers (invited)
	for i, t := range req.Teachers {
		created, err := teacherSvc.CreateWithSchoolName(ctx, schoolID, sch.Name, teacher.CreateRequest{
			FirstName: t.FirstName, LastName: t.LastName, Email: t.Email, Phone: t.Phone,
			EmployeeNumber: t.EmployeeNumber,
		})
		if err != nil {
			return nil, wrap(fmt.Sprintf("teachers[%d]", i), err)
		}
		res.Teachers[strings.ToLower(created.Email)] = created.UserID
		res.InvitesQueued++
	}

	teacherID := func(email string) (*string, error) {
		if email == "" {
			return nil, nil
		}
		id, ok := res.Teachers[strings.ToLower(strings.TrimSpace(email))]
		if !ok {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "unknown teacher email "+email)
		}
		return &id, nil
	}
	subjectID := func(name string) (string, error) {
		for n, id := range res.Subjects {
			if strings.EqualFold(n, strings.TrimSpace(name)) {
				return id, nil
			}
		}
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "unknown subject "+name)
	}

	// 6. Classes + subject/teacher assignments
	for i, c := range req.Classes {
		field := fmt.Sprintf("classes[%d]", i)
		ctID, err := teacherID(c.ClassTeacherEmail)
		if err != nil {
			return nil, wrap(field, err)
		}
		year := c.AcademicYear
		if year == "" {
			year = defaultYear
		}
		class, err := academicSvc.CreateClass(ctx, schoolID, academic.CreateClassRequest{
			Name: c.Name, Section: c.Section, AcademicYear: year, ClassTeacherID: ctID,
		})
		if err != nil {
			return nil, wrap(field, err)
		}
		res.Classes = append(res.Classes, CreatedClass{ID: class.ID, Name: class.Name, Section: class.Section})
		for j, cs := range c.Subjects {
			sf := fmt.Sprintf("%s.subjects[%d]", field, j)
			sid, err := subjectID(cs.Subject)
			if err != nil {
				return nil, wrap(sf, err)
			}
			tid, err := teacherID(cs.TeacherEmail)
			if err != nil {
				return nil, wrap(sf, err)
			}
			if tid != nil {
				// Naming the teacher of a subject at onboarding records
				// them as an expert in it (teacher_subjects).
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.TeacherSubject{
					TeacherUserID: *tid, SubjectID: sid, SchoolID: schoolID, CreatedAt: time.Now()}).Error; err != nil {
					return nil, wrap(sf, err)
				}
			}
			if _, err := academicSvc.AssignSubjectToClass(ctx, class.ID, academic.AssignSubjectRequest{
				SubjectID: sid, TeacherID: tid,
			}); err != nil {
				return nil, wrap(sf, err)
			}
		}
	}

	// 7. Grading bands
	for i, b := range req.GradingBands {
		if _, err := gradingSvc.CreateBand(ctx, schoolID, b); err != nil {
			return nil, wrap(fmt.Sprintf("gradingBands[%d]", i), err)
		}
		res.GradingBands++
	}
	return res, nil
}

// validate performs all cheap checks before any write.
func validate(req *Request) error {
	bad := func(msg string) error { return apperrors.WithMessage(apperrors.ErrInvalidPayload, msg) }
	if util.IsStrEmpty(req.School.Name) || util.IsStrEmpty(req.School.Code) {
		return bad("school.name and school.code are required")
	}
	if util.IsStrEmpty(req.Principal.Email) {
		return bad("principal is required")
	}
	if len(req.Teachers) > maxTeachers || len(req.Classes) > maxClasses ||
		len(req.Subjects) > maxSubjects || len(req.GradingBands) > maxBands {
		return bad(fmt.Sprintf("too many items (max %d teachers, %d classes, %d subjects, %d grading bands)",
			maxTeachers, maxClasses, maxSubjects, maxBands))
	}
	emails := map[string]bool{strings.ToLower(strings.TrimSpace(req.Principal.Email)): true}
	for i, t := range req.Teachers {
		e := strings.ToLower(strings.TrimSpace(t.Email))
		if emails[e] {
			return bad(fmt.Sprintf("teachers[%d]: duplicate email %s in request", i, t.Email))
		}
		emails[e] = true
	}
	if len(req.Classes) > 0 && req.AcademicYear == nil {
		for i, c := range req.Classes {
			if c.AcademicYear == "" {
				return bad(fmt.Sprintf("classes[%d]: academicYear is required when no top-level academicYear is given", i))
			}
		}
	}
	return nil
}

// wrap prefixes the failing section so the caller knows what to fix.
func wrap(field string, err error) error {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return apperrors.WithMessage(appErr, field+": "+appErr.Message)
	}
	return fmt.Errorf("onboarding %s: %w", field, err)
}
