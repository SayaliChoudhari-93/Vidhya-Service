package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// ErrStudentNotInSchool is returned by ApplyPromotions when a student row
// is missing from the school.
var ErrStudentNotInSchool = errors.New("student not in school")

// CurrentClassOf returns the class a student of the school is in now (nil
// when unassigned), or gorm.ErrRecordNotFound.
func (r *PilotRepository) CurrentClassOf(ctx context.Context, schoolID, studentUserID string) (*string, error) {
	var s model.Student
	err := r.db.WithContext(ctx).Select("user_id", "class_id").
		Where("user_id = ? AND school_id = ?", studentUserID, schoolID).Take(&s).Error
	if err != nil {
		return nil, err
	}
	return s.ClassID, nil
}

// ActiveStudentIDsInClass returns the user IDs of active students in a
// class of the school, in a stable order.
func (r *PilotRepository) ActiveStudentIDsInClass(ctx context.Context, schoolID, classID string) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).Table("students AS s").
		Joins("JOIN users u ON u.id = s.user_id").
		Where("s.school_id = ? AND s.class_id = ? AND u.is_active = ?", schoolID, classID, true).
		Order("s.user_id").Pluck("s.user_id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ActiveStudentIDsInClass: %w", err)
	}
	return ids, nil
}

// ApplyPromotions records each promotion and, in the same transaction,
// moves the student. A promotion to a class sets students.class_id to it;
// a graduation (moveClass with ToClassID nil) clears the class. The roll
// number is cleared because the new class numbers its students afresh.
// Nothing is written if any student is not in the school.
func (r *PilotRepository) ApplyPromotions(ctx context.Context, schoolID string, rows []model.ClassPromotion, moveClass bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		for i := range rows {
			p := &rows[i]
			if moveClass {
				res := tx.Model(&model.Student{}).
					Where("user_id = ? AND school_id = ?", p.StudentUserID, schoolID).
					Updates(map[string]any{"class_id": p.ToClassID, "roll_number": "", "updated_at": now})
				if res.Error != nil {
					return fmt.Errorf("PilotRepository.ApplyPromotions: move: %w", res.Error)
				}
				if res.RowsAffected == 0 {
					return ErrStudentNotInSchool
				}
			}
			if err := tx.Create(p).Error; err != nil {
				return fmt.Errorf("PilotRepository.ApplyPromotions: history: %w", err)
			}
		}
		return nil
	})
}

// RollNumbersIn returns, for each class, roll number -> student user id of
// the class's students with a roll number.
func (r *PilotRepository) RollNumbersIn(ctx context.Context, schoolID string, classIDs []string) (map[string]map[string]string, error) {
	var rows []struct{ ClassID, RollNumber, UserID string }
	if err := r.db.WithContext(ctx).Model(&model.Student{}).Select("class_id, roll_number, user_id").
		Where("school_id = ? AND class_id IN ? AND roll_number <> ''", schoolID, classIDs).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("PilotRepository.RollNumbersIn: %w", err)
	}
	out := map[string]map[string]string{}
	for _, row := range rows {
		if out[row.ClassID] == nil {
			out[row.ClassID] = map[string]string{}
		}
		out[row.ClassID][row.RollNumber] = row.UserID
	}
	return out, nil
}

// ApplyMoves moves students between divisions and records each move, all
// or nothing. Everyone is moved first (roll numbers cleared), then the new
// roll numbers are set, so swaps between divisions do not clash.
func (r *PilotRepository) ApplyMoves(ctx context.Context, schoolID string, rows []model.ClassPromotion, rolls map[string]string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txr := &PilotRepository{db: tx}
		if err := txr.ApplyPromotions(ctx, schoolID, rows, true); err != nil {
			return err
		}
		for _, p := range rows {
			roll := rolls[p.StudentUserID]
			if roll == "" {
				continue
			}
			if err := tx.Model(&model.Student{}).Where("user_id = ? AND school_id = ?", p.StudentUserID, schoolID).
				Update("roll_number", roll).Error; err != nil {
				return fmt.Errorf("PilotRepository.ApplyMoves: roll: %w", err)
			}
		}
		return nil
	})
}

// DivisionInfo is a division's standard and year.
type DivisionInfo struct {
	ID           string
	Name         string
	Section      string
	GradeLevel   *int
	AcademicYear string
}

// DivisionsOf returns the divisions of the school among ids, by ID.
func (r *PilotRepository) DivisionsOf(ctx context.Context, schoolID string, ids []string) (map[string]DivisionInfo, error) {
	out := map[string]DivisionInfo{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []DivisionInfo
	err := r.db.WithContext(ctx).Model(&model.Class{}).Select("id, name, section, grade_level, academic_year").
		Where("school_id = ? AND id IN ?", schoolID, ids).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.DivisionsOf: %w", err)
	}
	for _, d := range rows {
		out[d.ID] = d
	}
	return out, nil
}
