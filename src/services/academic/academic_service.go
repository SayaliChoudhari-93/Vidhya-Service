// Package academic implements CRUD for classes, subjects, and the
// class<->subject (with teacher) assignments that attendance/exams hang off.
package academic

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// Service implements class/subject/class-subject CRUD.
type Service struct {
	repo *repository.AcademicRepository
}

// NewService creates an academic Service.
func NewService(repo *repository.AcademicRepository) *Service {
	return &Service{repo: repo}
}

// --------------------------------------------------------------- classes ---

// CreateClassRequest is the payload for creating a class.
type CreateClassRequest struct {
	Name           string  `json:"name"`
	Section        string  `json:"section"`
	AcademicYear   string  `json:"academicYear"`
	ClassTeacherID *string `json:"classTeacherId,omitempty"`
	// GradeLevel orders standards; derived from Name ("1".."12", Nursery,
	// LKG, UKG) when omitted.
	GradeLevel *int `json:"gradeLevel,omitempty"`
}

// CreateClass inserts a new class for a school.
func (s *Service) CreateClass(ctx context.Context, schoolID string, req CreateClassRequest) (*model.Class, error) {
	if util.IsStrEmpty(req.Name) || util.IsStrEmpty(req.AcademicYear) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name and academicYear are required")
	}
	level, err := checkClassFields(req.Name, req.Section, req.AcademicYear, req.GradeLevel)
	if err != nil {
		return nil, err
	}
	exists, err := s.repo.ExistsClass(ctx, schoolID, req.Name, req.Section, req.AcademicYear, "")
	if err != nil {
		return nil, fmt.Errorf("academic.CreateClass: check existing: %w", err)
	}
	if exists {
		return nil, apperrors.WithMessage(apperrors.ErrConflict,
			"a class with this name, section, and academic year already exists")
	}
	class := &model.Class{
		ID:             uuid.NewString(),
		SchoolID:       schoolID,
		Name:           req.Name,
		Section:        req.Section,
		AcademicYear:   req.AcademicYear,
		ClassTeacherID: req.ClassTeacherID,
		GradeLevel:     level,
	}
	if err := s.repo.CreateClass(ctx, class); err != nil {
		return nil, fmt.Errorf("academic.CreateClass: %w", err)
	}
	return class, nil
}

// GetClass fetches a class by ID, scoped to the caller's school.
func (s *Service) GetClass(ctx context.Context, schoolID, id string) (*model.Class, error) {
	class, err := s.repo.GetClassByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("academic.GetClass: %w", err)
	}
	if class.SchoolID != schoolID {
		return nil, apperrors.ErrNotFound
	}
	return class, nil
}

// ListClasses lists classes for a school.
func (s *Service) ListClasses(ctx context.Context, schoolID string, scope repository.DivisionScope, limit, offset int) ([]model.Class, error) {
	classes, err := s.repo.ListClassesBySchool(ctx, schoolID, scope, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("academic.ListClasses: %w", err)
	}
	return classes, nil
}

// UpdateClassRequest is the payload for updating a class.
type UpdateClassRequest struct {
	Name           *string `json:"name,omitempty"`
	Section        *string `json:"section,omitempty"`
	ClassTeacherID *string `json:"classTeacherId,omitempty"`
	GradeLevel     *int    `json:"gradeLevel,omitempty"`
}

