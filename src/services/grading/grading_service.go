// Package grading implements configurable grading bands per school.
package grading

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// CreateBandRequest is the payload for POST grading bands.
type CreateBandRequest struct {
	MinPercentage float64 `json:"minPercentage"`
	MaxPercentage float64 `json:"maxPercentage"`
	Grade         string  `json:"grade"`
	SortOrder     int     `json:"sortOrder"`
}

// UpdateBandRequest is the payload for PUT grading bands.
type UpdateBandRequest struct {
	MinPercentage *float64 `json:"minPercentage,omitempty"`
	MaxPercentage *float64 `json:"maxPercentage,omitempty"`
	Grade         *string  `json:"grade,omitempty"`
	SortOrder     *int     `json:"sortOrder,omitempty"`
}

// Service implements grading band CRUD and grade lookup.
type Service struct {
	repo *repository.PilotRepository
}

// NewService creates a grading Service.
func NewService(repo *repository.PilotRepository) *Service {
	return &Service{repo: repo}
}

// CreateBand inserts a new grading band for a school.
func (s *Service) CreateBand(ctx context.Context, schoolID string, req CreateBandRequest) (*model.GradingBand, error) {
	if err := checkGrade(req.Grade); err != nil {
		return nil, err
	}
	if req.MinPercentage < 0 || req.MaxPercentage > 100 || req.MinPercentage > req.MaxPercentage {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "invalid percentage range")
	}
	band := &model.GradingBand{
		ID:            uuid.NewString(),
		SchoolID:      schoolID,
		MinPercentage: req.MinPercentage,
		MaxPercentage: req.MaxPercentage,
		Grade:         req.Grade,
		SortOrder:     req.SortOrder,
	}
	if err := s.repo.CreateGradingBand(ctx, band); err != nil {
		return nil, fmt.Errorf("grading.CreateBand: %w", err)
	}
	return band, nil
}

// ListBands returns all grading bands for a school.
func (s *Service) ListBands(ctx context.Context, schoolID string) ([]model.GradingBand, error) {
	bands, err := s.repo.ListGradingBands(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("grading.ListBands: %w", err)
	}
	return bands, nil
}

// UpdateBand applies a partial update to a grading band.
func (s *Service) UpdateBand(ctx context.Context, schoolID, id string, req UpdateBandRequest) (*model.GradingBand, error) {
	band, err := s.repo.GetGradingBand(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("grading.UpdateBand: %w", err)
	}
	if band.SchoolID != schoolID {
		return nil, apperrors.ErrNotFound
	}
	if req.MinPercentage != nil {
		band.MinPercentage = *req.MinPercentage
	}
	if req.MaxPercentage != nil {
		band.MaxPercentage = *req.MaxPercentage
	}
	if req.Grade != nil {
		if err := checkGrade(*req.Grade); err != nil {
			return nil, err
		}
		band.Grade = *req.Grade
	}
	if req.SortOrder != nil {
		band.SortOrder = *req.SortOrder
	}
	if err := s.repo.UpdateGradingBand(ctx, band); err != nil {
		return nil, fmt.Errorf("grading.UpdateBand: %w", err)
	}
	return band, nil
}

// DeleteBand removes a grading band.
func (s *Service) DeleteBand(ctx context.Context, schoolID, id string) error {
	band, err := s.repo.GetGradingBand(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.ErrNotFound
		}
		return fmt.Errorf("grading.DeleteBand: %w", err)
	}
	if band.SchoolID != schoolID {
		return apperrors.ErrNotFound
	}
	if err := s.repo.DeleteGradingBand(ctx, id); err != nil {
		return fmt.Errorf("grading.DeleteBand: %w", err)
	}
	return nil
}

// GradeFor returns the grade letter for a percentage using school bands,
// or empty string if no band matches.
func (s *Service) GradeFor(ctx context.Context, schoolID string, pct float64) (string, error) {
	bands, err := s.repo.ListGradingBands(ctx, schoolID)
	if err != nil {
		return "", fmt.Errorf("grading.GradeFor: %w", err)
	}
	for _, b := range bands {
		if pct >= b.MinPercentage && pct <= b.MaxPercentage {
			return b.Grade, nil
		}
	}
	return "", nil
}

// checkGrade: a band's grade is copied onto every exam result, which keeps
// at most 5 characters ("A1", "B+"). A longer grade would save here and
// then fail every mark entered under it.
func checkGrade(g string) error {
	switch n := utf8.RuneCountInString(g); {
	case strings.TrimSpace(g) == "":
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "grade is required")
	case n > 5:
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "grade must be at most 5 characters (for example A1 or B+)")
	}
	return nil
}
