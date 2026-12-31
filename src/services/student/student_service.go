// Package student implements full CRUD for student records: creating a
// student (which also provisions their login), updating enrollment details,
// and listing/searching students within a school or class.
package student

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
	"vidhya-service/src/services/auth"
	"vidhya-service/src/util"
)

// CreateRequest is the payload for POST /students - creates the login and
// the student enrollment row in one call. firstName, lastName, email,
// phone, password, and admissionNumber are all required: phone is needed
// (together with name) to detect accidental duplicate onboarding.
type CreateRequest struct {
	FirstName       string  `json:"firstName"`
	LastName        string  `json:"lastName"`
	Email           string  `json:"email"`
	Phone           string  `json:"phone"`
	Password        string  `json:"password"`
	AdmissionNumber string  `json:"admissionNumber"`
	RollNumber      string  `json:"rollNumber,omitempty"`
	ClassID         *string `json:"classId,omitempty"`
	ParentID        *string `json:"parentId,omitempty"`
	DateOfBirth     *string `json:"dateOfBirth,omitempty"` // RFC3339 date, e.g. "2012-05-01"
	// DOBProof: the document that proved the date of birth (optional; RTE
	// s.14 forbids refusing admission for want of one).
	DOBProof   string `json:"dobProof,omitempty"`
	Gender     string `json:"gender,omitempty"`
	Address    string `json:"address,omitempty"`
	BloodGroup string `json:"bloodGroup,omitempty"`
}

// UpdateRequest is the payload for PUT /students/{id} - partial update of
// enrollment fields (login/email changes are out of scope for phase 1).
type UpdateRequest struct {
	RollNumber *string `json:"rollNumber,omitempty"`
	ClassID    *string `json:"classId,omitempty"`
	ParentID   *string `json:"parentId,omitempty"`
	Gender     *string `json:"gender,omitempty"`
	Address    *string `json:"address,omitempty"`
	BloodGroup *string `json:"bloodGroup,omitempty"`
	// DateOfBirth corrects the date of birth (YYYY-MM-DD); "" clears it.
	DateOfBirth *string `json:"dateOfBirth,omitempty"`
	DOBProof    *string `json:"dobProof,omitempty"`
	FirstName   *string `json:"firstName,omitempty"`
	LastName    *string `json:"lastName,omitempty"`
	Phone       *string `json:"phone,omitempty"`
}

// Service implements student CRUD.
type Service struct {
	studentRepo *repository.StudentRepository
	userRepo    *repository.UserRepository
	authSvc     *auth.Service
}

// NewService creates a student Service.
func NewService(studentRepo *repository.StudentRepository, userRepo *repository.UserRepository, authSvc *auth.Service) *Service {
	return &Service{studentRepo: studentRepo, userRepo: userRepo, authSvc: authSvc}
}

// Create provisions a student's login and enrollment record. All
// pre-checks (required fields, duplicate detection) run before the login is
// created, so a rejected request never leaves behind an orphaned user row.
func (s *Service) Create(ctx context.Context, schoolID string, req CreateRequest) (*model.StudentWithUser, error) {
	if strings.TrimSpace(req.AdmissionNumber) == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "admissionNumber is required")
	}
	if err := normalizeCreate(&req); err != nil {
		return nil, err
	}
	if err := util.CheckLengths(
		util.Field{Name: "admissionNumber", Value: req.AdmissionNumber, Max: 50},
		util.Field{Name: "rollNumber", Value: req.RollNumber, Max: 20},
		util.Field{Name: "gender", Value: req.Gender, Max: 20},
		util.Field{Name: "address", Value: req.Address, Max: 500},
		util.Field{Name: "bloodGroup", Value: req.BloodGroup, Max: 10},
	); err != nil {
		return nil, err
	}

	dob, err := parseDateOfBirth(req.DateOfBirth)
	if err != nil {
		return nil, err
	}
	proof, err := parseDOBProof(req.DOBProof)
	if err != nil {
		return nil, err
	}

	admissionExists, err := s.studentRepo.ExistsByAdmissionNumber(ctx, schoolID, req.AdmissionNumber)
	if err != nil {
		return nil, fmt.Errorf("student.Create: check admission number: %w", err)
	}
	if admissionExists {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "a student with this admission number already exists")
	}

	if req.ClassID != nil && *req.ClassID != "" {
		ok, err := s.studentRepo.ClassInSchool(ctx, *req.ClassID, schoolID)
		if err != nil {
			return nil, fmt.Errorf("student.Create: check class: %w", err)
		}
		if !ok {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "classId does not belong to this school")
		}
	}

	if req.ClassID != nil && req.RollNumber != "" {
		rollExists, err := s.studentRepo.ExistsByClassRollNumber(ctx, *req.ClassID, req.RollNumber, "")
		if err != nil {
			return nil, fmt.Errorf("student.Create: check roll number: %w", err)
		}
		if rollExists {
			return nil, apperrors.WithMessage(apperrors.ErrConflict,
				"another student in this class already has this roll number")
		}
	}

	user, err := s.authSvc.CreateUser(ctx, auth.CreateUserRequest{
		SchoolID:  &schoolID,
		Role:      model.RoleStudent,
		FirstName: req.FirstName,
		LastName:  req.LastName,
		Email:     req.Email,
		Phone:     req.Phone,
		Password:  req.Password,
	})
	if err != nil {
		return nil, err
	}

	studentRow := &model.Student{
		UserID:          user.ID,
		SchoolID:        schoolID,
		AdmissionNumber: req.AdmissionNumber,
		RollNumber:      req.RollNumber,
		ClassID:         req.ClassID,
		ParentID:        req.ParentID,
		DateOfBirth:     dob,
		DOBProof:        proof,
		Gender:          req.Gender,
		Address:         req.Address,
		BloodGroup:      req.BloodGroup,
	}
	if err := s.studentRepo.Create(ctx, studentRow); err != nil {
		return nil, fmt.Errorf("student.Create: %w", err)
	}

	return s.Get(ctx, user.ID)
}

