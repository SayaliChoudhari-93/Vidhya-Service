// Package staff implements custom roles: a school-defined name and set of
// permissions, assigned by an ADMIN or PRINCIPAL to a STAFF user for some divisions and
// a period. It is the only way a STAFF user gets access to anything.
package staff

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/util"
)

// MaxAssignmentDays caps how long one assignment may run. A longer need is
// a new assignment, so access is reviewed at least once a year.
const MaxAssignmentDays = 366

// Service manages custom roles and STAFF assignments.
type Service struct {
	repo    *repository.StaffRepository
	authSvc *auth.Service
	now     func() time.Time
}

// NewService creates a Service.
func NewService(repo *repository.StaffRepository, authSvc *auth.Service) *Service {
	return &Service{repo: repo, authSvc: authSvc, now: time.Now}
}

// RoleRequest creates or replaces a custom role.
type RoleRequest struct {
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Permissions []model.Permission `json:"permissions"`
}

// UpdateRoleRequest changes a custom role; omitted fields stay as they are.
type UpdateRoleRequest struct {
	Name        *string            `json:"name,omitempty"`
	Description *string            `json:"description,omitempty"`
	Permissions []model.Permission `json:"permissions,omitempty"`
	IsActive    *bool              `json:"isActive,omitempty"`
}

func checkPermissions(ps []model.Permission) (string, error) {
	if len(ps) == 0 {
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "permissions must list at least one permission")
	}
	set := map[model.Permission]bool{}
	for _, p := range ps {
		if !model.KnownPermission(p) {
			return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("unknown permission %q", p))
		}
		set[p] = true
	}
	keys := make([]string, 0, len(set))
	for p := range set {
		keys = append(keys, string(p))
	}
	sort.Strings(keys)
	return strings.Join(keys, ","), nil
}

func splitPerms(csv string) []model.Permission {
	out := []model.Permission{}
	for _, p := range strings.Split(csv, ",") {
		if p != "" {
			out = append(out, model.Permission(p))
		}
	}
	return out
}

// withPerms fills the role's permissions; a retired key saved before the
// catalogue changed is left out, as it grants nothing.
func withPerms(r *model.CustomRole) *model.CustomRole {
	r.Permissions = []model.Permission{}
	for _, p := range splitPerms(r.PermsCSV) {
		if model.KnownPermission(p) {
			r.Permissions = append(r.Permissions, p)
		}
	}
	return r
}

func (s *Service) checkName(ctx context.Context, schoolID, name, exceptID string) (string, error) {
	name = strings.TrimSpace(name)
	if n := len([]rune(name)); n < 2 || n > 60 {
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "name must be 2-60 characters")
	}
	if model.Role(strings.ToUpper(name)).IsValid() {
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "name must not be a built-in role")
	}
	taken, err := s.repo.RoleNameTaken(ctx, schoolID, name, exceptID)
	if err != nil {
		return "", err
	}
	if taken {
		return "", apperrors.WithMessage(apperrors.ErrConflict, "a custom role with this name already exists")
	}
	return name, nil
}

// CreateRole creates a custom role in the school.
func (s *Service) CreateRole(ctx context.Context, schoolID, createdBy string, req RoleRequest) (*model.CustomRole, error) {
	name, err := s.checkName(ctx, schoolID, req.Name, "")
	if err != nil {
		return nil, err
	}
	csv, err := checkPermissions(req.Permissions)
	if err != nil {
		return nil, err
	}
	if err := util.CheckLengths(util.Field{Name: "description", Value: req.Description, Max: 300}); err != nil {
		return nil, err
	}
	role := &model.CustomRole{
		ID: uuid.NewString(), SchoolID: schoolID, Name: name, Description: strings.TrimSpace(req.Description),
		PermsCSV: csv, IsActive: true, CreatedBy: &createdBy,
	}
	if err := s.repo.CreateRole(ctx, role); err != nil {
		return nil, err
	}
	return withPerms(role), nil
}

