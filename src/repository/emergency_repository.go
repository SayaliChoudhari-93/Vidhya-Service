package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"vidhya-service/src/model"
)

// EmergencyRepository stores emergencies and who was alerted.
type EmergencyRepository struct{ db *gorm.DB }

// NewEmergencyRepository builds one.
func NewEmergencyRepository(db *gorm.DB) *EmergencyRepository { return &EmergencyRepository{db: db} }

// Create stores an emergency and the people alerted, together.
func (r *EmergencyRepository) Create(ctx context.Context, e *model.Emergency, people []model.EmergencyPerson) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(e).Error; err != nil {
			return fmt.Errorf("EmergencyRepository.Create: %w", err)
		}
		if len(people) > 0 {
			if err := tx.Create(&people).Error; err != nil {
				return fmt.Errorf("EmergencyRepository.Create: people: %w", err)
			}
		}
		return nil
	})
}

// AddPeople adds people to an emergency; those already on it are skipped.
// It returns the ones added.
func (r *EmergencyRepository) AddPeople(ctx context.Context, people []model.EmergencyPerson) ([]model.EmergencyPerson, error) {
	out := []model.EmergencyPerson{}
	for i := range people {
		res := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&people[i])
		if res.Error != nil {
			return nil, fmt.Errorf("EmergencyRepository.AddPeople: %w", res.Error)
		}
		if res.RowsAffected > 0 {
			out = append(out, people[i])
		}
	}
	return out, nil
}

// Get loads an emergency of the school.
func (r *EmergencyRepository) Get(ctx context.Context, schoolID, id string) (*model.Emergency, error) {
	var e model.Emergency
	if err := r.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).First(&e).Error; err != nil {
		return nil, err
	}
	return &e, nil
}

// People lists who was alerted about an emergency.
func (r *EmergencyRepository) People(ctx context.Context, emergencyIDs []string) ([]model.EmergencyPerson, error) {
	var out []model.EmergencyPerson
	if len(emergencyIDs) == 0 {
		return out, nil
	}
	err := r.db.WithContext(ctx).Where("emergency_id IN ?", emergencyIDs).Order("created_at, user_id").Find(&out).Error
	return out, err
}

// List returns emergencies of the school, newest first. With viewer set,
// only those viewer raised or was alerted about.
func (r *EmergencyRepository) List(ctx context.Context, schoolID, viewer, status string, limit int) ([]model.Emergency, error) {
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if viewer != "" {
		alerted := r.db.Model(&model.EmergencyPerson{}).Select("emergency_id").Where("user_id = ?", viewer)
		q = q.Where("raised_by = ? OR id IN (?)", viewer, alerted)
	}
	switch status {
	case "":
	case "ACTIVE":
		q = q.Where("status <> ?", model.EmergencyClosed)
	default:
		q = q.Where("status = ?", status)
	}
	var out []model.Emergency
	err := q.Order("created_at DESC, id").Limit(limit).Find(&out).Error
	return out, err
}

// OpenBy returns the caller's emergency that is not closed, if any.
func (r *EmergencyRepository) OpenBy(ctx context.Context, schoolID, userID string) (*model.Emergency, error) {
	var out []model.Emergency
	err := r.db.WithContext(ctx).Where("school_id = ? AND raised_by = ? AND status <> ?", schoolID, userID, model.EmergencyClosed).
		Order("created_at DESC").Limit(1).Find(&out).Error
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return &out[0], nil
}