// Get fetches a student's enrollment + profile by user ID.
func (s *Service) Get(ctx context.Context, userID string) (*model.StudentWithUser, error) {
	student, err := s.studentRepo.GetByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, "student not found")
		}
		return nil, fmt.Errorf("student.Get: %w", err)
	}
	return student, nil
}

// List lists students in a school, optionally filtered by class.
func (s *Service) List(ctx context.Context, schoolID string, classID *string, scope repository.DivisionScope, limit, offset int) ([]model.StudentWithUser, error) {
	students, err := s.studentRepo.ListBySchool(ctx, schoolID, classID, scope, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("student.List: %w", err)
	}
	return students, nil
}

// Update applies a partial update across the student and user rows.
func (s *Service) Update(ctx context.Context, userID string, req UpdateRequest) (*model.StudentWithUser, error) {
	if err := validateUpdate(req); err != nil {
		return nil, err
	}
	if err := normalizeUpdate(&req); err != nil {
		return nil, err
	}
	existing, err := s.Get(ctx, userID)
	if err != nil {
		return nil, err
	}

	studentRow := existing.Student
	if req.RollNumber != nil {
		studentRow.RollNumber = *req.RollNumber
	}
	if req.ClassID != nil {
		level, year, ok, err := s.studentRepo.ClassLevel(ctx, *req.ClassID, existing.Student.SchoolID)
		if err != nil {
			return nil, fmt.Errorf("student.Update: check class: %w", err)
		}
		if !ok {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "classId does not belong to this school")
		}
		// A student already in a division changes only to another division
		// of the same standard and year here; another standard is a
		// promotion (POST .../promotions), which keeps the history.
		if cur := studentRow.ClassID; cur != nil && *cur != *req.ClassID {
			curLevel, curYear, curOK, err := s.studentRepo.ClassLevel(ctx, *cur, existing.Student.SchoolID)
			if err != nil {
				return nil, fmt.Errorf("student.Update: check class: %w", err)
			}
			if curOK && (curLevel == nil || level == nil || *curLevel != *level || curYear != year) {
				return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
					"a student changes only to another division of the same standard and year; use promotion to change the standard")
			}
		}
		studentRow.ClassID = req.ClassID
	}
	if (req.RollNumber != nil || req.ClassID != nil) && studentRow.ClassID != nil && studentRow.RollNumber != "" {
		rollExists, err := s.studentRepo.ExistsByClassRollNumber(ctx, *studentRow.ClassID, studentRow.RollNumber, userID)
		if err != nil {
			return nil, fmt.Errorf("student.Update: check roll number: %w", err)
		}
		if rollExists {
			return nil, apperrors.WithMessage(apperrors.ErrConflict,
				"another student in this class already has this roll number")
		}
	}
	if req.ParentID != nil {
		studentRow.ParentID = req.ParentID
	}
	if req.Gender != nil {
		studentRow.Gender = *req.Gender
	}
	if req.Address != nil {
		studentRow.Address = *req.Address
	}
	if req.BloodGroup != nil {
		studentRow.BloodGroup = *req.BloodGroup
	}
	if req.DateOfBirth != nil {
		dob, err := parseDateOfBirth(req.DateOfBirth)
		if err != nil {
			return nil, err
		}
		studentRow.DateOfBirth = dob
	}
	if req.DOBProof != nil {
		proof, err := parseDOBProof(*req.DOBProof)
		if err != nil {
			return nil, err
		}
		studentRow.DOBProof = proof
	}
	if err := s.studentRepo.Update(ctx, &studentRow); err != nil {
		return nil, fmt.Errorf("student.Update: %w", err)
	}

	if req.FirstName != nil || req.LastName != nil || req.Phone != nil {
		user, err := s.userRepo.GetByID(ctx, userID)
		if err != nil {
			return nil, fmt.Errorf("student.Update: reload user: %w", err)
		}
		if req.FirstName != nil {
			user.FirstName = *req.FirstName
		}
		if req.LastName != nil {
			user.LastName = *req.LastName
		}
		if req.Phone != nil {
			user.Phone = *req.Phone
		}
		if err := s.userRepo.Update(ctx, user); err != nil {
			return nil, fmt.Errorf("student.Update: %w", err)
		}
	}

	return s.Get(ctx, userID)
}