// GetRole returns a custom role of the school.
func (s *Service) GetRole(ctx context.Context, schoolID, id string) (*model.CustomRole, error) {
	role, err := s.repo.GetRole(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("staff.GetRole: %w", err)
	}
	return withPerms(role), nil
}

// ListRoles lists the school's custom roles.
func (s *Service) ListRoles(ctx context.Context, schoolID string) ([]model.CustomRole, error) {
	roles, err := s.repo.ListRoles(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	for i := range roles {
		withPerms(&roles[i])
	}
	return roles, nil
}

// UpdateRole changes a custom role. Changes apply at once to everyone who
// holds it; isActive=false suspends every assignment of the role.
func (s *Service) UpdateRole(ctx context.Context, schoolID, id string, req UpdateRoleRequest) (*model.CustomRole, error) {
	role, err := s.GetRole(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if req.Name != nil {
		if role.Name, err = s.checkName(ctx, schoolID, *req.Name, id); err != nil {
			return nil, err
		}
	}
	if req.Description != nil {
		if err := util.CheckLengths(util.Field{Name: "description", Value: *req.Description, Max: 300}); err != nil {
			return nil, err
		}
		role.Description = strings.TrimSpace(*req.Description)
	}
	if req.Permissions != nil {
		if role.PermsCSV, err = checkPermissions(req.Permissions); err != nil {
			return nil, err
		}
	}
	if req.IsActive != nil {
		role.IsActive = *req.IsActive
	}
	if err := s.repo.SaveRole(ctx, role); err != nil {
		return nil, err
	}
	return withPerms(role), nil
}

// CreateStaffRequest creates a STAFF user. Without a password they get an
// invitation email to set one.
type CreateStaffRequest struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
}

// CreateStaff creates a STAFF user in the school. They can reach nothing
// until an assignment is made.
func (s *Service) CreateStaff(ctx context.Context, schoolID, schoolName string, req CreateStaffRequest) (*model.User, error) {
	return s.authSvc.CreateUser(ctx, auth.CreateUserRequest{
		SchoolID: &schoolID, SchoolName: schoolName, Role: model.RoleStaff,
		FirstName: req.FirstName, LastName: req.LastName, Email: req.Email, Phone: req.Phone,
	})
}

// ListStaff lists the school's STAFF users.
func (s *Service) ListStaff(ctx context.Context, schoolID string, limit, offset int) ([]model.User, error) {
	return s.repo.StaffUsers(ctx, schoolID, limit, offset)
}

// AssignRequest assigns a custom role to a STAFF user. Exactly one of
// allDivisions and classIds is given. validFrom defaults to today;
// validUntil is required and at most MaxAssignmentDays later.
type AssignRequest struct {
	CustomRoleID string   `json:"customRoleId"`
	AllDivisions bool     `json:"allDivisions,omitempty"`
	ClassIDs     []string `json:"classIds,omitempty"`
	ValidFrom    string   `json:"validFrom,omitempty"`
	ValidUntil   string   `json:"validUntil"`
}

// day is the date in India (every school served is there), as stored:
// midnight UTC. Between midnight and 5:30 IST the UTC date is a day behind.
func day(t time.Time) time.Time { return daily.Today(t) }

// Assign gives a STAFF user a custom role. The caller has proved that the
// class ids belong to the school.
func (s *Service) Assign(ctx context.Context, schoolID, userID, createdBy string, req AssignRequest) (*model.StaffAssignment, error) {
	isStaff, err := s.repo.IsStaffOf(ctx, schoolID, userID)
	if err != nil {
		return nil, err
	}
	if !isStaff {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
			"custom roles can only be given to STAFF users; teachers get divisions through class and subject allocation")
	}
	role, err := s.GetRole(ctx, schoolID, req.CustomRoleID)
	if err != nil {
		return nil, err
	}
	if !role.IsActive {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "this custom role is switched off")
	}
	classes := map[string]bool{}
	for _, c := range req.ClassIDs {
		if c != "" {
			classes[c] = true
		}
	}
	if !req.AllDivisions && len(classes) == 0 && schoolWideOnly(role.Permissions) {
		// Teacher and staff permissions are not tied to a division.
		req.AllDivisions = true
	}
	if req.AllDivisions == (len(classes) > 0) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "give either allDivisions=true or a list of classIds")
	}
	if len(classes) > 100 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "at most 100 divisions per assignment")
	}
	today := day(s.now())
	from := today
	if req.ValidFrom != "" {
		if from, err = time.Parse("2006-01-02", req.ValidFrom); err != nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "validFrom must be YYYY-MM-DD")
		}
		if from.Before(today) {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "validFrom must not be in the past")
		}
	}
	if req.ValidUntil == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
			fmt.Sprintf("validUntil is required (at most %d days after validFrom)", MaxAssignmentDays))
	}
	until, err := time.Parse("2006-01-02", req.ValidUntil)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "validUntil must be YYYY-MM-DD")
	}
	if until.Before(from) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "validUntil must not be before validFrom")
	}
	if until.Sub(from) > MaxAssignmentDays*24*time.Hour {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
			fmt.Sprintf("an assignment may last at most %d days; renew it after review", MaxAssignmentDays))
	}
	ids := make([]string, 0, len(classes))
	for c := range classes {
		ids = append(ids, c)
	}
	sort.Strings(ids)
	as := &model.StaffAssignment{
		ID: uuid.NewString(), SchoolID: schoolID, UserID: userID, CustomRoleID: role.ID,
		AllDivisions: req.AllDivisions, ClassIDs: ids, ValidFrom: from, ValidUntil: &until, CreatedBy: &createdBy,
	}
	if err := s.repo.CreateAssignment(ctx, as); err != nil {
		return nil, err
	}
	return as, nil
}

