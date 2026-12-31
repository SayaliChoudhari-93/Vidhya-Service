package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// AcademicRepository persists classes, subjects, and the class<->subject
// (with teacher) assignments.
type AcademicRepository struct {
	db *gorm.DB
}

// NewAcademicRepository creates an AcademicRepository.
func NewAcademicRepository(db *gorm.DB) *AcademicRepository {
	return &AcademicRepository{db: db}
}

// --------------------------------------------------------------- classes ---

// CreateClass inserts a new class.
func (r *AcademicRepository) CreateClass(ctx context.Context, c *model.Class) error {
	if err := r.db.WithContext(ctx).Create(c).Error; err != nil {
		return fmt.Errorf("AcademicRepository.CreateClass: %w", err)
	}
	return nil
}

// GetClassByID fetches a class by ID.
func (r *AcademicRepository) GetClassByID(ctx context.Context, id string) (*model.Class, error) {
	var c model.Class
	if err := r.db.WithContext(ctx).First(&c, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("AcademicRepository.GetClassByID: %w", err)
	}
	return &c, nil
}

// ListClassesBySchool lists classes for a school.
func (r *AcademicRepository) ListClassesBySchool(ctx context.Context, schoolID string, scope DivisionScope, limit, offset int) ([]model.Class, error) {
	var classes []model.Class
	if err := scope.apply(r.db.WithContext(ctx).Where("school_id = ?", schoolID), "id").
		Order(classOrder).Limit(limit).Offset(offset).Find(&classes).Error; err != nil {
		return nil, fmt.Errorf("AcademicRepository.ListClassesBySchool: %w", err)
	}
	return classes, nil
}

// classOrder sorts divisions by standard (numerically), then division.
// Standards with no grade level come last, by name.
const classOrder = "CASE WHEN grade_level IS NULL THEN 1 ELSE 0 END, grade_level, name, section"

// ListClassesForYear returns every division the scope allows, for one
// academic year (all years when academicYear is empty), in standard order.
func (r *AcademicRepository) ListClassesForYear(ctx context.Context, schoolID, academicYear string, scope DivisionScope) ([]model.Class, error) {
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if academicYear != "" {
		q = q.Where("academic_year = ?", academicYear)
	}
	var classes []model.Class
	if err := scope.apply(q, "id").Order(classOrder).Limit(2000).Find(&classes).Error; err != nil {
		return nil, fmt.Errorf("AcademicRepository.ListClassesForYear: %w", err)
	}
	return classes, nil
}

// CreateClasses inserts several divisions in one transaction: all or none.
func (r *AcademicRepository) CreateClasses(ctx context.Context, classes []model.Class) error {
	if err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Create(&classes).Error
	}); err != nil {
		return fmt.Errorf("AcademicRepository.CreateClasses: %w", err)
	}
	return nil
}

// ClassUsage counts what still refers to a class division.
type ClassUsage struct{ Students, Attendance, Exams, Homework int64 }

// ClassUsage counts the students and records that deleting the class
// would orphan or cascade away.
func (r *AcademicRepository) ClassUsage(ctx context.Context, classID string) (ClassUsage, error) {
	var u ClassUsage
	db := r.db.WithContext(ctx)
	for _, c := range []struct {
		table string
		n     *int64
	}{{"students", &u.Students}, {"attendance", &u.Attendance}, {"exams", &u.Exams}, {"homework", &u.Homework}} {
		if err := db.Table(c.table).Where("class_id = ?", classID).Count(c.n).Error; err != nil {
			return u, fmt.Errorf("AcademicRepository.ClassUsage %s: %w", c.table, err)
		}
	}
	return u, nil
}

// ExistsClass reports whether a class with the same name/section/academic
// year already exists in the school, optionally excluding one ID (used when
// checking on update, so a class doesn't collide with itself).
func (r *AcademicRepository) ExistsClass(ctx context.Context, schoolID, name, section, academicYear string, excludeID string) (bool, error) {
	var count int64
	q := r.db.WithContext(ctx).Model(&model.Class{}).
		Where("school_id = ? AND lower(name) = lower(?) AND lower(section) = lower(?) AND academic_year = ?",
			schoolID, name, section, academicYear)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	if err := q.Count(&count).Error; err != nil {
		return false, fmt.Errorf("AcademicRepository.ExistsClass: %w", err)
	}
	return count > 0, nil
}

// ExistsDivision reports whether the school already has that division of
// a standard (by grade level, so an older "4th standard"-A counts as 4-A)
// in the year, optionally excluding one ID.
func (r *AcademicRepository) ExistsDivision(ctx context.Context, schoolID string, level int, section, academicYear, excludeID string) (bool, error) {
	var count int64
	q := r.db.WithContext(ctx).Model(&model.Class{}).
		Where("school_id = ? AND grade_level = ? AND upper(section) = upper(?) AND academic_year = ?", schoolID, level, section, academicYear)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	if err := q.Count(&count).Error; err != nil {
		return false, fmt.Errorf("AcademicRepository.ExistsDivision: %w", err)
	}
	return count > 0, nil
}

// StudentsInClass counts the students of a division (active or not).
func (r *AcademicRepository) StudentsInClass(ctx context.Context, schoolID, classID string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.Student{}).Where("school_id = ? AND class_id = ?", schoolID, classID).Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("AcademicRepository.StudentsInClass: %w", err)
	}
	return n, nil
}

