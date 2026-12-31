// Package calendar implements academic years, terms, and holidays.
package calendar

import (
	"context"
	"errors"
	"fmt"
	"time"
	"vidhya-service/src/services/familynotify"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// CreateYearRequest is the payload for creating an academic year.
type CreateYearRequest struct {
	Name      string `json:"name"`
	StartDate string `json:"startDate"` // YYYY-MM-DD
	EndDate   string `json:"endDate"`
	IsCurrent bool   `json:"isCurrent"`
}

// CreateTermRequest is the payload for creating a term.
type CreateTermRequest struct {
	Name      string `json:"name"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

// CreateHolidayRequest is the payload for creating a holiday.
type CreateHolidayRequest struct {
	AcademicYearID *string `json:"academicYearId,omitempty"`
	Date           string  `json:"date"`
	Name           string  `json:"name"`
}

// Service implements calendar operations.
type Service struct {
	repo    *repository.PilotRepository
	notices *familynotify.Notifier // nil: families are not told (tests)
	now     func() time.Time
}

// NewService creates a calendar Service.
func NewService(repo *repository.PilotRepository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// CreateAcademicYear inserts a new academic year.
func (s *Service) CreateAcademicYear(ctx context.Context, schoolID string, req CreateYearRequest) (*model.AcademicYear, error) {
	if req.Name == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name is required")
	}
	start, err := time.Parse("2006-01-02", req.StartDate)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "startDate must be YYYY-MM-DD")
	}
	end, err := time.Parse("2006-01-02", req.EndDate)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "endDate must be YYYY-MM-DD")
	}
	// One format for every year (2026-27), as divisions and exams name it.
	name, err := util.NormalizeAcademicYear(req.Name)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, err.Error())
	}
	req.Name = name
	if !end.After(start) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "endDate must be after startDate")
	}
	if req.IsCurrent {
		if err := s.repo.ClearCurrentYear(ctx, schoolID); err != nil {
			return nil, fmt.Errorf("calendar.CreateAcademicYear: %w", err)
		}
	}
	year := &model.AcademicYear{
		ID:        uuid.NewString(),
		SchoolID:  schoolID,
		Name:      req.Name,
		StartDate: start,
		EndDate:   end,
		IsCurrent: req.IsCurrent,
	}
	if err := s.repo.CreateAcademicYear(ctx, year); err != nil {
		return nil, fmt.Errorf("calendar.CreateAcademicYear: %w", err)
	}
	return year, nil
}

// ListAcademicYears returns all academic years for a school.
func (s *Service) ListAcademicYears(ctx context.Context, schoolID string) ([]model.AcademicYear, error) {
	years, err := s.repo.ListAcademicYears(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("calendar.ListAcademicYears: %w", err)
	}
	return years, nil
}

// CreateTerm inserts a term within an academic year.
func (s *Service) CreateTerm(ctx context.Context, schoolID, yearID string, req CreateTermRequest) (*model.Term, error) {
	year, err := s.repo.GetAcademicYear(ctx, yearID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("calendar.CreateTerm: %w", err)
	}
	if year.SchoolID != schoolID {
		return nil, apperrors.ErrNotFound
	}
	start, err := time.Parse("2006-01-02", req.StartDate)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "startDate must be YYYY-MM-DD")
	}
	end, err := time.Parse("2006-01-02", req.EndDate)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "endDate must be YYYY-MM-DD")
	}
	term := &model.Term{
		ID:             uuid.NewString(),
		AcademicYearID: yearID,
		Name:           req.Name,
		StartDate:      start,
		EndDate:        end,
	}
	if err := s.repo.CreateTerm(ctx, term); err != nil {
		return nil, fmt.Errorf("calendar.CreateTerm: %w", err)
	}
	return term, nil
}

// ListTerms returns terms for an academic year.
func (s *Service) ListTerms(ctx context.Context, schoolID, yearID string) ([]model.Term, error) {
	year, err := s.repo.GetAcademicYear(ctx, yearID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("calendar.ListTerms: %w", err)
	}
	if year.SchoolID != schoolID {
		return nil, apperrors.ErrNotFound
	}
	terms, err := s.repo.ListTerms(ctx, yearID)
	if err != nil {
		return nil, fmt.Errorf("calendar.ListTerms: %w", err)
	}
	return terms, nil
}

// CreateHoliday inserts a school holiday.
func (s *Service) CreateHoliday(ctx context.Context, schoolID string, req CreateHolidayRequest) (*model.Holiday, error) {
	if req.Name == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name is required")
	}
	d, err := time.Parse("2006-01-02", req.Date)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "date must be YYYY-MM-DD")
	}
	h := &model.Holiday{
		ID:             uuid.NewString(),
		SchoolID:       schoolID,
		AcademicYearID: req.AcademicYearID,
		Date:           d,
		Name:           req.Name,
	}
	if err := s.repo.CreateHoliday(ctx, h); err != nil {
		return nil, fmt.Errorf("calendar.CreateHoliday: %w", err)
	}
	s.noticeCreated(ctx, h)
	return h, nil
}

// ListHolidays returns holidays for a school.
func (s *Service) ListHolidays(ctx context.Context, schoolID string) ([]model.Holiday, error) {
	holidays, err := s.repo.ListHolidays(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("calendar.ListHolidays: %w", err)
	}
	return holidays, nil
}