// Assignments lists a STAFF user's assignments, revoked ones included.
func (s *Service) Assignments(ctx context.Context, schoolID, userID string) ([]model.StaffAssignment, error) {
	isStaff, err := s.repo.IsStaffOf(ctx, schoolID, userID)
	if err != nil {
		return nil, err
	}
	if !isStaff {
		return nil, apperrors.ErrNotFound
	}
	return s.repo.Assignments(ctx, schoolID, userID)
}

// Revoke ends an assignment at once.
func (s *Service) Revoke(ctx context.Context, schoolID, userID, assignmentID, by string) error {
	ok, err := s.repo.Revoke(ctx, schoolID, userID, assignmentID, by)
	if err != nil {
		return err
	}
	if !ok {
		return apperrors.ErrNotFound
	}
	return nil
}

// Grants maps each permission a STAFF user holds today to the divisions it
// covers, combining all their assignments in force. Included permissions
// (e.g. attendance.read under attendance.mark) are added.
func (s *Service) Grants(ctx context.Context, userID string) (map[model.Permission]repository.DivisionScope, error) {
	live, err := s.repo.LiveGrants(ctx, userID)
	if err != nil {
		return nil, err
	}
	today := day(s.now())
	out := map[model.Permission]repository.DivisionScope{}
	for _, g := range live {
		if !g.Assignment.ActiveOn(today) {
			continue
		}
		for _, p := range model.Expand(splitPerms(g.Permissions)) {
			sc := out[p]
			if g.Assignment.AllDivisions {
				sc.All = true
			}
			sc.ClassIDs = append(sc.ClassIDs, g.Assignment.ClassIDs...)
			out[p] = sc
		}
	}
	return out, nil
}

// schoolWideOnly reports whether every permission covers the whole school
// (teachers, staff, reports), so the assignment needs no divisions.
func schoolWideOnly(ps []model.Permission) bool {
	for _, p := range model.Expand(ps) {
		if model.ScopeOf(p) != model.ScopeSchool {
			return false
		}
	}
	return len(ps) > 0
}
