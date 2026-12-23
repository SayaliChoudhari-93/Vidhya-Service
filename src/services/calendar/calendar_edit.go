package calendar

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
)

// UpdateTermRequest changes a term. Omitted fields keep their value.
type UpdateTermRequest struct {
	Name      *string `json:"name,omitempty"`
	StartDate *string `json:"startDate,omitempty"` // YYYY-MM-DD
	EndDate   *string `json:"endDate,omitempty"`
}

// UpdateHolidayRequest changes a holiday. Omitted fields keep their value.
type UpdateHolidayRequest struct {
	Name           *string `json:"name,omitempty"`
	Date           *string `json:"date,omitempty"` // YYYY-MM-DD
	AcademicYearID *string `json:"academicYearId,omitempty"`
}

func parseDay(field, v string) (time.Time, error) {
	d, err := time.Parse("2006-01-02", v)
	if err != nil {
		return time.Time{}, apperrors.WithMessage(apperrors.ErrInvalidPayload, field+" must be YYYY-MM-DD")
	}
	return d, nil
}

func notFound(err error, what string) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperrors.WithMessage(apperrors.ErrNotFound, what+" not found")
	}
	return err
}

// termInSchool loads a term, proving its academic year belongs to schoolID.
func (s *Service) termInSchool(ctx context.Context, schoolID, yearID, termID string) (*model.Term, error) {
	year, err := s.repo.GetAcademicYear(ctx, yearID)
	if err != nil {
		return nil, notFound(err, "academic year")
	}
	if year.SchoolID != schoolID {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "academic year not found")
	}
	term, err := s.repo.GetTermInYear(ctx, termID, yearID)
	if err != nil {
		return nil, notFound(err, "term")
	}
	return term, nil
}

// UpdateTerm changes a term's name or dates.
func (s *Service) UpdateTerm(ctx context.Context, schoolID, yearID, termID string, req UpdateTermRequest) (*model.Term, error) {
	term, err := s.termInSchool(ctx, schoolID, yearID, termID)
	if err != nil {
		return nil, err
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name must not be empty")
		}
		dup, err := s.repo.ExistsTermName(ctx, yearID, name, term.ID)
		if err != nil {
			return nil, fmt.Errorf("calendar.UpdateTerm: %w", err)
		}
		if dup {
			return nil, apperrors.WithMessage(apperrors.ErrConflict, "a term with this name already exists in the academic year")
		}
		term.Name = name
	}
	if req.StartDate != nil {
		if term.StartDate, err = parseDay("startDate", *req.StartDate); err != nil {
			return nil, err
		}
	}
	if req.EndDate != nil {
		if term.EndDate, err = parseDay("endDate", *req.EndDate); err != nil {
			return nil, err
		}
	}
	if term.EndDate.Before(term.StartDate) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "endDate must not be before startDate")
	}
	if err := s.repo.SaveTerm(ctx, term); err != nil {
		return nil, fmt.Errorf("calendar.UpdateTerm: %w", err)
	}
	return term, nil
}

// DeleteTerm deletes a term.
func (s *Service) DeleteTerm(ctx context.Context, schoolID, yearID, termID string) error {
	term, err := s.termInSchool(ctx, schoolID, yearID, termID)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteTerm(ctx, term.ID); err != nil {
		return fmt.Errorf("calendar.DeleteTerm: %w", err)
	}
	return nil
}

// UpdateHoliday changes a holiday. The caller must already have proved that
// a new academicYearId belongs to the school.
func (s *Service) UpdateHoliday(ctx context.Context, schoolID, id string, req UpdateHolidayRequest) (*model.Holiday, error) {
	var h model.Holiday
	if err := s.repo.GetInSchool(ctx, &h, id, schoolID); err != nil {
		return nil, notFound(err, "holiday")
	}
	before := h
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name must not be empty")
		}
		h.Name = name
	}
	if req.Date != nil {
		d, err := parseDay("date", *req.Date)
		if err != nil {
			return nil, err
		}
		dup, err := s.repo.ExistsHolidayOn(ctx, schoolID, d, h.ID)
		if err != nil {
			return nil, fmt.Errorf("calendar.UpdateHoliday: %w", err)
		}
		if dup {
			return nil, apperrors.WithMessage(apperrors.ErrConflict, "there is already a holiday on this date")
		}
		h.Date = d
	}
	if req.AcademicYearID != nil {
		h.AcademicYearID = req.AcademicYearID
		if *req.AcademicYearID == "" {
			h.AcademicYearID = nil
		}
	}
	if err := s.repo.SaveRow(ctx, &h); err != nil {
		return nil, fmt.Errorf("calendar.UpdateHoliday: %w", err)
	}
	s.noticeChanged(ctx, before, h)
	return &h, nil
}

// DeleteHoliday deletes a holiday.
func (s *Service) DeleteHoliday(ctx context.Context, schoolID, id string) error {
	var h model.Holiday
	found := s.repo.GetInSchool(ctx, &h, id, schoolID) == nil
	ok, err := s.repo.DeleteInSchool(ctx, &model.Holiday{}, id, schoolID)
	if err != nil {
		return fmt.Errorf("calendar.DeleteHoliday: %w", err)
	}
	if !ok {
		return apperrors.WithMessage(apperrors.ErrNotFound, "holiday not found")
	}
	if found {
		s.noticeCancelled(ctx, h)
	}
	return nil
}