// UpdateClass applies a partial update to a class.
func (s *Service) UpdateClass(ctx context.Context, schoolID, id string, req UpdateClassRequest) (*model.Class, error) {
	class, err := s.GetClass(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	name, section := class.Name, class.Section
	if req.Name != nil {
		name = *req.Name
	}
	if req.Section != nil {
		section = *req.Section
	}
	level := class.GradeLevel
	if req.Name != nil || req.Section != nil || req.GradeLevel != nil {
		gl := req.GradeLevel
		if gl == nil && req.Name == nil {
			gl = class.GradeLevel
		}
		l, err := checkClassFields(name, section, class.AcademicYear, gl)
		if err != nil {
			return nil, err
		}
		level = l
	}
	if req.Name != nil || req.Section != nil {
		exists, err := s.repo.ExistsClass(ctx, schoolID, name, section, class.AcademicYear, id)
		if err != nil {
			return nil, fmt.Errorf("academic.UpdateClass: check existing: %w", err)
		}
		if exists {
			return nil, apperrors.WithMessage(apperrors.ErrConflict,
				"a class with this name, section, and academic year already exists")
		}
	}
	class.Name = name
	class.Section = section
	class.GradeLevel = level
	if req.ClassTeacherID != nil {
		class.ClassTeacherID = req.ClassTeacherID
	}
	if err := s.repo.UpdateClass(ctx, class); err != nil {
		return nil, fmt.Errorf("academic.UpdateClass: %w", err)
	}
	return class, nil
}

// DeleteClass removes a class by ID.
func (s *Service) DeleteClass(ctx context.Context, schoolID, id string) error {
	if _, err := s.GetClass(ctx, schoolID, id); err != nil {
		return err
	}
	// Deleting a division cascades to its attendance, exams (and their
	// marks) and homework. Refuse while any of that history, or any
	// student, is still there: one mis-click must not erase a year of records.
	use, err := s.repo.ClassUsage(ctx, id)
	if err != nil {
		return fmt.Errorf("academic.DeleteClass: %w", err)
	}
	if use.Students+use.Attendance+use.Exams+use.Homework > 0 {
		return apperrors.WithMessage(apperrors.ErrConflict, fmt.Sprintf(
			"this division still has %d students, %d attendance records, %d exams and %d homework items; move the students and keep the division for its history",
			use.Students, use.Attendance, use.Exams, use.Homework))
	}
	if err := s.repo.DeleteClass(ctx, id); err != nil {
		return fmt.Errorf("academic.DeleteClass: %w", err)
	}
	return nil
}

// -------------------------------------------------------------- subjects ---

// CreateSubjectRequest is the payload for creating a subject.
type CreateSubjectRequest struct {
	Name string `json:"name"`
	Code string `json:"code,omitempty"`
}

// CreateSubject inserts a new subject for a school.
func (s *Service) CreateSubject(ctx context.Context, schoolID string, req CreateSubjectRequest) (*model.Subject, error) {
	if util.IsStrEmpty(req.Name) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name is required")
	}
	exists, err := s.repo.ExistsSubject(ctx, schoolID, req.Name, "")
	if err != nil {
		return nil, fmt.Errorf("academic.CreateSubject: check existing: %w", err)
	}
	if exists {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "a subject with this name already exists")
	}
	subject := &model.Subject{
		ID:       uuid.NewString(),
		SchoolID: schoolID,
		Name:     req.Name,
		Code:     req.Code,
	}
	if err := s.repo.CreateSubject(ctx, subject); err != nil {
		return nil, fmt.Errorf("academic.CreateSubject: %w", err)
	}
	return subject, nil
}

// ListSubjects lists subjects for a school.
func (s *Service) ListSubjects(ctx context.Context, schoolID string, limit, offset int) ([]model.Subject, error) {
	subjects, err := s.repo.ListSubjectsBySchool(ctx, schoolID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("academic.ListSubjects: %w", err)
	}
	return subjects, nil
}

// GetSubject fetches a subject by ID, scoped to the caller's school.
func (s *Service) GetSubject(ctx context.Context, schoolID, id string) (*model.Subject, error) {
	subject, err := s.repo.GetSubjectByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("academic.GetSubject: %w", err)
	}
	if subject.SchoolID != schoolID {
		return nil, apperrors.ErrNotFound
	}
	return subject, nil
}

// UpdateSubjectRequest is the payload for updating a subject.
type UpdateSubjectRequest struct {
	Name *string `json:"name,omitempty"`
	Code *string `json:"code,omitempty"`
}

