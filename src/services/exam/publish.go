package exam

import (
	"context"
	"fmt"
	"strings"
	"time"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
)

// The life of an exam's marks (see model.Exam.Stage):
//
//   - DRAFT: before the principal first publishes. The teacher takes as
//     long as they need and enters or corrects marks freely.
//   - CORRECTION: the 10 days after results are first published. Students
//     and parents see the marks and may ask for a re-check; the teacher may
//     still correct a mark (totalling error, re-check), but each change needs
//     a reason. The window is fixed when results are first published:
//     unpublishing and publishing again does not move it.
//   - FINAL: the window is over, or the principal pressed Finalise. No one,
//     the principal and the platform admin included, changes the marks,
//     deletes the exam or hides the results again.
//
// Every change to a mark that was already entered, and every change during
// the window, goes to the audit log with the old and new mark (MarkChange).

// MaxReasonLength caps the reason given for a correction.
const MaxReasonLength = 400

// examForMarks loads an exam whose marks may still change, with its stage.
func (s *Service) examForMarks(ctx context.Context, schoolID, id string) (*model.Exam, error) {
	e, err := s.GetExam(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	e.MarksStage = e.Stage(s.clock())
	if e.MarksStage == model.MarksFinal {
		return nil, apperrors.WithMessage(apperrors.ErrConflict,
			"the marks of this exam are final and can no longer be changed by anyone")
	}
	return e, nil
}

// notBeforeExam refuses marks (and publishing) before the exam has taken
// place: the exam date, in India, must be today or earlier.
func (s *Service) notBeforeExam(e *model.Exam, what string) error {
	today := daily.Today(s.clock())
	d := time.Date(e.ExamDate.Year(), e.ExamDate.Month(), e.ExamDate.Day(), 0, 0, 0, 0, time.UTC)
	if d.After(today) {
		return apperrors.WithMessage(apperrors.ErrConflict, fmt.Sprintf(
			"this exam is on %s and has not taken place yet: %s only from that day", e.ExamDate.Format("2 Jan 2006"), what))
	}
	return nil
}

// editableExam loads an exam whose details (name, date, maximum marks) may
// change or that may be deleted: only before results are first published.
func (s *Service) editableExam(ctx context.Context, schoolID, id string) (*model.Exam, error) {
	e, err := s.GetExam(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if e.Stage(s.clock()) != model.MarksDraft {
		return nil, apperrors.WithMessage(apperrors.ErrConflict,
			"results of this exam have been published, so the exam itself can no longer be changed or deleted")
	}
	return e, nil
}

// checkReason demands a reason during the correction window.
func checkReason(stage, reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) > MaxReasonLength {
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("reason must be at most %d characters", MaxReasonLength))
	}
	if stage == model.MarksCorrection && reason == "" {
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload,
			"results are published: give a reason for the correction (for example re-check or totalling error)")
	}
	return reason, nil
}

// Publish releases an exam's results to students and parents. The first
// time, it opens the 10-day correction window.
func (s *Service) Publish(ctx context.Context, schoolID, id, actorID string) (*model.Exam, error) {
	e, err := s.GetExam(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if e.PublishedAt != nil {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "results of this exam are already published")
	}
	if err := s.notBeforeExam(e, "results can be published"); err != nil {
		return nil, err
	}
	n, err := s.repo.CountResults(ctx, e.ID)
	if err != nil {
		return nil, fmt.Errorf("exam.Publish: %w", err)
	}
	if n == 0 {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "no marks have been entered for this exam yet; enter the marks before publishing the results")
	}
	now := s.clock()
	fields := map[string]interface{}{"published_at": now, "published_by": actorID}
	e.PublishedAt, e.PublishedBy = &now, &actorID
	if e.CorrectionUntil == nil {
		until := now.Add(model.MarksCorrectionWindow)
		e.CorrectionUntil = &until
		fields["correction_until"] = until
	}
	if err := s.repo.UpdateMarksState(ctx, e.ID, fields); err != nil {
		return nil, fmt.Errorf("exam.Publish: %w", err)
	}
	e.UpdatedAt, e.MarksStage = now, e.Stage(now)
	return e, nil
}

// Unpublish hides results again, only inside the correction window. The
// window keeps running.
func (s *Service) Unpublish(ctx context.Context, schoolID, id string) (*model.Exam, error) {
	e, err := s.GetExam(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if e.PublishedAt == nil {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the exam is not published")
	}
	now := s.clock()
	if e.Stage(now) == model.MarksFinal {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the marks of this exam are final; the results cannot be hidden again")
	}
	if err := s.repo.UpdateMarksState(ctx, e.ID, map[string]interface{}{"published_at": nil, "published_by": nil}); err != nil {
		return nil, fmt.Errorf("exam.Unpublish: %w", err)
	}
	e.PublishedAt, e.PublishedBy, e.UpdatedAt = nil, nil, now
	e.MarksStage = e.Stage(now)
	return e, nil
}

// Finalise locks the marks before the window ends. Only published results
// can be finalised.
func (s *Service) Finalise(ctx context.Context, schoolID, id, actorID string) (*model.Exam, error) {
	e, err := s.GetExam(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	now := s.clock()
	switch e.Stage(now) {
	case model.MarksDraft:
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "publish the results first; the 10-day correction window starts then")
	case model.MarksFinal:
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the marks of this exam are already final")
	}
	if e.PublishedAt == nil {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "publish the results again before finalising them")
	}
	if err := s.repo.UpdateMarksState(ctx, e.ID, map[string]interface{}{"finalized_at": now, "finalized_by": actorID}); err != nil {
		return nil, fmt.Errorf("exam.Finalise: %w", err)
	}
	e.FinalizedAt, e.FinalizedBy, e.UpdatedAt = &now, &actorID, now
	e.MarksStage = model.MarksFinal
	return e, nil
}

// MarkChange is one change to a student's mark, for the audit log. Before
// is nil for a new entry; After is nil for a deletion.
type MarkChange struct {
	SchoolID      string   `json:"-"`
	ExamID        string   `json:"examId"`
	ExamName      string   `json:"examName"`
	SubjectID     string   `json:"subjectId"`
	StudentID     string   `json:"studentId"`
	ResultID      string   `json:"resultId"`
	MaxMarks      float64  `json:"maxMarks"`
	Before        *float64 `json:"before"`
	After         *float64 `json:"after"`
	BeforeRemarks string   `json:"beforeRemarks,omitempty"`
	AfterRemarks  string   `json:"afterRemarks,omitempty"`
	Stage         string   `json:"stage"`
	Reason        string   `json:"reason,omitempty"`
}

// ChangeLog receives each mark change after it is saved.
type ChangeLog func(ctx context.Context, c MarkChange)

// OnMarksChanged sets who hears about mark changes (the audit log).
func (s *Service) OnMarksChanged(f ChangeLog) { s.changes = f }

// report passes a change on when it matters: any change to a mark that was
// already entered, any deletion, and anything during the window.
func (s *Service) report(ctx context.Context, e *model.Exam, c MarkChange) {
	if s.changes == nil {
		return
	}
	same := c.Before != nil && c.After != nil && *c.Before == *c.After && c.BeforeRemarks == c.AfterRemarks
	if same || (c.Before == nil && e.MarksStage == model.MarksDraft) {
		return
	}
	c.SchoolID, c.ExamID, c.ExamName, c.SubjectID, c.MaxMarks, c.Stage = e.SchoolID, e.ID, e.Name, e.SubjectID, e.MaxMarks, e.MarksStage
	s.changes(ctx, c)
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func f64(v float64) *float64 { return &v }

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }
