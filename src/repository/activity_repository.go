package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// ErrActivityFull is returned when a registration would exceed capacity.
var ErrActivityFull = errors.New("activity is full")

// ActivityRepository persists co-curricular activities, their audiences,
// in-charges and registrations. Every query names the school.
type ActivityRepository struct {
	db *gorm.DB
}

// NewActivityRepository creates an ActivityRepository.
func NewActivityRepository(db *gorm.DB) *ActivityRepository { return &ActivityRepository{db: db} }

// CreateActivity inserts an activity with its audience in one transaction.
func (r *ActivityRepository) CreateActivity(ctx context.Context, a *model.Activity, audience []model.ActivityAudience) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(a).Error; err != nil {
			return err
		}
		if len(audience) > 0 {
			return tx.Create(&audience).Error
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("ActivityRepository.CreateActivity: %w", err)
	}
	return nil
}

// SaveActivity writes every editable column of the activity and, when
// audience is non-nil, replaces its audience.
func (r *ActivityRepository) SaveActivity(ctx context.Context, a *model.Activity, audience *[]model.ActivityAudience) error {
	a.UpdatedAt = time.Now()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Model(&model.Activity{}).Where("id = ? AND school_id = ?", a.ID, a.SchoolID).
			Select("title", "category", "description", "venue", "start_date", "end_date", "registration_opens",
				"registration_closes", "capacity", "registration_question", "status", "published_at", "completed_at",
				"cancel_reason", "updated_at").
			Updates(a).Error
		if err != nil || audience == nil {
			return err
		}
		if err := tx.Where("activity_id = ? AND school_id = ?", a.ID, a.SchoolID).Delete(&model.ActivityAudience{}).Error; err != nil {
			return err
		}
		if len(*audience) > 0 {
			return tx.Create(audience).Error
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("ActivityRepository.SaveActivity: %w", err)
	}
	return nil
}

// GetActivity returns an activity of the school, or gorm.ErrRecordNotFound.
func (r *ActivityRepository) GetActivity(ctx context.Context, schoolID, id string) (*model.Activity, error) {
	var a model.Activity
	if err := r.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).First(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

// DeleteActivity removes an activity and (by cascade) everything under it.
func (r *ActivityRepository) DeleteActivity(ctx context.Context, schoolID, id string) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, m := range []interface{}{&model.ActivityRegistration{}, &model.ActivityInCharge{}, &model.ActivityAudience{}} {
			if err := tx.Where("activity_id = ? AND school_id = ?", id, schoolID).Delete(m).Error; err != nil {
				return err
			}
		}
		return tx.Where("id = ? AND school_id = ?", id, schoolID).Delete(&model.Activity{}).Error
	})
	if err != nil {
		return fmt.Errorf("ActivityRepository.DeleteActivity: %w", err)
	}
	return nil
}

// ActivityFilter narrows ListActivities. Empty fields match everything.
type ActivityFilter struct {
	Statuses []string
	Category string
	From, To *time.Time // activities held (at least partly) in [From, To]
	// IDs, when non-nil, limits to these activities (an empty list matches
	// nothing).
	IDs *[]string
}

// ListActivities returns the school's activities, soonest first.
func (r *ActivityRepository) ListActivities(ctx context.Context, schoolID string, f ActivityFilter, limit, offset int) ([]model.Activity, error) {
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if len(f.Statuses) > 0 {
		q = q.Where("status IN ?", f.Statuses)
	}
	if f.Category != "" {
		q = q.Where("category = ?", f.Category)
	}
	if f.From != nil {
		q = q.Where("end_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("start_date <= ?", *f.To)
	}
	if f.IDs != nil {
		if len(*f.IDs) == 0 {
			return []model.Activity{}, nil
		}
		q = q.Where("id IN ?", *f.IDs)
	}
	var out []model.Activity
	if err := q.Order("start_date, title, id").Limit(limit).Offset(offset).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("ActivityRepository.ListActivities: %w", err)
	}
	return out, nil
}

// Audiences returns the audience rows of the activities, by activity.
func (r *ActivityRepository) Audiences(ctx context.Context, schoolID string, ids []string) (map[string][]model.ActivityAudience, error) {
	out := map[string][]model.ActivityAudience{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []model.ActivityAudience
	if err := r.db.WithContext(ctx).Where("school_id = ? AND activity_id IN ?", schoolID, ids).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("ActivityRepository.Audiences: %w", err)
	}
	for _, a := range rows {
		out[a.ActivityID] = append(out[a.ActivityID], a)
	}
	return out, nil
}

