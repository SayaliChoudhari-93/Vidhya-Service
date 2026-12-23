package repository

import (
	"context"
	"fmt"
	"strings"
)

// Names next to IDs: list responses carry the readable name of each
// person or thing they reference, so a client needs no second lookup.
// Every lookup is limited to one school, so a name never leaks across.

// StudentLabel is how a student is shown in a list.
type StudentLabel struct {
	UserID          string
	Name            string
	AdmissionNumber string
	RollNumber      string
}

// StudentLabels returns name, admission and roll number of the school's
// students, by user id.
func (r *TenantRepository) StudentLabels(ctx context.Context, schoolID string, ids []string) (map[string]StudentLabel, error) {
	out := map[string]StudentLabel{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		UserID, FirstName, LastName, AdmissionNumber, RollNumber string
	}
	err := r.db.WithContext(ctx).Table("students s").
		Select("s.user_id, u.first_name, u.last_name, COALESCE(s.admission_number, '') AS admission_number, COALESCE(s.roll_number, '') AS roll_number").
		Joins("JOIN users u ON u.id = s.user_id").
		Where("s.school_id = ? AND s.user_id IN ?", schoolID, ids).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("TenantRepository.StudentLabels: %w", err)
	}
	for _, x := range rows {
		out[x.UserID] = StudentLabel{UserID: x.UserID, Name: strings.TrimSpace(x.FirstName + " " + x.LastName),
			AdmissionNumber: x.AdmissionNumber, RollNumber: x.RollNumber}
	}
	return out, nil
}

// UserNames returns the full names of the school's users, by id.
func (r *TenantRepository) UserNames(ctx context.Context, schoolID string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct{ ID, FirstName, LastName string }
	if err := r.db.WithContext(ctx).Table("users").Select("id, first_name, last_name").
		Where("school_id = ? AND id IN ?", schoolID, ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("TenantRepository.UserNames: %w", err)
	}
	for _, x := range rows {
		out[x.ID] = strings.TrimSpace(x.FirstName + " " + x.LastName)
	}
	return out, nil
}

// CustomRoleNames returns the names of the school's custom roles, by id.
func (r *TenantRepository) CustomRoleNames(ctx context.Context, schoolID string, ids []string) (map[string]string, error) {
	return r.namesFrom(ctx, "custom_roles", schoolID, ids)
}

// ConcessionTypeNames returns the names of the school's fee concession
// types, by id.
func (r *TenantRepository) ConcessionTypeNames(ctx context.Context, schoolID string, ids []string) (map[string]string, error) {
	return r.namesFrom(ctx, "fee_concession_types", schoolID, ids)
}

// namesFrom reads id -> name from a table with id, school_id and name
// columns. table is always one of the constants above, never user input.
func (r *TenantRepository) namesFrom(ctx context.Context, table, schoolID string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct{ ID, Name string }
	if err := r.db.WithContext(ctx).Table(table).Select("id, name").
		Where("school_id = ? AND id IN ?", schoolID, ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("TenantRepository.namesFrom(%s): %w", table, err)
	}
	for _, x := range rows {
		out[x.ID] = x.Name
	}
	return out, nil
}