// UpdateSubject applies a partial update to a subject.
func (s *Service) UpdateSubject(ctx context.Context, schoolID, id string, req UpdateSubjectRequest) (*model.Subject, error) {
	subject, err := s.GetSubject(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if req.Name != nil {
		exists, err := s.repo.ExistsSubject(ctx, schoolID, *req.Name, id)
		if err != nil {
			return nil, fmt.Errorf("academic.UpdateSubject: check existing: %w", err)
		}
		if exists {
			return nil, apperrors.WithMessage(apperrors.ErrConflict, "a subject with this name already exists")
		}
		subject.Name = *req.Name
	}
	if req.Code != nil {
		subject.Code = *req.Code
	}
	if err := s.repo.UpdateSubject(ctx, subject); err != nil {
		return nil, fmt.Errorf("academic.UpdateSubject: %w", err)
	}
	return subject, nil
}

// DeleteSubject removes a subject by ID.
func (s *Service) DeleteSubject(ctx context.Context, schoolID, id string) error {
	if _, err := s.GetSubject(ctx, schoolID, id); err != nil {
		return err
	}
	if err := s.repo.DeleteSubject(ctx, id); err != nil {
		return fmt.Errorf("academic.DeleteSubject: %w", err)
	}
	return nil
}

// --------------------------------------------------------- class-subjects ---

// AssignSubjectRequest is the payload for assigning a subject to a class.
type AssignSubjectRequest struct {
	SubjectID string  `json:"subjectId"`
	TeacherID *string `json:"teacherId,omitempty"`
}

// AssignSubjectToClass links a subject (and optional teacher) to a class.
func (s *Service) AssignSubjectToClass(ctx context.Context, classID string, req AssignSubjectRequest) (*model.ClassSubject, error) {
	if util.IsStrEmpty(req.SubjectID) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "subjectId is required")
	}
	exists, err := s.repo.ExistsAssignment(ctx, classID, req.SubjectID)
	if err != nil {
		return nil, fmt.Errorf("academic.AssignSubjectToClass: check existing: %w", err)
	}
	if exists {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this subject is already assigned to this class")
	}
	if err := s.repo.RequireExpert(ctx, req.TeacherID, req.SubjectID); err != nil {
		return nil, err
	}
	cs := &model.ClassSubject{
		ID:        uuid.NewString(),
		ClassID:   classID,
		SubjectID: req.SubjectID,
		TeacherID: req.TeacherID,
	}
	if err := s.repo.AssignSubjectToClass(ctx, cs); err != nil {
		return nil, fmt.Errorf("academic.AssignSubjectToClass: %w", err)
	}
	return cs, nil
}

// ListSubjectsForClass lists subject assignments for a class.
func (s *Service) ListSubjectsForClass(ctx context.Context, classID string) ([]repository.ClassSubjectNamed, error) {
	rows, err := s.repo.ListSubjectsForClass(ctx, classID)
	if err != nil {
		return nil, fmt.Errorf("academic.ListSubjectsForClass: %w", err)
	}
	return rows, nil
}

// RemoveSubjectFromClass unlinks a subject from a class.
func (s *Service) RemoveSubjectFromClass(ctx context.Context, id string) error {
	if err := s.repo.RemoveSubjectFromClass(ctx, id); err != nil {
		return fmt.Errorf("academic.RemoveSubjectFromClass: %w", err)
	}
	return nil
}

// GradeLevelOf derives a standard's sort position from its name: "1".."12"
// map to themselves, Nursery/LKG/UKG to -3/-2/-1. Anything else has none.
func GradeLevelOf(name string) *int {
	n := strings.ToUpper(strings.TrimSpace(name))
	n = strings.TrimPrefix(strings.TrimPrefix(n, "CLASS "), "STD ")
	var v int
	switch n {
	case "NURSERY", "PRE-NURSERY", "PREP":
		v = -3
	case "LKG":
		v = -2
	case "UKG":
		v = -1
	default:
		i, err := strconv.Atoi(n)
		if err != nil || i < 1 || i > 12 {
			return nil
		}
		v = i
	}
	return &v
}

// checkClassFields validates a division's fields against the schema and
// returns its grade level (the one given, else derived from the name).
func checkClassFields(name, section, academicYear string, level *int) (*int, error) {
	if err := util.CheckLengths(
		util.Field{Name: "name", Value: name, Max: 50},
		util.Field{Name: "section", Value: section, Max: 20},
		util.Field{Name: "academicYear", Value: academicYear, Max: 20},
	); err != nil {
		return nil, err
	}
	if level == nil {
		return GradeLevelOf(name), nil
	}
	if *level < -5 || *level > 20 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "gradeLevel must be between -5 and 20")
	}
	return level, nil
}

