package operations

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

// UpdateHomeworkRequest changes homework. The class cannot change (delete
// and create instead). Omitted fields keep their value. The caller must
// already have proved that a new subjectId belongs to the school.
type UpdateHomeworkRequest struct {
	SubjectID   *string `json:"subjectId,omitempty"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	DueDate     *string `json:"dueDate,omitempty"` // YYYY-MM-DD
}

// UpdateAnnouncementRequest corrects an announcement. Editing does not send
// the email again. Omitted fields keep their value.
type UpdateAnnouncementRequest struct {
	Title *string `json:"title,omitempty"`
	Body  *string `json:"body,omitempty"`
}

func notFound(err error, what string) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperrors.WithMessage(apperrors.ErrNotFound, what+" not found")
	}
	return err
}

// GetHomework loads one homework item of the school (404 otherwise).
func (s *Service) GetHomework(ctx context.Context, schoolID, id string) (*model.Homework, error) {
	var hw model.Homework
	if err := s.repo.GetInSchool(ctx, &hw, id, schoolID); err != nil {
		return nil, notFound(err, "homework")
	}
	return &hw, nil
}

// UpdateHomework changes homework of the school.
func (s *Service) UpdateHomework(ctx context.Context, schoolID, id string, req UpdateHomeworkRequest) (*model.Homework, error) {
	hw, err := s.GetHomework(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "title must not be empty")
		}
		hw.Title = title
	}
	if req.Description != nil {
		hw.Description = *req.Description
	}
	if req.SubjectID != nil {
		if *req.SubjectID == "" {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "subjectId must not be empty")
		}
		hw.SubjectID = *req.SubjectID
	}
	if req.DueDate != nil {
		due, err := time.Parse("2006-01-02", *req.DueDate)
		if err != nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "dueDate must be YYYY-MM-DD")
		}
		hw.DueDate = due
	}
	if err := s.repo.SaveRow(ctx, hw); err != nil {
		return nil, fmt.Errorf("operations.UpdateHomework: %w", err)
	}
	return hw, nil
}

// DeleteHomework deletes homework of the school.
func (s *Service) DeleteHomework(ctx context.Context, schoolID, id string) error {
	ok, err := s.repo.DeleteInSchool(ctx, &model.Homework{}, id, schoolID)
	if err != nil {
		return fmt.Errorf("operations.DeleteHomework: %w", err)
	}
	if !ok {
		return apperrors.WithMessage(apperrors.ErrNotFound, "homework not found")
	}
	return nil
}

// UpdateAnnouncement corrects the title or body of an announcement.
func (s *Service) UpdateAnnouncement(ctx context.Context, schoolID, id string, req UpdateAnnouncementRequest) (*model.Announcement, error) {
	var ann model.Announcement
	if err := s.repo.GetInSchool(ctx, &ann, id, schoolID); err != nil {
		return nil, notFound(err, "announcement")
	}
	if req.Title != nil {
		ann.Title = strings.TrimSpace(*req.Title)
	}
	if req.Body != nil {
		ann.Body = *req.Body
	}
	if ann.Title == "" || strings.TrimSpace(ann.Body) == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "title and body must not be empty")
	}
	if len(ann.Title) > 200 || len(ann.Body) > 10000 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "title max 200 and body max 10000 characters")
	}
	if err := s.repo.SaveRow(ctx, &ann); err != nil {
		return nil, fmt.Errorf("operations.UpdateAnnouncement: %w", err)
	}
	return &ann, nil
}

// DeleteAnnouncement deletes an announcement of the school.
func (s *Service) DeleteAnnouncement(ctx context.Context, schoolID, id string) error {
	ok, err := s.repo.DeleteInSchool(ctx, &model.Announcement{}, id, schoolID)
	if err != nil {
		return fmt.Errorf("operations.DeleteAnnouncement: %w", err)
	}
	if !ok {
		return apperrors.WithMessage(apperrors.ErrNotFound, "announcement not found")
	}
	return nil
}