// InChargeRow is an in-charge with their name and role.
type InChargeRow struct {
	model.ActivityInCharge
	FirstName string     `json:"firstName"`
	LastName  string     `json:"lastName"`
	Role      model.Role `json:"role"`
}

// InCharges returns the in-charges of the activities, by activity.
func (r *ActivityRepository) InCharges(ctx context.Context, schoolID string, ids []string) (map[string][]InChargeRow, error) {
	out := map[string][]InChargeRow{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []InChargeRow
	err := r.db.WithContext(ctx).Table("activity_in_charges ic").
		Select("ic.*, u.first_name, u.last_name, u.role").
		Joins("JOIN users u ON u.id = ic.user_id").
		Where("ic.school_id = ? AND ic.activity_id IN ?", schoolID, ids).
		Order("u.first_name, u.last_name").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ActivityRepository.InCharges: %w", err)
	}
	for _, c := range rows {
		out[c.ActivityID] = append(out[c.ActivityID], c)
	}
	return out, nil
}

// ReplaceInCharges sets the in-charges of an activity.
func (r *ActivityRepository) ReplaceInCharges(ctx context.Context, schoolID, activityID string, rows []model.ActivityInCharge) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("activity_id = ? AND school_id = ?", activityID, schoolID).Delete(&model.ActivityInCharge{}).Error; err != nil {
			return err
		}
		if len(rows) > 0 {
			return tx.Create(&rows).Error
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("ActivityRepository.ReplaceInCharges: %w", err)
	}
	return nil
}

// IsInCharge reports whether userID is in charge of the activity.
func (r *ActivityRepository) IsInCharge(ctx context.Context, activityID, userID string) (bool, error) {
	var n int64
	if err := r.db.WithContext(ctx).Model(&model.ActivityInCharge{}).
		Where("activity_id = ? AND user_id = ?", activityID, userID).Count(&n).Error; err != nil {
		return false, fmt.Errorf("ActivityRepository.IsInCharge: %w", err)
	}
	return n > 0, nil
}

// InChargeActivityIDs returns the activities a user is in charge of.
func (r *ActivityRepository) InChargeActivityIDs(ctx context.Context, schoolID, userID string) ([]string, error) {
	var ids []string
	if err := r.db.WithContext(ctx).Model(&model.ActivityInCharge{}).
		Where("school_id = ? AND user_id = ?", schoolID, userID).Pluck("activity_id", &ids).Error; err != nil {
		return nil, fmt.Errorf("ActivityRepository.InChargeActivityIDs: %w", err)
	}
	return ids, nil
}

// ActiveUsersByRole returns the role of each given user who is active in
// the school.
func (r *ActivityRepository) ActiveUsersByRole(ctx context.Context, schoolID string, ids []string) (map[string]model.Role, error) {
	out := map[string]model.Role{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []model.User
	if err := r.db.WithContext(ctx).Select("id", "role").
		Where("school_id = ? AND is_active = ? AND id IN ?", schoolID, true, ids).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("ActivityRepository.ActiveUsersByRole: %w", err)
	}
	for _, u := range rows {
		out[u.ID] = u.Role
	}
	return out, nil
}

// StudentPlacement is a student's division and standard.
type StudentPlacement struct {
	ClassID    *string
	GradeLevel *int
}

// PlacementOf returns the division and standard of a student of the school.
func (r *ActivityRepository) PlacementOf(ctx context.Context, schoolID, studentID string) (StudentPlacement, error) {
	var row struct {
		ClassID    *string
		GradeLevel *int
	}
	err := r.db.WithContext(ctx).Table("students s").Select("s.class_id, c.grade_level").
		Joins("LEFT JOIN classes c ON c.id = s.class_id").
		Where("s.user_id = ? AND s.school_id = ?", studentID, schoolID).Scan(&row).Error
	if err != nil {
		return StudentPlacement{}, fmt.Errorf("ActivityRepository.PlacementOf: %w", err)
	}
	return StudentPlacement{ClassID: row.ClassID, GradeLevel: row.GradeLevel}, nil
}

