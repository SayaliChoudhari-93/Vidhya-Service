package repository

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"vidhya-service/src/model"
)

// PrivacyRepository stores privacy notices, consent history, data-rights
// requests and security incidents (DATA-10, DATA-11). Every query names the
// school.
type PrivacyRepository struct {
	db *gorm.DB
}

// NewPrivacyRepository creates a PrivacyRepository.
func NewPrivacyRepository(db *gorm.DB) *PrivacyRepository { return &PrivacyRepository{db: db} }

// --- privacy notices ---

// LatestNoticeVersion returns the school's newest notice version, 0 if none.
func (r *PrivacyRepository) LatestNoticeVersion(ctx context.Context, schoolID string) (int, error) {
	var v *int
	err := r.db.WithContext(ctx).Model(&model.PrivacyNotice{}).Where("school_id = ?", schoolID).
		Select("MAX(version)").Scan(&v).Error
	if err != nil {
		return 0, fmt.Errorf("PrivacyRepository.LatestNoticeVersion: %w", err)
	}
	if v == nil {
		return 0, nil
	}
	return *v, nil
}

// PublishNotice stores every language of a new version under the next
// version number, in one transaction; it returns that number.
func (r *PrivacyRepository) PublishNotice(ctx context.Context, schoolID string, rows []model.PrivacyNotice) (int, error) {
	version := 0
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var v *int
		if err := tx.Model(&model.PrivacyNotice{}).Where("school_id = ?", schoolID).Select("MAX(version)").Scan(&v).Error; err != nil {
			return err
		}
		version = 1
		if v != nil {
			version = *v + 1
		}
		for i := range rows {
			rows[i].Version = version
		}
		return tx.Create(&rows).Error
	})
	if err != nil {
		return 0, fmt.Errorf("PrivacyRepository.PublishNotice: %w", err)
	}
	return version, nil
}

// Notice returns one language of one version, or nil.
func (r *PrivacyRepository) Notice(ctx context.Context, schoolID string, version int, language string) (*model.PrivacyNotice, error) {
	var n model.PrivacyNotice
	err := r.db.WithContext(ctx).Where("school_id = ? AND version = ? AND language = ?", schoolID, version, language).Take(&n).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("PrivacyRepository.Notice: %w", err)
	}
	return &n, nil
}

// Notices lists every version and language, newest first.
func (r *PrivacyRepository) Notices(ctx context.Context, schoolID string) ([]model.PrivacyNotice, error) {
	var rows []model.PrivacyNotice
	err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).Order("version DESC, language").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PrivacyRepository.Notices: %w", err)
	}
	return rows, nil
}

// --- consents ---

// SaveConsent sets the current consent of a type for a student and appends
// the change to the history, in one transaction.
func (r *PrivacyRepository) SaveConsent(ctx context.Context, c *model.ConsentRecord, h *model.ConsentHistory) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cur model.ConsentRecord
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("school_id = ? AND student_user_id = ? AND consent_type = ?", c.SchoolID, c.StudentUserID, c.ConsentType).
			Take(&cur).Error
		switch {
		case err == nil:
			c.ID = cur.ID
			if err := tx.Model(&model.ConsentRecord{}).Where("id = ?", cur.ID).Updates(map[string]interface{}{
				"granted": c.Granted, "granted_by": c.GrantedBy, "recorded_at": c.RecordedAt,
				"notice_version": c.NoticeVersion, "method": c.Method, "verification": c.Verification,
			}).Error; err != nil {
				return err
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
			if err := tx.Create(c).Error; err != nil {
				return err
			}
		default:
			return err
		}
		return tx.Create(h).Error
	})
	if err != nil {
		return fmt.Errorf("PrivacyRepository.SaveConsent: %w", err)
	}
	return nil
}

