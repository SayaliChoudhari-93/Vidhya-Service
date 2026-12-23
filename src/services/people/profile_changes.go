package people

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/util"
)

// ChangeRequest asks the office to change a phone number or an address.
type ChangeRequest struct {
	// Field is PHONE (the caller's own number) or ADDRESS (a student's
	// home address: the student's own, or a child's for a parent).
	Field    string `json:"field"`
	NewValue string `json:"newValue"`
	// StudentUserID names the child when a parent asks for an ADDRESS
	// change; empty otherwise.
	StudentUserID string `json:"studentUserId,omitempty"`
	Note          string `json:"note,omitempty"`
}

// ReviewRequest approves or rejects a change.
type ReviewRequest struct {
	Note string `json:"note,omitempty"`
}

// RequestChange records a change for the office to review. A caller may
// have one pending request per field and record at a time.
func (s *Service) RequestChange(ctx context.Context, schoolID, userID string, role model.Role, req ChangeRequest) (*model.ProfileChangeRequest, error) {
	field := strings.ToUpper(strings.TrimSpace(req.Field))
	value := strings.TrimSpace(req.NewValue)
	note := strings.TrimSpace(req.Note)
	if len(note) > 400 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "note must be at most 400 characters")
	}
	subject := userID
	var old string
	switch field {
	case model.ProfileFieldPhone:
		if !util.IsValidPhone(value) {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "newValue is not a valid phone number")
		}
		value = util.NormalizePhone(value)
		u, err := s.user(ctx, schoolID, userID)
		if err != nil {
			return nil, err
		}
		old = u.Phone
	case model.ProfileFieldAddress:
		if value == "" || len(value) > 500 {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "newValue must be 1 to 500 characters")
		}
		switch role {
		case model.RoleStudent:
		case model.RoleParent:
			if req.StudentUserID == "" {
				return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentUserId names the child whose address changes")
			}
			var n int64
			if err := s.db.WithContext(ctx).Model(&model.ParentStudent{}).
				Where("school_id = ? AND parent_user_id = ? AND student_user_id = ?", schoolID, userID, req.StudentUserID).
				Count(&n).Error; err != nil {
				return nil, fmt.Errorf("people.RequestChange: %w", err)
			}
			if n == 0 {
				return nil, apperrors.WithMessage(apperrors.ErrForbidden, "you can ask only for your own child's address")
			}
			subject = req.StudentUserID
		default:
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "only a student's address is kept; staff ask the office directly")
		}
		var st model.Student
		if err := s.db.WithContext(ctx).Where("user_id = ? AND school_id = ?", subject, schoolID).First(&st).Error; err != nil {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, "student not found")
		}
		old = st.Address
	default:
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "field must be PHONE or ADDRESS")
	}
	var pending int64
	if err := s.db.WithContext(ctx).Model(&model.ProfileChangeRequest{}).
		Where("school_id = ? AND subject_user_id = ? AND field = ? AND status = ?", schoolID, subject, field, model.ProfileChangePending).
		Count(&pending).Error; err != nil {
		return nil, fmt.Errorf("people.RequestChange: %w", err)
	}
	if pending > 0 {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "a change to this is already waiting for the office")
	}
	row := &model.ProfileChangeRequest{ID: uuid.NewString(), SchoolID: schoolID, RequestedBy: userID, SubjectID: subject,
		Field: field, OldValue: old, NewValue: value, Note: note, Status: model.ProfileChangePending, CreatedAt: s.now()}
	if err := s.db.WithContext(ctx).Create(row).Error; err != nil {
		return nil, fmt.Errorf("people.RequestChange: %w", err)
	}
	return row, nil
}

// MyChanges lists the changes the user asked for, newest first.
func (s *Service) MyChanges(ctx context.Context, schoolID, userID string) ([]model.ProfileChangeRequest, error) {
	var rows []model.ProfileChangeRequest
	if err := s.db.WithContext(ctx).Where("school_id = ? AND requested_by = ?", schoolID, userID).
		Order("created_at DESC").Limit(100).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("people.MyChanges: %w", err)
	}
	if rows == nil {
		rows = []model.ProfileChangeRequest{}
	}
	return rows, nil
}

// ListChanges lists the school's change requests for the office, by
// status (all when empty), oldest pending first.
func (s *Service) ListChanges(ctx context.Context, schoolID, status string, limit, offset int) ([]model.ProfileChangeRequest, error) {
	q := s.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if status != "" {
		status = strings.ToUpper(status)
		if status != model.ProfileChangePending && status != model.ProfileChangeApproved && status != model.ProfileChangeRejected {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "status must be PENDING, APPROVED or REJECTED")
		}
		q = q.Where("status = ?", status)
	}
	var rows []model.ProfileChangeRequest
	if err := q.Order("created_at").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("people.ListChanges: %w", err)
	}
	if rows == nil {
		rows = []model.ProfileChangeRequest{}
	}
	return rows, nil
}

// Review approves (applying the change) or rejects a pending request.
func (s *Service) Review(ctx context.Context, schoolID, id, reviewerID string, approve bool, req ReviewRequest) (*model.ProfileChangeRequest, error) {
	note := strings.TrimSpace(req.Note)
	if len(note) > 400 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "note must be at most 400 characters")
	}
	var out *model.ProfileChangeRequest
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row model.ProfileChangeRequest
		err := tx.Where("id = ? AND school_id = ?", id, schoolID).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.WithMessage(apperrors.ErrNotFound, "change request not found")
		}
		if err != nil {
			return err
		}
		if row.Status != model.ProfileChangePending {
			return apperrors.WithMessage(apperrors.ErrConflict, "this change was already "+strings.ToLower(row.Status))
		}
		status := model.ProfileChangeRejected
		if approve {
			status = model.ProfileChangeApproved
			switch row.Field {
			case model.ProfileFieldPhone:
				err = tx.Model(&model.User{}).Where("id = ? AND school_id = ?", row.SubjectID, schoolID).Update("phone", row.NewValue).Error
			case model.ProfileFieldAddress:
				err = tx.Model(&model.Student{}).Where("user_id = ? AND school_id = ?", row.SubjectID, schoolID).Update("address", row.NewValue).Error
			}
			if err != nil {
				return err
			}
		}
		now := s.now()
		// Only a still-pending row is updated, so two reviewers racing
		// cannot both apply it.
		res := tx.Model(&model.ProfileChangeRequest{}).Where("id = ? AND status = ?", id, model.ProfileChangePending).
			Updates(map[string]interface{}{"status": status, "reviewed_by": reviewerID, "reviewed_at": now, "review_note": note})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return apperrors.WithMessage(apperrors.ErrConflict, "this change was already reviewed")
		}
		row.Status, row.ReviewedBy, row.ReviewedAt, row.ReviewNote = status, &reviewerID, &now, note
		out = &row
		return nil
	})
	if err != nil {
		var ae *apperrors.AppError
		if errors.As(err, &ae) {
			return nil, err
		}
		return nil, fmt.Errorf("people.Review: %w", err)
	}
	return out, nil
}