// GradeHasDivisions reports whether the school has a division of the standard.
func (r *ActivityRepository) GradeHasDivisions(ctx context.Context, schoolID string, grade int) (bool, error) {
	var n int64
	if err := r.db.WithContext(ctx).Model(&model.Class{}).
		Where("school_id = ? AND grade_level = ?", schoolID, grade).Count(&n).Error; err != nil {
		return false, fmt.Errorf("ActivityRepository.GradeHasDivisions: %w", err)
	}
	return n > 0, nil
}

// ClassesInSchool reports whether every class id belongs to the school.
func (r *ActivityRepository) ClassesInSchool(ctx context.Context, schoolID string, ids []string) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	var n int64
	if err := r.db.WithContext(ctx).Model(&model.Class{}).
		Where("school_id = ? AND id IN ?", schoolID, ids).Count(&n).Error; err != nil {
		return false, fmt.Errorf("ActivityRepository.ClassesInSchool: %w", err)
	}
	return n == int64(len(ids)), nil
}

// GetRegistration returns a student's registration, or gorm.ErrRecordNotFound.
func (r *ActivityRepository) GetRegistration(ctx context.Context, activityID, studentID string) (*model.ActivityRegistration, error) {
	var reg model.ActivityRegistration
	if err := r.db.WithContext(ctx).Where("activity_id = ? AND student_user_id = ?", activityID, studentID).First(&reg).Error; err != nil {
		return nil, err
	}
	return &reg, nil
}

// Register creates or reactivates a registration. With capacity > 0 the
// activity row is locked first, so two students cannot take the last place.
func (r *ActivityRepository) Register(ctx context.Context, reg *model.ActivityRegistration, capacity int) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// A no-op update takes the row lock on Postgres (serialises
		// registrations for one activity); SQLite locks the database.
		if err := tx.Exec("UPDATE activities SET updated_at = updated_at WHERE id = ? AND school_id = ?", reg.ActivityID, reg.SchoolID).Error; err != nil {
			return fmt.Errorf("ActivityRepository.Register: lock: %w", err)
		}
		if capacity > 0 {
			var n int64
			if err := tx.Model(&model.ActivityRegistration{}).
				Where("activity_id = ? AND status = ?", reg.ActivityID, model.RegistrationRegistered).Count(&n).Error; err != nil {
				return fmt.Errorf("ActivityRepository.Register: count: %w", err)
			}
			if n >= int64(capacity) {
				return ErrActivityFull
			}
		}
		var existing model.ActivityRegistration
		err := tx.Where("activity_id = ? AND student_user_id = ?", reg.ActivityID, reg.StudentUserID).First(&existing).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			return tx.Create(reg).Error
		case err != nil:
			return err
		}
		reg.ID, reg.CreatedAt = existing.ID, existing.CreatedAt
		return tx.Model(&model.ActivityRegistration{}).Where("id = ?", existing.ID).
			Select("status", "response", "registered_by", "class_id", "withdrawn_at", "updated_at").Updates(reg).Error
	})
}

// SaveRegistration writes a registration's status, answer, attendance and result.
func (r *ActivityRepository) SaveRegistration(ctx context.Context, reg *model.ActivityRegistration) error {
	reg.UpdatedAt = time.Now()
	err := r.db.WithContext(ctx).Model(&model.ActivityRegistration{}).Where("id = ? AND school_id = ?", reg.ID, reg.SchoolID).
		Select("status", "response", "withdrawn_at", "attended", "position", "award", "remarks", "updated_at").
		Updates(reg).Error
	if err != nil {
		return fmt.Errorf("ActivityRepository.SaveRegistration: %w", err)
	}
	return nil
}

// RegisteredCounts returns the number of current registrations per activity.
func (r *ActivityRepository) RegisteredCounts(ctx context.Context, schoolID string, ids []string) (map[string]int, error) {
	out := map[string]int{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		ActivityID string
		N          int
	}
	err := r.db.WithContext(ctx).Model(&model.ActivityRegistration{}).Select("activity_id, COUNT(*) AS n").
		Where("school_id = ? AND status = ? AND activity_id IN ?", schoolID, model.RegistrationRegistered, ids).
		Group("activity_id").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ActivityRepository.RegisteredCounts: %w", err)
	}
	for _, row := range rows {
		out[row.ActivityID] = row.N
	}
	return out, nil
}