// Acknowledge records that userID is responding. It returns false when
// userID is not among the people alerted.
func (r *EmergencyRepository) Acknowledge(ctx context.Context, emergencyID, userID string, now time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&model.EmergencyPerson{}).
		Where("emergency_id = ? AND user_id = ? AND acknowledged_at IS NULL", emergencyID, userID).Update("acknowledged_at", now)
	if res.Error != nil {
		return false, fmt.Errorf("EmergencyRepository.Acknowledge: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// SetStatus changes the status (and the closing fields when closing).
func (r *EmergencyRepository) SetStatus(ctx context.Context, e *model.Emergency) error {
	return r.db.WithContext(ctx).Model(&model.Emergency{}).Where("id = ? AND school_id = ?", e.ID, e.SchoolID).
		Updates(map[string]interface{}{"status": e.Status, "closed_by": e.ClosedBy, "closed_at": e.ClosedAt,
			"close_note": e.CloseNote, "updated_at": e.UpdatedAt}).Error
}

// Principals returns the school's active principals.
func (r *EmergencyRepository) Principals(ctx context.Context, schoolID string) ([]Recipient, error) {
	var out []Recipient
	err := r.db.WithContext(ctx).Model(&model.User{}).Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND role = ? AND is_active = ? AND deleted_at IS NULL", schoolID, model.RolePrincipal, true).
		Order("id").Scan(&out).Error
	return out, err
}

// ClassOf returns the student's division, or "".
func (r *EmergencyRepository) ClassOf(ctx context.Context, schoolID, studentID string) (string, error) {
	var ids []string
	err := r.db.WithContext(ctx).Model(&model.Student{}).Where("school_id = ? AND user_id = ? AND class_id IS NOT NULL", schoolID, studentID).
		Pluck("class_id", &ids).Error
	if err != nil || len(ids) == 0 {
		return "", err
	}
	return ids[0], nil
}

// Reachable keeps the ids an emergency may alert: active people of the
// school working there or studying there, never parents or the caller.
// With classID set (a student raising it), students only from that
// division.
func (r *EmergencyRepository) Reachable(ctx context.Context, schoolID, classID, caller string, ids []string) ([]Recipient, error) {
	var out []Recipient
	if len(ids) == 0 {
		return out, nil
	}
	q := r.reachable(ctx, schoolID, classID, caller).Where("id IN ?", ids)
	err := q.Select("id AS user_id, first_name, email, role").Order("id").Scan(&out).Error
	return out, err
}

// Search finds people an emergency may alert, by name: names and roles
// only.
func (r *EmergencyRepository) Search(ctx context.Context, schoolID, classID, caller, q string, limit int) ([]PersonRef, error) {
	like := "%" + escapeLike(strings.ToLower(q)) + "%"
	var rows []struct {
		UserID    string
		FirstName string
		LastName  string
		Role      model.Role
	}
	err := r.reachable(ctx, schoolID, classID, caller).Select("id AS user_id, first_name, last_name, role").
		Where(`(LOWER(first_name) LIKE ? ESCAPE '\' OR LOWER(last_name) LIKE ? ESCAPE '\' OR LOWER(first_name || ' ' || last_name) LIKE ? ESCAPE '\')`, like, like, like).
		Order("first_name, last_name, id").Limit(limit).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("EmergencyRepository.Search: %w", err)
	}
	out := make([]PersonRef, 0, len(rows))
	for _, p := range rows {
		out = append(out, PersonRef{UserID: p.UserID, Name: strings.TrimSpace(p.FirstName + " " + p.LastName), Role: p.Role})
	}
	return out, nil
}

func (r *EmergencyRepository) reachable(ctx context.Context, schoolID, classID, caller string) *gorm.DB {
	staff := []model.Role{model.RolePrincipal, model.RoleTeacher, model.RoleAccountant, model.RoleStaff}
	q := r.db.WithContext(ctx).Model(&model.User{}).
		Where("school_id = ? AND is_active = ? AND deleted_at IS NULL AND id <> ?", schoolID, true, caller)
	if classID == "" {
		return q.Where("role IN ?", append(staff, model.RoleStudent))
	}
	classmates := r.db.Model(&model.Student{}).Select("user_id").Where("school_id = ? AND class_id = ?", schoolID, classID)
	return q.Where("role IN ? OR (role = ? AND id IN (?))", staff, model.RoleStudent, classmates)
}

// Names returns "First Last" for each user id of the school.
func (r *EmergencyRepository) Names(ctx context.Context, schoolID string, ids []string) (map[string]PersonRef, error) {
	out := map[string]PersonRef{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		ID        string
		FirstName string
		LastName  string
		Role      model.Role
	}
	err := r.db.WithContext(ctx).Model(&model.User{}).Select("id, first_name, last_name, role").
		Where("school_id = ? AND id IN ?", schoolID, ids).Scan(&rows).Error
	for _, p := range rows {
		out[p.ID] = PersonRef{UserID: p.ID, Name: strings.TrimSpace(p.FirstName + " " + p.LastName), Role: p.Role}
	}
	return out, err
}

// ClassTeacherOf returns the active class teacher of the student's
// division, or nil.
func (r *EmergencyRepository) ClassTeacherOf(ctx context.Context, schoolID, studentID string) (*Recipient, error) {
	var out []Recipient
	err := r.db.WithContext(ctx).Table("students s").
		Select("u.id AS user_id, u.first_name, u.email, u.role").
		Joins("JOIN classes c ON c.id = s.class_id").
		Joins("JOIN users u ON u.id = c.class_teacher_id").
		Where("s.school_id = ? AND s.user_id = ? AND u.is_active = ?", schoolID, studentID, true).Scan(&out).Error
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return &out[0], nil
}
