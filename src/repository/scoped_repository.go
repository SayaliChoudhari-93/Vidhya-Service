package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// Row-level helpers for edit and delete endpoints. Every lookup is filtered
// by school_id in the same query, so an ID from another school behaves
// exactly like an ID that does not exist (the caller answers 404).
// The table is chosen by the Go type the caller passes, never by input.

// GetInSchool loads the row with this id into dest (a pointer to a model
// with id and school_id columns) only if it belongs to schoolID. It returns
// gorm.ErrRecordNotFound otherwise.
func (r *PilotRepository) GetInSchool(ctx context.Context, dest interface{}, id, schoolID string) error {
	if id == "" || schoolID == "" {
		return gorm.ErrRecordNotFound
	}
	return r.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).First(dest).Error
}

// SaveRow writes every field of a row loaded with GetInSchool.
func (r *PilotRepository) SaveRow(ctx context.Context, row interface{}) error {
	if err := r.db.WithContext(ctx).Save(row).Error; err != nil {
		return fmt.Errorf("PilotRepository.SaveRow: %w", err)
	}
	return nil
}

// DeleteInSchool deletes the row with this id from the table of m only if it
// belongs to schoolID, and reports whether a row was deleted.
func (r *PilotRepository) DeleteInSchool(ctx context.Context, m interface{}, id, schoolID string) (bool, error) {
	res := r.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(m)
	if res.Error != nil {
		return false, fmt.Errorf("PilotRepository.DeleteInSchool: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// --- terms (scoped through their academic year) ---

// GetTermInYear loads a term only if it belongs to yearID.
func (r *PilotRepository) GetTermInYear(ctx context.Context, termID, yearID string) (*model.Term, error) {
	var t model.Term
	if err := r.db.WithContext(ctx).Where("id = ? AND academic_year_id = ?", termID, yearID).First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

// SaveTerm writes a term's editable fields.
func (r *PilotRepository) SaveTerm(ctx context.Context, t *model.Term) error {
	if err := r.db.WithContext(ctx).Model(&model.Term{}).Where("id = ?", t.ID).
		Updates(map[string]interface{}{"name": t.Name, "start_date": t.StartDate, "end_date": t.EndDate}).Error; err != nil {
		return fmt.Errorf("PilotRepository.SaveTerm: %w", err)
	}
	return nil
}

// DeleteTerm deletes a term.
func (r *PilotRepository) DeleteTerm(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.Term{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("PilotRepository.DeleteTerm: %w", err)
	}
	return nil
}

// ExistsTermName reports whether another term in the year has this name.
func (r *PilotRepository) ExistsTermName(ctx context.Context, yearID, name, exceptID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.Term{}).
		Where("academic_year_id = ? AND name = ? AND id <> ?", yearID, name, exceptID).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("PilotRepository.ExistsTermName: %w", err)
	}
	return n > 0, nil
}

// ExistsHolidayOn reports whether another holiday is on this date.
func (r *PilotRepository) ExistsHolidayOn(ctx context.Context, schoolID string, date time.Time, exceptID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.Holiday{}).
		Where("school_id = ? AND date = ? AND id <> ?", schoolID, date, exceptID).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("PilotRepository.ExistsHolidayOn: %w", err)
	}
	return n > 0, nil
}

// ExistsFeeItemName reports whether another fee item in the school and
// academic year has this name.
func (r *PilotRepository) ExistsFeeItemName(ctx context.Context, schoolID, name string, yearID *string, exceptID string) (bool, error) {
	q := r.db.WithContext(ctx).Model(&model.FeeItem{}).Where("school_id = ? AND name = ? AND id <> ?", schoolID, name, exceptID)
	if yearID == nil {
		q = q.Where("academic_year_id IS NULL")
	} else {
		q = q.Where("academic_year_id = ?", *yearID)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return false, fmt.Errorf("PilotRepository.ExistsFeeItemName: %w", err)
	}
	return n > 0, nil
}

// CountStudentFeesForItem returns how many students have this fee assigned.
func (r *PilotRepository) CountStudentFeesForItem(ctx context.Context, feeItemID string) (int64, error) {
	var n int64
	if err := r.db.WithContext(ctx).Model(&model.StudentFee{}).Where("fee_item_id = ?", feeItemID).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("PilotRepository.CountStudentFeesForItem: %w", err)
	}
	return n, nil
}
