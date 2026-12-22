// Package settings holds per-school settings: modules a school has switched
// off and the thresholds behind its alerts.
package settings

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// cacheTTL bounds how long another server instance may keep serving a
// module the school has just switched off.
const cacheTTL = 30 * time.Second

// UpdateRequest changes the fields that are present and leaves the rest.
type UpdateRequest struct {
	DisabledModules      *[]string `json:"disabledModules,omitempty"`
	AttendanceMinPercent *int      `json:"attendanceMinPercent,omitempty"`
	AbsenceAlertDays     *int      `json:"absenceAlertDays,omitempty"`
	Board                *string   `json:"board,omitempty"`
	AffiliationNo        *string   `json:"affiliationNo,omitempty"`
	MinorityInstitution  *bool     `json:"minorityInstitution,omitempty"`
	// Grievance officer (DPDP Rule 14). Name and email are needed for a
	// school to publish a privacy notice; "" clears a field.
	GrievanceOfficerName  *string `json:"grievanceOfficerName,omitempty"`
	GrievanceOfficerEmail *string `json:"grievanceOfficerEmail,omitempty"`
	GrievanceOfficerPhone *string `json:"grievanceOfficerPhone,omitempty"`
	// ChildProtectionOfficerID: a principal or teacher of the school ("" clears).
	// The web layer checks the user belongs to the school.
	ChildProtectionOfficerID *string `json:"childProtectionOfficerId,omitempty"`
}

type cached struct {
	s       model.SchoolSettings
	expires time.Time
}

// Service reads and writes school settings, with a short cache for the
// module check that runs on every request.
type Service struct {
	repo  *repository.SettingsRepository
	now   func() time.Time
	mu    sync.Mutex
	cache map[string]cached
}

// NewService creates a settings Service.
func NewService(repo *repository.SettingsRepository) *Service {
	return &Service{repo: repo, now: time.Now, cache: map[string]cached{}}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Get returns the school's settings (defaults when none were saved).
func (s *Service) Get(ctx context.Context, schoolID string) (model.SchoolSettings, error) {
	s.mu.Lock()
	c, ok := s.cache[schoolID]
	s.mu.Unlock()
	if ok && s.now().Before(c.expires) {
		return c.s, nil
	}
	st, err := s.repo.Get(ctx, schoolID)
	if err != nil {
		return st, err
	}
	s.mu.Lock()
	s.cache[schoolID] = cached{s: st, expires: s.now().Add(cacheTTL)}
	s.mu.Unlock()
	return st, nil
}

// ModuleOn reports whether the school has the module switched on.
func (s *Service) ModuleOn(ctx context.Context, schoolID, module string) (bool, error) {
	st, err := s.Get(ctx, schoolID)
	if err != nil {
		return false, err
	}
	return st.ModuleOn(module), nil
}

// Update validates and saves the changed fields.
func (s *Service) Update(ctx context.Context, schoolID, actorID string, req UpdateRequest) (model.SchoolSettings, error) {
	st, err := s.repo.Get(ctx, schoolID)
	if err != nil {
		return st, err
	}
	if req.DisabledModules != nil {
		mods, err := normalizeModules(*req.DisabledModules)
		if err != nil {
			return st, err
		}
		st.DisabledModules = mods
	}
	if req.AttendanceMinPercent != nil {
		if v := *req.AttendanceMinPercent; v < 0 || v > 100 {
			return st, apperrors.WithMessage(apperrors.ErrInvalidPayload, "attendanceMinPercent must be between 0 and 100")
		}
		st.AttendanceMinPercent = *req.AttendanceMinPercent
	}
	if req.AbsenceAlertDays != nil {
		if v := *req.AbsenceAlertDays; v < 1 || v > 30 {
			return st, apperrors.WithMessage(apperrors.ErrInvalidPayload, "absenceAlertDays must be between 1 and 30")
		}
		st.AbsenceAlertDays = *req.AbsenceAlertDays
	}
	if req.Board != nil {
		v := strings.TrimSpace(*req.Board)
		if len(v) > 40 {
			return st, apperrors.WithMessage(apperrors.ErrInvalidPayload, "board must be at most 40 characters")
		}
		st.Board = v
	}
	if req.AffiliationNo != nil {
		v := strings.TrimSpace(*req.AffiliationNo)
		if len(v) > 40 {
			return st, apperrors.WithMessage(apperrors.ErrInvalidPayload, "affiliationNo must be at most 40 characters")
		}
		st.AffiliationNo = v
	}
	if req.MinorityInstitution != nil {
		st.MinorityInstitution = *req.MinorityInstitution
	}
	if err := grievanceOfficer(&st, req); err != nil {
		return st, err
	}
	if req.ChildProtectionOfficerID != nil {
		if v := strings.TrimSpace(*req.ChildProtectionOfficerID); v == "" {
			st.ChildProtectionOfficerID = nil
		} else {
			st.ChildProtectionOfficerID = &v
		}
	}
	st.UpdatedBy = &actorID
	st.UpdatedAt = s.now().UTC()
	if err := s.repo.Save(ctx, &st); err != nil {
		return st, fmt.Errorf("settings.Update: %w", err)
	}
	s.mu.Lock()
	delete(s.cache, schoolID)
	s.mu.Unlock()
	return st, nil
}

func normalizeModules(in []string) (model.StringList, error) {
	known := map[string]bool{}
	for _, m := range model.Modules {
		known[m] = true
	}
	seen := map[string]bool{}
	out := model.StringList{}
	for _, m := range in {
		m = strings.ToUpper(strings.TrimSpace(m))
		if !known[m] {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
				"unknown module "+fmt.Sprintf("%q", m)+"; known modules: "+strings.Join(model.Modules, ", "))
		}
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out, nil
}

// phonePattern accepts a phone number with an optional + and separators.
var phonePattern = regexp.MustCompile(`^\+?[0-9][0-9 -]{5,18}[0-9]$`)

func grievanceOfficer(st *model.SchoolSettings, req UpdateRequest) error {
	if req.GrievanceOfficerName != nil {
		v := strings.TrimSpace(*req.GrievanceOfficerName)
		if utf8.RuneCountInString(v) > 100 {
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, "grievanceOfficerName must be at most 100 characters")
		}
		st.GrievanceOfficerName = v
	}
	if req.GrievanceOfficerEmail != nil {
		v := strings.TrimSpace(*req.GrievanceOfficerEmail)
		if v != "" && (len(v) > 254 || !util.IsValidEmail(v)) {
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, "grievanceOfficerEmail is not a valid email address")
		}
		st.GrievanceOfficerEmail = v
	}
	if req.GrievanceOfficerPhone != nil {
		v := strings.TrimSpace(*req.GrievanceOfficerPhone)
		if v != "" && !phonePattern.MatchString(v) {
			return apperrors.WithMessage(apperrors.ErrInvalidPayload, "grievanceOfficerPhone is not a valid phone number")
		}
		st.GrievanceOfficerPhone = v
	}
	return nil
}