// UpdateClass persists changes to an existing class.
func (r *AcademicRepository) UpdateClass(ctx context.Context, c *model.Class) error {
	if err := r.db.WithContext(ctx).Model(&model.Class{}).Where("id = ?", c.ID).Updates(c).Error; err != nil {
		return fmt.Errorf("AcademicRepository.UpdateClass: %w", err)
	}
	return nil
}

// DeleteClass removes a class by ID.
func (r *AcademicRepository) DeleteClass(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.Class{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("AcademicRepository.DeleteClass: %w", err)
	}
	return nil
}

// -------------------------------------------------------------- subjects ---

// CreateSubject inserts a new subject.
func (r *AcademicRepository) CreateSubject(ctx context.Context, s *model.Subject) error {
	if err := r.db.WithContext(ctx).Create(s).Error; err != nil {
		return fmt.Errorf("AcademicRepository.CreateSubject: %w", err)
	}
	return nil
}

// GetSubjectByID fetches a subject by ID.
func (r *AcademicRepository) GetSubjectByID(ctx context.Context, id string) (*model.Subject, error) {
	var s model.Subject
	if err := r.db.WithContext(ctx).First(&s, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("AcademicRepository.GetSubjectByID: %w", err)
	}
	return &s, nil
}

// ListSubjectsBySchool lists subjects for a school.
func (r *AcademicRepository) ListSubjectsBySchool(ctx context.Context, schoolID string, limit, offset int) ([]model.Subject, error) {
	var subjects []model.Subject
	if err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).
		Order("name").Limit(limit).Offset(offset).Find(&subjects).Error; err != nil {
		return nil, fmt.Errorf("AcademicRepository.ListSubjectsBySchool: %w", err)
	}
	return subjects, nil
}

// ExistsSubject reports whether a subject with the same name already
// exists in the school, optionally excluding one ID (for update checks).
func (r *AcademicRepository) ExistsSubject(ctx context.Context, schoolID, name string, excludeID string) (bool, error) {
	var count int64
	q := r.db.WithContext(ctx).Model(&model.Subject{}).
		Where("school_id = ? AND lower(name) = lower(?)", schoolID, name)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	if err := q.Count(&count).Error; err != nil {
		return false, fmt.Errorf("AcademicRepository.ExistsSubject: %w", err)
	}
	return count > 0, nil
}

// UpdateSubject persists changes to an existing subject.
func (r *AcademicRepository) UpdateSubject(ctx context.Context, s *model.Subject) error {
	if err := r.db.WithContext(ctx).Model(&model.Subject{}).Where("id = ?", s.ID).Updates(s).Error; err != nil {
		return fmt.Errorf("AcademicRepository.UpdateSubject: %w", err)
	}
	return nil
}

// DeleteSubject removes a subject by ID.
func (r *AcademicRepository) DeleteSubject(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.Subject{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("AcademicRepository.DeleteSubject: %w", err)
	}
	return nil
}

// --------------------------------------------------------- class-subjects ---

// AssignSubjectToClass links a subject (and optional teacher) to a class.
func (r *AcademicRepository) AssignSubjectToClass(ctx context.Context, cs *model.ClassSubject) error {
	if err := r.db.WithContext(ctx).Create(cs).Error; err != nil {
		return fmt.Errorf("AcademicRepository.AssignSubjectToClass: %w", err)
	}
	return nil
}

// ExistsAssignment reports whether this subject is already assigned to this
// class (each subject may only be assigned to a class once - a second
// assignment would just be a duplicate row with a different teacher).
func (r *AcademicRepository) ExistsAssignment(ctx context.Context, classID, subjectID string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.ClassSubject{}).
		Where("class_id = ? AND subject_id = ?", classID, subjectID).Count(&count).Error; err != nil {
		return false, fmt.Errorf("AcademicRepository.ExistsAssignment: %w", err)
	}
	return count > 0, nil
}

// ListSubjectsForClass lists the subject assignments for a class.
func (r *AcademicRepository) ListSubjectsForClass(ctx context.Context, classID string) ([]ClassSubjectNamed, error) {
	var rows []ClassSubjectNamed
	err := r.db.WithContext(ctx).Table("class_subjects cs").
		Select("cs.*, COALESCE(s.name, '') AS subject_name, COALESCE(s.code, '') AS subject_code, "+
			"COALESCE(TRIM(u.first_name || ' ' || u.last_name), '') AS teacher_name").
		Joins("LEFT JOIN subjects s ON s.id = cs.subject_id").
		Joins("LEFT JOIN users u ON u.id = cs.teacher_id").
		Where("cs.class_id = ?", classID).Order("s.name").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("AcademicRepository.ListSubjectsForClass: %w", err)
	}
	if rows == nil {
		rows = []ClassSubjectNamed{}
	}
	return rows, nil
}

// ClassSubjectNamed is a subject of a division with the subject's and the
// teacher's names, so a list needs no second lookup.
type ClassSubjectNamed struct {
	model.ClassSubject
	SubjectName string `json:"subjectName"`
	SubjectCode string `json:"subjectCode,omitempty"`
	TeacherName string `json:"teacherName,omitempty"`
}

// RemoveSubjectFromClass unlinks a subject from a class.
func (r *AcademicRepository) RemoveSubjectFromClass(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.ClassSubject{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("AcademicRepository.RemoveSubjectFromClass: %w", err)
	}
	return nil
}
