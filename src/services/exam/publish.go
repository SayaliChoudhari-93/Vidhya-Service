package exam

import (
	"context"
	"fmt"
	"time"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
)

// editableExam loads an exam whose marks may still change: once results are
// published they are frozen until a principal unpublishes them.
func (s *Service) editableExam(ctx context.Context, schoolID, id string) (*model.Exam, error) {
	e, err := s.GetExam(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if e.PublishedAt != nil {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "results of this exam are published; unpublish it to make changes")
	}
	return e, nil
}

// Publish releases an exam's results to students and parents and freezes
// them.
func (s *Service) Publish(ctx context.Context, schoolID, id, actorID string) (*model.Exam, error) {
	e, err := s.editableExam(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	e.PublishedAt, e.PublishedBy, e.UpdatedAt = &now, &actorID, now
	if err := s.repo.SetPublished(ctx, e.ID, e.PublishedAt, e.PublishedBy); err != nil {
		return nil, fmt.Errorf("exam.Publish: %w", err)
	}
	return e, nil
}

// Unpublish hides an exam's results again so they can be corrected.
func (s *Service) Unpublish(ctx context.Context, schoolID, id string) (*model.Exam, error) {
	e, err := s.GetExam(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if e.PublishedAt == nil {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the exam is not published")
	}
	e.PublishedAt, e.PublishedBy, e.UpdatedAt = nil, nil, time.Now()
	if err := s.repo.SetPublished(ctx, e.ID, nil, nil); err != nil {
		return nil, fmt.Errorf("exam.Unpublish: %w", err)
	}
	return e, nil
}
