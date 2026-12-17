package repository

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"vidhya-service/src/model"
)

// SettingsRepository persists school settings.
type SettingsRepository struct {
	db *gorm.DB
}

// NewSettingsRepository creates a SettingsRepository.
func NewSettingsRepository(db *gorm.DB) *SettingsRepository {
	return &SettingsRepository{db: db}
}

// Get returns the school's settings, or the defaults when none were saved.
func (r *SettingsRepository) Get(ctx context.Context, schoolID string) (model.SchoolSettings, error) {
	var s model.SchoolSettings
	err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.DefaultSchoolSettings(schoolID), nil
	}
	if err != nil {
		return s, fmt.Errorf("SettingsRepository.Get: %w", err)
	}
	if s.DisabledModules == nil {
		s.DisabledModules = model.StringList{}
	}
	return s, nil
}

// Save inserts or replaces the school's settings.
func (r *SettingsRepository) Save(ctx context.Context, s *model.SchoolSettings) error {
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "school_id"}},
		UpdateAll: true,
	}).Create(s).Error
	if err != nil {
		return fmt.Errorf("SettingsRepository.Save: %w", err)
	}
	return nil
}