// Delete deactivates a student (soft-delete: login disabled, records kept
// for attendance/exam history integrity).
func (s *Service) Delete(ctx context.Context, userID string) error {
	if _, err := s.Get(ctx, userID); err != nil {
		return err
	}
	if err := s.userRepo.Delete(ctx, userID); err != nil {
		return fmt.Errorf("student.Delete: %w", err)
	}
	return nil
}

// NewStudentID is exposed for callers (e.g. seed data) that need to
// pre-generate a student's user ID before other writes.
func NewStudentID() string {
	return uuid.NewString()
}

// normalizeCreate puts a new student's fields in their stored form and
// refuses badly formed ones (util/formats.go).
func normalizeCreate(req *CreateRequest) error {
	bad := func(err error) error { return apperrors.WithMessage(apperrors.ErrInvalidPayload, err.Error()) }
	var err error
	if req.AdmissionNumber, err = util.NormalizeAdmissionNumber(req.AdmissionNumber); err != nil {
		return bad(err)
	}
	if req.RollNumber, err = util.NormalizeRollNumber(req.RollNumber); err != nil {
		return bad(err)
	}
	if req.Gender, err = util.NormalizeChoice("gender", req.Gender, util.Genders); err != nil {
		return bad(err)
	}
	if req.BloodGroup, err = util.NormalizeChoice("bloodGroup", req.BloodGroup, util.BloodGroups); err != nil {
		return bad(err)
	}
	if err := util.CheckPersonName("firstName", req.FirstName); err != nil {
		return bad(err)
	}
	if err := util.CheckPersonName("lastName", req.LastName); err != nil {
		return bad(err)
	}
	return nil
}

// normalizeUpdate does the same for the fields an update sends.
func normalizeUpdate(req *UpdateRequest) error {
	bad := func(err error) error { return apperrors.WithMessage(apperrors.ErrInvalidPayload, err.Error()) }
	fix := func(p *string, f func(string) (string, error)) error {
		if p == nil {
			return nil
		}
		v, err := f(*p)
		if err != nil {
			return bad(err)
		}
		*p = v
		return nil
	}
	if err := fix(req.RollNumber, util.NormalizeRollNumber); err != nil {
		return err
	}
	if err := fix(req.Gender, func(v string) (string, error) { return util.NormalizeChoice("gender", v, util.Genders) }); err != nil {
		return err
	}
	if err := fix(req.BloodGroup, func(v string) (string, error) { return util.NormalizeChoice("bloodGroup", v, util.BloodGroups) }); err != nil {
		return err
	}
	for _, n := range []struct {
		f string
		v *string
	}{{"firstName", req.FirstName}, {"lastName", req.LastName}} {
		if n.v != nil {
			if err := util.CheckPersonName(n.f, *n.v); err != nil {
				return bad(err)
			}
		}
	}
	return nil
}

func validateUpdate(req UpdateRequest) error {
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	if req.FirstName != nil && strings.TrimSpace(*req.FirstName) == "" {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "firstName must not be empty")
	}
	if req.Phone != nil && !util.IsValidPhone(*req.Phone) {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "phone is not a valid phone number")
	}
	return util.CheckLengths(
		util.Field{Name: "firstName", Value: str(req.FirstName), Max: 150},
		util.Field{Name: "lastName", Value: str(req.LastName), Max: 150},
		util.Field{Name: "rollNumber", Value: str(req.RollNumber), Max: 20},
		util.Field{Name: "gender", Value: str(req.Gender), Max: 20},
		util.Field{Name: "address", Value: str(req.Address), Max: 500},
		util.Field{Name: "bloodGroup", Value: str(req.BloodGroup), Max: 10},
	)
}

// parseDateOfBirth reads an optional YYYY-MM-DD date of birth; nil or ""
// means none. It must be in the past and after 1900.
func parseDateOfBirth(v *string) (*time.Time, error) {
	if v == nil || *v == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", *v)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "dateOfBirth must be in YYYY-MM-DD format")
	}
	if parsed.After(time.Now()) || parsed.Year() < 1900 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "dateOfBirth must be a past date")
	}
	return &parsed, nil
}

// parseDOBProof accepts "" or one of model.DOBProofs (any case).
func parseDOBProof(v string) (string, error) {
	v = strings.ToUpper(strings.TrimSpace(v))
	if v == "" {
		return "", nil
	}
	for _, p := range model.DOBProofs {
		if p == v {
			return v, nil
		}
	}
	return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "dobProof must be one of "+strings.Join(model.DOBProofs, ", "))
}