// RegistrationRow is a registration with the student's name and division.
type RegistrationRow struct {
	model.ActivityRegistration
	FirstName       string `json:"firstName"`
	LastName        string `json:"lastName"`
	AdmissionNumber string `json:"admissionNumber"`
	ClassName       string `json:"className,omitempty"`
	Section         string `json:"section,omitempty"`
}

// ListRegistrations returns an activity's registrations (withdrawn too when
// withWithdrawn) within the division scope, by division and name.
func (r *ActivityRepository) ListRegistrations(ctx context.Context, schoolID, activityID string, scope DivisionScope, withWithdrawn bool) ([]RegistrationRow, error) {
	q := r.db.WithContext(ctx).Table("activity_registrations ar").
		Select("ar.*, u.first_name, u.last_name, s.admission_number, c.name AS class_name, c.section").
		Joins("JOIN users u ON u.id = ar.student_user_id").
		Joins("JOIN students s ON s.user_id = ar.student_user_id").
		Joins("LEFT JOIN classes c ON c.id = ar.class_id").
		Where("ar.school_id = ? AND ar.activity_id = ?", schoolID, activityID)
	if !withWithdrawn {
		q = q.Where("ar.status = ?", model.RegistrationRegistered)
	}
	q = scope.apply(q, "ar.class_id")
	var rows []RegistrationRow
	if err := q.Order("c.grade_level, c.section, u.first_name, u.last_name").Limit(5000).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("ActivityRepository.ListRegistrations: %w", err)
	}
	return rows, nil
}

// StudentRegistrations returns a student's registrations, newest activity first.
func (r *ActivityRepository) StudentRegistrations(ctx context.Context, schoolID, studentID string) ([]model.ActivityRegistration, error) {
	var rows []model.ActivityRegistration
	err := r.db.WithContext(ctx).Where("school_id = ? AND student_user_id = ?", schoolID, studentID).
		Order("created_at DESC").Limit(1000).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ActivityRepository.StudentRegistrations: %w", err)
	}
	return rows, nil
}

// RegistrationsOf returns the given students' registrations for the activities.
func (r *ActivityRepository) RegistrationsOf(ctx context.Context, schoolID string, studentIDs, activityIDs []string) ([]model.ActivityRegistration, error) {
	if len(studentIDs) == 0 || len(activityIDs) == 0 {
		return nil, nil
	}
	var rows []model.ActivityRegistration
	err := r.db.WithContext(ctx).Where("school_id = ? AND student_user_id IN ? AND activity_id IN ?", schoolID, studentIDs, activityIDs).
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ActivityRepository.RegistrationsOf: %w", err)
	}
	return rows, nil
}

// ResultRow is a placed student for a results board.
type ResultRow struct {
	StudentUserID string  `json:"studentUserId"`
	FirstName     string  `json:"firstName"`
	LastName      string  `json:"lastName"`
	ClassID       *string `json:"classId,omitempty"`
	ClassName     string  `json:"className,omitempty"`
	Section       string  `json:"section,omitempty"`
	Position      string  `json:"position"`
	Award         string  `json:"award,omitempty"`
}

// Results returns the placed students of an activity (not PARTICIPATED).
func (r *ActivityRepository) Results(ctx context.Context, schoolID, activityID string) ([]ResultRow, error) {
	var rows []ResultRow
	err := r.db.WithContext(ctx).Table("activity_registrations ar").
		Select("ar.student_user_id, u.first_name, u.last_name, ar.class_id, c.name AS class_name, c.section, ar.position, ar.award").
		Joins("JOIN users u ON u.id = ar.student_user_id").
		Joins("LEFT JOIN classes c ON c.id = ar.class_id").
		Where("ar.school_id = ? AND ar.activity_id = ? AND ar.status = ? AND ar.position IN ?", schoolID, activityID,
			model.RegistrationRegistered, []string{model.PositionWinner, model.PositionFirstRunnerUp, model.PositionSecondRunnerUp, model.PositionSpecialMention}).
		Order("u.first_name, u.last_name").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("ActivityRepository.Results: %w", err)
	}
	return rows, nil
}