// ConsentHistory lists a student's grants and withdrawals, newest first.
func (r *PrivacyRepository) ConsentHistory(ctx context.Context, schoolID, studentID string) ([]model.ConsentHistory, error) {
	var rows []model.ConsentHistory
	err := r.db.WithContext(ctx).Where("school_id = ? AND student_user_id = ?", schoolID, studentID).
		Order("recorded_at DESC, id").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PrivacyRepository.ConsentHistory: %w", err)
	}
	return rows, nil
}

// --- data requests ---

// CreateRequest stores a new request.
func (r *PrivacyRepository) CreateRequest(ctx context.Context, d *model.DataRequest) error {
	if err := r.db.WithContext(ctx).Create(d).Error; err != nil {
		return fmt.Errorf("PrivacyRepository.CreateRequest: %w", err)
	}
	return nil
}

// Request returns a request of the school, or gorm.ErrRecordNotFound.
func (r *PrivacyRepository) Request(ctx context.Context, schoolID, id string) (*model.DataRequest, error) {
	var d model.DataRequest
	if err := r.db.WithContext(ctx).Where("school_id = ? AND id = ?", schoolID, id).Take(&d).Error; err != nil {
		return nil, err
	}
	return &d, nil
}

// RequestFilter narrows Requests. Empty fields match everything.
type RequestFilter struct {
	Status      string
	RequesterID string
	OpenOnly    bool
}

// Requests lists the school's requests, oldest due first.
func (r *PrivacyRepository) Requests(ctx context.Context, schoolID string, f RequestFilter) ([]model.DataRequest, error) {
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.OpenOnly {
		q = q.Where("status IN ?", []string{model.DataRequestOpen, model.DataRequestInProgress})
	}
	if f.RequesterID != "" {
		q = q.Where("requester_id = ?", f.RequesterID)
	}
	var rows []model.DataRequest
	if err := q.Order("due_on, created_at, id").Limit(500).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("PrivacyRepository.Requests: %w", err)
	}
	return rows, nil
}

// SaveRequest writes a changed request.
func (r *PrivacyRepository) SaveRequest(ctx context.Context, d *model.DataRequest) error {
	err := r.db.WithContext(ctx).Model(&model.DataRequest{}).Where("school_id = ? AND id = ?", d.SchoolID, d.ID).
		Updates(map[string]interface{}{
			"status": d.Status, "resolution": d.Resolution, "resolved_at": d.ResolvedAt,
			"resolved_by": d.ResolvedBy, "updated_at": d.UpdatedAt,
		}).Error
	if err != nil {
		return fmt.Errorf("PrivacyRepository.SaveRequest: %w", err)
	}
	return nil
}

// --- security incidents ---

// CreateIncident stores a new incident.
func (r *PrivacyRepository) CreateIncident(ctx context.Context, i *model.SecurityIncident) error {
	if err := r.db.WithContext(ctx).Create(i).Error; err != nil {
		return fmt.Errorf("PrivacyRepository.CreateIncident: %w", err)
	}
	return nil
}

// Incident returns an incident of the school, or gorm.ErrRecordNotFound.
func (r *PrivacyRepository) Incident(ctx context.Context, schoolID, id string) (*model.SecurityIncident, error) {
	var i model.SecurityIncident
	if err := r.db.WithContext(ctx).Where("school_id = ? AND id = ?", schoolID, id).Take(&i).Error; err != nil {
		return nil, err
	}
	return &i, nil
}

// Incidents lists the school's incidents, newest first.
func (r *PrivacyRepository) Incidents(ctx context.Context, schoolID string) ([]model.SecurityIncident, error) {
	var rows []model.SecurityIncident
	err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).Order("detected_at DESC, id").Limit(200).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PrivacyRepository.Incidents: %w", err)
	}
	return rows, nil
}