// MaxDivisions is the most divisions one standard may have.
const MaxDivisions = 30

// DivisionSpec is one division in a CreateDivisionsRequest.
type DivisionSpec struct {
	Section        string  `json:"section"`
	ClassTeacherID *string `json:"classTeacherId,omitempty"`
}

// CreateDivisionsRequest creates several divisions of one standard at once,
// e.g. name "6" with sections A..J.
type CreateDivisionsRequest struct {
	Name         string         `json:"name"`
	AcademicYear string         `json:"academicYear"`
	GradeLevel   *int           `json:"gradeLevel,omitempty"`
	Divisions    []DivisionSpec `json:"divisions"`
}

// CreateDivisions creates every division of a standard in one transaction.
// Duplicate sections (in the request or already in the school) fail the
// whole request, so a school never ends up with half a standard.
func (s *Service) CreateDivisions(ctx context.Context, schoolID string, req CreateDivisionsRequest) ([]model.Class, error) {
	if util.IsStrEmpty(req.Name) || util.IsStrEmpty(req.AcademicYear) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name and academicYear are required")
	}
	if len(req.Divisions) == 0 || len(req.Divisions) > MaxDivisions {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
			fmt.Sprintf("divisions must list between 1 and %d sections", MaxDivisions))
	}
	seen := map[string]bool{}
	classes := make([]model.Class, 0, len(req.Divisions))
	for _, d := range req.Divisions {
		section := strings.TrimSpace(d.Section)
		if section == "" {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "every division needs a section")
		}
		key := strings.ToLower(section)
		if seen[key] {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "section "+section+" is listed twice")
		}
		seen[key] = true
		level, err := checkClassFields(req.Name, section, req.AcademicYear, req.GradeLevel)
		if err != nil {
			return nil, err
		}
		exists, err := s.repo.ExistsClass(ctx, schoolID, req.Name, section, req.AcademicYear, "")
		if err != nil {
			return nil, fmt.Errorf("academic.CreateDivisions: check existing: %w", err)
		}
		if exists {
			return nil, apperrors.WithMessage(apperrors.ErrConflict,
				"division "+req.Name+"-"+section+" already exists for "+req.AcademicYear)
		}
		classes = append(classes, model.Class{
			ID: uuid.NewString(), SchoolID: schoolID, Name: req.Name, Section: section,
			AcademicYear: req.AcademicYear, ClassTeacherID: d.ClassTeacherID, GradeLevel: level,
		})
	}
	if err := s.repo.CreateClasses(ctx, classes); err != nil {
		return nil, fmt.Errorf("academic.CreateDivisions: %w", err)
	}
	return classes, nil
}

// Grade is one standard with the divisions of it the caller may see.
type Grade struct {
	Name         string        `json:"name"`
	GradeLevel   *int          `json:"gradeLevel,omitempty"`
	AcademicYear string        `json:"academicYear"`
	Divisions    []model.Class `json:"divisions"`
}

// ListGrades groups the visible divisions under their standard, in
// standard order.
func (s *Service) ListGrades(ctx context.Context, schoolID, academicYear string, scope repository.DivisionScope) ([]Grade, error) {
	classes, err := s.repo.ListClassesForYear(ctx, schoolID, academicYear, scope)
	if err != nil {
		return nil, fmt.Errorf("academic.ListGrades: %w", err)
	}
	grades := []Grade{}
	index := map[string]int{}
	for _, c := range classes {
		key := c.AcademicYear + "\x00" + strings.ToLower(c.Name)
		i, ok := index[key]
		if !ok {
			i = len(grades)
			index[key] = i
			grades = append(grades, Grade{Name: c.Name, GradeLevel: c.GradeLevel, AcademicYear: c.AcademicYear})
		}
		grades[i].Divisions = append(grades[i].Divisions, c)
	}
	return grades, nil
}
