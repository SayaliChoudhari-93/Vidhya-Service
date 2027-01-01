package exam

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
)

// UpdateExamRequest changes an exam. Class and subject cannot change
// (results belong to them); delete and recreate instead. Omitted fields
// keep their value.
type UpdateExamRequest struct {
	Name     *string  `json:"name,omitempty"`
	ExamType *string  `json:"examType,omitempty"`
	ExamDate *string  `json:"examDate,omitempty"` // YYYY-MM-DD
	MaxMarks *float64 `json:"maxMarks,omitempty"`
}

// UpdateResultRequest corrects one recorded result. Omitted fields keep
// their value.
type UpdateResultRequest struct {
	MarksObtained *float64 `json:"marksObtained,omitempty"`
	Remarks       *string  `json:"remarks,omitempty"`
	// Reason is required once results are published.
	Reason string `json:"reason,omitempty"`
}

// UpdateExam changes an exam. If maxMarks changes, every recorded result is
// re-graded; maxMarks cannot go below marks already recorded.
func (s *Service) UpdateExam(ctx context.Context, schoolID, id string, req UpdateExamRequest) (*model.Exam, error) {
	exam, err := s.editableExam(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "name must not be empty")
		}
		exam.Name = name
	}
	if req.ExamType != nil {
		t := model.ExamType(*req.ExamType)
		switch t {
		case model.ExamTypeUnitTest, model.ExamTypeMidTerm, model.ExamTypeFinal, model.ExamTypeQuiz:
		default:
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "examType must be one of UNIT_TEST, MID_TERM, FINAL, QUIZ")
		}
		exam.ExamType = t
	}
	if req.ExamDate != nil {
		d, err := time.Parse("2006-01-02", *req.ExamDate)
		if err != nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "examDate must be in YYYY-MM-DD format")
		}
		// An exam that already has marks cannot move into the future:
		// marks are entered only after the exam has taken place.
		if n, err := s.repo.CountResults(ctx, exam.ID); err != nil {
			return nil, fmt.Errorf("exam.UpdateExam: %w", err)
		} else if n > 0 && d.After(daily.Today(s.clock())) {
			return nil, apperrors.WithMessage(apperrors.ErrConflict,
				"marks are already entered for this exam, so it cannot be moved to a date that has not come yet")
		}
		exam.ExamDate = d
	}
	if req.ExamType != nil || req.ExamDate != nil {
		dup, err := s.repo.ExistsOtherExam(ctx, exam.ClassID, exam.SubjectID, string(exam.ExamType), exam.ExamDate, exam.ID)
		if err != nil {
			return nil, fmt.Errorf("exam.UpdateExam: %w", err)
		}
		if dup {
			return nil, apperrors.WithMessage(apperrors.ErrConflict,
				"an exam of this type for this class and subject is already scheduled on this date")
		}
	}
	regrade := false
	if req.MaxMarks != nil && *req.MaxMarks != exam.MaxMarks {
		if *req.MaxMarks <= 0 {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "maxMarks must be greater than 0")
		}
		highest, err := s.repo.MaxMarksRecorded(ctx, exam.ID)
		if err != nil {
			return nil, fmt.Errorf("exam.UpdateExam: %w", err)
		}
		if *req.MaxMarks < highest {
			return nil, apperrors.WithMessage(apperrors.ErrConflict,
				fmt.Sprintf("maxMarks cannot be below marks already recorded (%.2f)", highest))
		}
		exam.MaxMarks = *req.MaxMarks
		regrade = true
	}
	if err := s.repo.SaveExam(ctx, exam); err != nil {
		return nil, fmt.Errorf("exam.UpdateExam: %w", err)
	}
	if regrade {
		results, err := s.repo.ListResultsForExam(ctx, exam.ID)
		if err != nil {
			return nil, fmt.Errorf("exam.UpdateExam: regrade: %w", err)
		}
		for i := range results {
			results[i].Grade = s.resolveGrade(ctx, schoolID, results[i].MarksObtained, exam.MaxMarks)
			if err := s.repo.SaveResult(ctx, &results[i]); err != nil {
				return nil, fmt.Errorf("exam.UpdateExam: regrade: %w", err)
			}
		}
	}
	return exam, nil
}

// resultInSchool loads a result, proving its exam belongs to schoolID.
func (s *Service) resultInSchool(ctx context.Context, schoolID, examID, resultID string) (*model.Exam, *model.ExamResult, error) {
	exam, err := s.examForMarks(ctx, schoolID, examID)
	if err != nil {
		return nil, nil, err
	}
	res, err := s.repo.GetResultInExam(ctx, resultID, examID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, apperrors.WithMessage(apperrors.ErrNotFound, "result not found")
		}
		return nil, nil, fmt.Errorf("exam.resultInSchool: %w", err)
	}
	return exam, res, nil
}

// UpdateResult corrects one student's marks or remarks and re-grades them.
func (s *Service) UpdateResult(ctx context.Context, schoolID, examID, resultID, evaluatedBy string, req UpdateResultRequest) (*model.ExamResult, error) {
	exam, res, err := s.resultInSchool(ctx, schoolID, examID, resultID)
	if err != nil {
		return nil, err
	}
	if err := s.notBeforeExam(exam, "marks can be changed"); err != nil {
		return nil, err
	}
	reason, err := checkReason(exam.MarksStage, req.Reason)
	if err != nil {
		return nil, err
	}
	c := MarkChange{StudentID: res.StudentID, ResultID: res.ID, Before: f64(res.MarksObtained), BeforeRemarks: res.Remarks, Reason: reason}
	if req.MarksObtained != nil {
		if *req.MarksObtained < 0 || *req.MarksObtained > exam.MaxMarks {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("marksObtained must be between 0 and %.2f", exam.MaxMarks))
		}
		res.MarksObtained = *req.MarksObtained
	}
	if req.Remarks != nil {
		res.Remarks = *req.Remarks
	}
	res.Grade = s.resolveGrade(ctx, schoolID, res.MarksObtained, exam.MaxMarks)
	res.EvaluatedBy = evaluatedBy
	if err := s.repo.SaveResult(ctx, res); err != nil {
		return nil, fmt.Errorf("exam.UpdateResult: %w", err)
	}
	c.After, c.AfterRemarks = f64(res.MarksObtained), res.Remarks
	s.report(ctx, exam, c)
	return res, nil
}

// DeleteResult removes one student's result for an exam.
func (s *Service) DeleteResult(ctx context.Context, schoolID, examID, resultID, reason string) error {
	exam, res, err := s.resultInSchool(ctx, schoolID, examID, resultID)
	if err != nil {
		return err
	}
	reason, err = checkReason(exam.MarksStage, reason)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteResult(ctx, res.ID); err != nil {
		return fmt.Errorf("exam.DeleteResult: %w", err)
	}
	s.report(ctx, exam, MarkChange{StudentID: res.StudentID, ResultID: res.ID, Before: f64(res.MarksObtained), BeforeRemarks: res.Remarks, Reason: reason})
	return nil
}