// SaveIncident writes a changed incident.
func (r *PrivacyRepository) SaveIncident(ctx context.Context, i *model.SecurityIncident) error {
	err := r.db.WithContext(ctx).Model(&model.SecurityIncident{}).Where("school_id = ? AND id = ?", i.SchoolID, i.ID).
		Updates(map[string]interface{}{
			"status": i.Status, "description": i.Description, "data_categories": i.DataCategories, "severity": i.Severity,
			"cert_in_reported_at": i.CertInReportedAt, "cert_in_reference": i.CertInReference,
			"board_reported_at": i.BoardReportedAt, "board_reference": i.BoardReference,
			"families_notified_at": i.FamiliesNotifiedAt, "closed_at": i.ClosedAt, "updated_at": i.UpdatedAt,
		}).Error
	if err != nil {
		return fmt.Errorf("PrivacyRepository.SaveIncident: %w", err)
	}
	return nil
}

// NotifiedStudents returns the ids of the incident's students whose
// families have already been told.
func (r *PrivacyRepository) NotifiedStudents(ctx context.Context, schoolID, incidentID string) (map[string]bool, error) {
	var ids []string
	err := r.db.WithContext(ctx).Model(&model.SecurityIncidentStudent{}).
		Where("school_id = ? AND incident_id = ?", schoolID, incidentID).Pluck("student_user_id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("PrivacyRepository.NotifiedStudents: %w", err)
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// CountNotified returns how many students' families were told.
func (r *PrivacyRepository) CountNotified(ctx context.Context, schoolID, incidentID string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.SecurityIncidentStudent{}).
		Where("school_id = ? AND incident_id = ?", schoolID, incidentID).Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("PrivacyRepository.CountNotified: %w", err)
	}
	return n, nil
}

// RecordNotified stores which students' families were told, and marks the
// incident, in one transaction.
func (r *PrivacyRepository) RecordNotified(ctx context.Context, i *model.SecurityIncident, rows []model.SecurityIncidentStudent) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(rows) > 0 {
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
				return err
			}
		}
		return tx.Model(&model.SecurityIncident{}).Where("school_id = ? AND id = ?", i.SchoolID, i.ID).
			Updates(map[string]interface{}{"families_notified_at": i.FamiliesNotifiedAt, "updated_at": i.UpdatedAt}).Error
	})
	if err != nil {
		return fmt.Errorf("PrivacyRepository.RecordNotified: %w", err)
	}
	return nil
}

// CurrentStudentIDs returns the school's students who have not left, for
// an incident that affects everyone; with classIDs, only those divisions.
func (r *PrivacyRepository) CurrentStudentIDs(ctx context.Context, schoolID string, classIDs []string) ([]string, error) {
	q := r.db.WithContext(ctx).Table("students s").Joins("JOIN users u ON u.id = s.user_id").
		Where("s.school_id = ? AND u.left_on IS NULL AND u.deleted_at IS NULL", schoolID)
	if len(classIDs) > 0 {
		q = q.Where("s.class_id IN ?", classIDs)
	}
	var ids []string
	if err := q.Order("s.user_id").Pluck("s.user_id", &ids).Error; err != nil {
		return nil, fmt.Errorf("PrivacyRepository.CurrentStudentIDs: %w", err)
	}
	return ids, nil
}

// StudentsInSchool returns those of ids that are students of the school.
func (r *PrivacyRepository) StudentsInSchool(ctx context.Context, schoolID string, ids []string) (map[string]bool, error) {
	var found []string
	if len(ids) > 0 {
		err := r.db.WithContext(ctx).Model(&model.Student{}).Where("school_id = ? AND user_id IN ?", schoolID, ids).
			Pluck("user_id", &found).Error
		if err != nil {
			return nil, fmt.Errorf("PrivacyRepository.StudentsInSchool: %w", err)
		}
	}
	out := make(map[string]bool, len(found))
	for _, id := range found {
		out[id] = true
	}
	return out, nil
}

// SchoolName returns the school's name.
func (r *PrivacyRepository) SchoolName(ctx context.Context, schoolID string) (string, error) {
	var names []string
	err := r.db.WithContext(ctx).Model(&model.School{}).Where("id = ?", schoolID).Pluck("name", &names).Error
	if err != nil {
		return "", fmt.Errorf("PrivacyRepository.SchoolName: %w", err)
	}
	if len(names) == 0 {
		return "", nil
	}
	return names[0], nil
}
