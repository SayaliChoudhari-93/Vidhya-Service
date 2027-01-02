package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"vidhya-service/src/model"
)

// LearningRepository stores syllabi, courses, videos, enrolments and
// progress. School scoping is applied by the service, which passes the
// school ID into every query.
type LearningRepository struct{ db *gorm.DB }

// NewLearningRepository builds one.
func NewLearningRepository(db *gorm.DB) *LearningRepository { return &LearningRepository{db: db} }

// ---------------------------------------------------------------- people ---

// Learner is a student with the standard (grade level) and division they
// study in.
type Learner struct {
	UserID     string
	ClassID    *string
	GradeLevel *int
}

// LearnerOf returns an active student of the school with their standard.
func (r *LearningRepository) LearnerOf(ctx context.Context, schoolID, studentID string) (*Learner, error) {
	var out []Learner
	err := r.db.WithContext(ctx).Table("students s").
		Select("s.user_id, s.class_id, c.grade_level").
		Joins("JOIN users u ON u.id = s.user_id AND u.school_id = s.school_id AND u.is_active = ?", true).
		Joins("LEFT JOIN classes c ON c.id = s.class_id AND c.school_id = s.school_id").
		Where("s.school_id = ? AND s.user_id = ?", schoolID, studentID).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.LearnerOf: %w", err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return &out[0], nil
}

// ChildrenOf returns the parent's children (not blocked by a court order)
// with their standards.
func (r *LearningRepository) ChildrenOf(ctx context.Context, schoolID, parentID string) ([]Learner, error) {
	var out []Learner
	err := r.db.WithContext(ctx).Table("parent_students ps").
		Select("s.user_id, s.class_id, c.grade_level").
		Joins("JOIN students s ON s.user_id = ps.student_user_id AND s.school_id = ps.school_id").
		Joins("JOIN users u ON u.id = s.user_id AND u.is_active = ?", true).
		Joins("LEFT JOIN classes c ON c.id = s.class_id AND c.school_id = s.school_id").
		Where("ps.school_id = ? AND ps.parent_user_id = ?", schoolID, parentID).
		Where("NOT EXISTS (SELECT 1 FROM parent_access_blocks b WHERE b.parent_user_id = ps.parent_user_id " +
			"AND b.student_user_id = ps.student_user_id AND b.lifted_at IS NULL)").
		Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.ChildrenOf: %w", err)
	}
	return out, nil
}

// ClassTeacherGrades returns the standards of the divisions the teacher is
// class teacher of.
func (r *LearningRepository) ClassTeacherGrades(ctx context.Context, schoolID, teacherID string) ([]int, error) {
	var out []int
	err := r.db.WithContext(ctx).Model(&model.Class{}).Distinct("grade_level").
		Where("school_id = ? AND class_teacher_id = ? AND grade_level IS NOT NULL", schoolID, teacherID).Pluck("grade_level", &out).Error
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.ClassTeacherGrades: %w", err)
	}
	return out, nil
}

// IsClassTeacherOf reports whether the teacher is class teacher of the
// student's division.
func (r *LearningRepository) IsClassTeacherOf(ctx context.Context, schoolID, teacherID, studentID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Table("students s").Joins("JOIN classes c ON c.id = s.class_id").
		Where("s.school_id = ? AND s.user_id = ? AND c.class_teacher_id = ?", schoolID, studentID, teacherID).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("LearningRepository.IsClassTeacherOf: %w", err)
	}
	return n > 0, nil
}

// Deciders returns who decides a student's enrolment: the school's active
// principals and the class teacher of the student's division.
func (r *LearningRepository) Deciders(ctx context.Context, schoolID, studentID string) ([]Recipient, error) {
	var out []Recipient
	err := r.db.WithContext(ctx).Model(&model.User{}).Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND is_active = ? AND role = ?", schoolID, true, model.RolePrincipal).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.Deciders: %w", err)
	}
	var ct []Recipient
	err = r.db.WithContext(ctx).Table("students s").Select("u.id AS user_id, u.first_name, u.email, u.role").
		Joins("JOIN classes c ON c.id = s.class_id").
		Joins("JOIN users u ON u.id = c.class_teacher_id AND u.is_active = ?", true).
		Where("s.school_id = ? AND s.user_id = ?", schoolID, studentID).Scan(&ct).Error
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.Deciders: class teacher: %w", err)
	}
	return append(out, ct...), nil
}

// Recipient returns one active user of the school as a recipient.
func (r *LearningRepository) Recipient(ctx context.Context, schoolID, userID string) (*Recipient, error) {
	var out []Recipient
	err := r.db.WithContext(ctx).Model(&model.User{}).Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND id = ? AND is_active = ?", schoolID, userID, true).Scan(&out).Error
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return &out[0], nil
}

// ActiveUser returns a user's role if the account is active and belongs to
// the school; ok is false otherwise.
func (r *LearningRepository) ActiveUser(ctx context.Context, schoolID, userID string) (model.Role, bool, error) {
	var u model.User
	err := r.db.WithContext(ctx).Select("id, role, is_active, school_id").Where("id = ?", userID).Limit(1).Find(&u).Error
	if err != nil {
		return "", false, fmt.Errorf("LearningRepository.ActiveUser: %w", err)
	}
	if u.ID == "" || !u.IsActive {
		return "", false, nil
	}
	if u.Role != model.RoleAdmin && (u.SchoolID == nil || *u.SchoolID != schoolID) {
		return "", false, nil
	}
	return u.Role, true, nil
}

// Names maps user IDs to names (any school: platform courses are made by
// the admin).
func (r *LearningRepository) Names(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct{ ID, FirstName, LastName string }
	if err := r.db.WithContext(ctx).Model(&model.User{}).Select("id, first_name, last_name").Where("id IN ?", ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.Names: %w", err)
	}
	for _, p := range rows {
		out[p.ID] = strings.TrimSpace(p.FirstName + " " + p.LastName)
	}
	return out, nil
}

// SubjectNames maps subject IDs of the school to names.
func (r *LearningRepository) SubjectNames(ctx context.Context, schoolID string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct{ ID, Name string }
	if err := r.db.WithContext(ctx).Table("subjects").Select("id, name").Where("school_id = ? AND id IN ?", schoolID, ids).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.SubjectNames: %w", err)
	}
	for _, s := range rows {
		out[s.ID] = s.Name
	}
	return out, nil
}

// SubjectInSchool reports whether a subject belongs to the school.
func (r *LearningRepository) SubjectInSchool(ctx context.Context, schoolID, subjectID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Table("subjects").Where("school_id = ? AND id = ?", schoolID, subjectID).Count(&n).Error
	return n > 0, err
}

// --------------------------------------------------------------- syllabi ---

// SyllabusFilter narrows a list of syllabi. Grades nil means every grade.
type SyllabusFilter struct {
	Grades       []int
	AllGrades    bool
	AcademicYear string
}

// ListSyllabi lists a school's syllabi.
func (r *LearningRepository) ListSyllabi(ctx context.Context, schoolID string, f SyllabusFilter) ([]model.Syllabus, error) {
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if !f.AllGrades {
		if len(f.Grades) == 0 {
			return []model.Syllabus{}, nil
		}
		q = q.Where("grade_level IN ?", f.Grades)
	}
	if f.AcademicYear != "" {
		q = q.Where("academic_year = ?", f.AcademicYear)
	}
	var out []model.Syllabus
	if err := q.Order("grade_level, title, id").Limit(500).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.ListSyllabi: %w", err)
	}
	return out, nil
}

// Syllabus loads one of the school's syllabi.
func (r *LearningRepository) Syllabus(ctx context.Context, schoolID, id string) (*model.Syllabus, error) {
	var s model.Syllabus
	if err := r.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).First(&s).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

// SaveSyllabus creates or updates a syllabus.
func (r *LearningRepository) SaveSyllabus(ctx context.Context, s *model.Syllabus) error {
	if err := r.db.WithContext(ctx).Save(s).Error; err != nil {
		return fmt.Errorf("LearningRepository.SaveSyllabus: %w", err)
	}
	return nil
}

// DeleteSyllabus removes one of the school's syllabi.
func (r *LearningRepository) DeleteSyllabus(ctx context.Context, schoolID, id string) error {
	if err := r.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&model.Syllabus{}).Error; err != nil {
		return fmt.Errorf("LearningRepository.DeleteSyllabus: %w", err)
	}
	return nil
}

// --------------------------------------------------------------- courses ---

// CourseFilter selects the courses a viewer may list. SchoolID "" with
// PlatformOnly lists only platform courses.
type CourseFilter struct {
	SchoolID     string
	PlatformOnly bool
	WithPlatform bool // add the platform's published courses
	Statuses     []string
	OrOwnDrafts  string // a teacher also sees drafts they made
	MaxGrade     *int   // courses with a standard only up to this one
	AllGrades    bool
	Kind         string
	GradeLevel   *int
}

// ListCourses lists courses for a filter, newest first.
func (r *LearningRepository) ListCourses(ctx context.Context, f CourseFilter) ([]model.LearningCourse, error) {
	q := r.db.WithContext(ctx).Model(&model.LearningCourse{})
	school := r.db.Where("school_id = ?", f.SchoolID)
	if len(f.Statuses) > 0 {
		if f.OrOwnDrafts != "" {
			school = school.Where(r.db.Where("status IN ?", f.Statuses).Or("created_by = ? AND status = ?", f.OrOwnDrafts, model.CourseDraft))
		} else {
			school = school.Where("status IN ?", f.Statuses)
		}
	}
	if !f.AllGrades {
		if f.MaxGrade == nil {
			school = school.Where("kind = ?", model.CourseGeneral)
		} else {
			school = school.Where(r.db.Where("kind = ?", model.CourseGeneral).Or("grade_level <= ?", *f.MaxGrade))
		}
	}
	platform := r.db.Where("school_id IS NULL")
	if f.WithPlatform {
		platform = platform.Where("status = ?", model.CoursePublished)
	}
	switch {
	case f.PlatformOnly:
		q = q.Where("school_id IS NULL")
	case f.WithPlatform:
		q = q.Where(r.db.Where(school).Or(platform))
	default:
		q = q.Where(school)
	}
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	if f.GradeLevel != nil { // the courses tagged with this standard
		g := *f.GradeLevel
		q = q.Where(r.db.Where("grade_tags LIKE ?", fmt.Sprintf("%%,%d,%%", g)).Or("grade_tags IS NULL AND grade_level = ?", g))
	}
	var out []model.LearningCourse
	if err := q.Order("kind, grade_level, title, id").Limit(500).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.ListCourses: %w", err)
	}
	return out, nil
}

// Course loads a course by ID (school or platform: the service checks).
func (r *LearningRepository) Course(ctx context.Context, id string) (*model.LearningCourse, error) {
	var c model.LearningCourse
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// SaveCourse creates or updates a course.
func (r *LearningRepository) SaveCourse(ctx context.Context, c *model.LearningCourse) error {
	if err := r.db.WithContext(ctx).Save(c).Error; err != nil {
		return fmt.Errorf("LearningRepository.SaveCourse: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------- videos ---

// Videos lists a course's videos in order.
func (r *LearningRepository) Videos(ctx context.Context, courseIDs []string) ([]model.LearningVideo, error) {
	var out []model.LearningVideo
	if len(courseIDs) == 0 {
		return out, nil
	}
	if err := r.db.WithContext(ctx).Where("course_id IN ?", courseIDs).Order("course_id, position, created_at, id").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.Videos: %w", err)
	}
	return out, nil
}

// Video loads a video.
func (r *LearningRepository) Video(ctx context.Context, id string) (*model.LearningVideo, error) {
	var v model.LearningVideo
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&v).Error; err != nil {
		return nil, err
	}
	return &v, nil
}

// SaveVideo creates or updates a video.
func (r *LearningRepository) SaveVideo(ctx context.Context, v *model.LearningVideo) error {
	if err := r.db.WithContext(ctx).Save(v).Error; err != nil {
		return fmt.Errorf("LearningRepository.SaveVideo: %w", err)
	}
	return nil
}

// DeleteVideo removes a video (its progress goes with it).
func (r *LearningRepository) DeleteVideo(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("video_id = ?", id).Delete(&model.LearningProgress{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&model.LearningVideo{}).Error
	})
}

// NextPosition returns the position after the course's last video.
func (r *LearningRepository) NextPosition(ctx context.Context, courseID string) (int, error) {
	var max *int
	err := r.db.WithContext(ctx).Model(&model.LearningVideo{}).Select("MAX(position)").Where("course_id = ?", courseID).Scan(&max).Error
	if err != nil || max == nil {
		return 1, err
	}
	return *max + 1, nil
}

// ------------------------------------------------------------ enrolments ---

// Enrolments of students for courses; studentIDs nil means any student of
// the school.
func (r *LearningRepository) Enrolments(ctx context.Context, schoolID string, studentIDs []string, courseIDs []string, status string) ([]model.LearningEnrolment, error) {
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if studentIDs != nil {
		if len(studentIDs) == 0 {
			return []model.LearningEnrolment{}, nil
		}
		q = q.Where("student_id IN ?", studentIDs)
	}
	if courseIDs != nil {
		if len(courseIDs) == 0 {
			return []model.LearningEnrolment{}, nil
		}
		q = q.Where("course_id IN ?", courseIDs)
	}
	switch status {
	case "":
	case "PAYMENT_DUE": // approved, fee not yet paid
		q = q.Where("status = ? AND amount_paise > 0 AND paid_at IS NULL", model.EnrolmentApproved)
	case "PAID":
		q = q.Where("status = ? AND paid_at IS NOT NULL", model.EnrolmentApproved)
	default:
		q = q.Where("status = ?", status)
	}
	var out []model.LearningEnrolment
	if err := q.Order("created_at DESC, id").Limit(500).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.Enrolments: %w", err)
	}
	return out, nil
}

// StudentsOfClassTeacher returns the students in the divisions the teacher
// is class teacher of.
func (r *LearningRepository) StudentsOfClassTeacher(ctx context.Context, schoolID, teacherID string) ([]string, error) {
	var out []string
	err := r.db.WithContext(ctx).Table("students s").Joins("JOIN classes c ON c.id = s.class_id").
		Where("s.school_id = ? AND c.class_teacher_id = ?", schoolID, teacherID).Pluck("s.user_id", &out).Error
	return out, err
}

// Enrolment loads one of the school's enrolments.
func (r *LearningRepository) Enrolment(ctx context.Context, schoolID, id string) (*model.LearningEnrolment, error) {
	var e model.LearningEnrolment
	if err := r.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).First(&e).Error; err != nil {
		return nil, err
	}
	return &e, nil
}

// EnrolmentOf returns the student's enrolment for a course, or nil.
func (r *LearningRepository) EnrolmentOf(ctx context.Context, schoolID, courseID, studentID string) (*model.LearningEnrolment, error) {
	var out []model.LearningEnrolment
	if err := r.db.WithContext(ctx).Where("school_id = ? AND course_id = ? AND student_id = ?", schoolID, courseID, studentID).
		Limit(1).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.EnrolmentOf: %w", err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return &out[0], nil
}

// SaveEnrolment creates or updates an enrolment.
func (r *LearningRepository) SaveEnrolment(ctx context.Context, e *model.LearningEnrolment) error {
	if err := r.db.WithContext(ctx).Save(e).Error; err != nil {
		return fmt.Errorf("LearningRepository.SaveEnrolment: %w", err)
	}
	return nil
}

// -------------------------------------------------------------- progress ---

// Progress returns a student's progress on videos.
func (r *LearningRepository) Progress(ctx context.Context, schoolID, studentID string, videoIDs []string) (map[string]model.LearningProgress, error) {
	out := map[string]model.LearningProgress{}
	if len(videoIDs) == 0 {
		return out, nil
	}
	var rows []model.LearningProgress
	if err := r.db.WithContext(ctx).Where("school_id = ? AND student_id = ? AND video_id IN ?", schoolID, studentID, videoIDs).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.Progress: %w", err)
	}
	for _, p := range rows {
		out[p.VideoID] = p
	}
	return out, nil
}

// SaveProgress records a position; completion, once set, stays.
func (r *LearningRepository) SaveProgress(ctx context.Context, p *model.LearningProgress) error {
	p.UpdatedAt = time.Now().UTC()
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "video_id"}, {Name: "student_id"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"position_seconds": p.PositionSeconds,
			"completed_at":     gorm.Expr("COALESCE(learning_progress.completed_at, ?)", p.CompletedAt),
			"updated_at":       p.UpdatedAt,
		}),
	}).Create(p).Error
	if err != nil {
		return fmt.Errorf("LearningRepository.SaveProgress: %w", err)
	}
	return nil
}

// ---------------------------------------------------------- certificates ---

// CertificateOf is a student's certificate for a course, or nil.
func (r *LearningRepository) CertificateOf(ctx context.Context, schoolID, courseID, studentID string) (*model.LearningCertificate, error) {
	var out []model.LearningCertificate
	if err := r.db.WithContext(ctx).Where("school_id = ? AND course_id = ? AND student_id = ?", schoolID, courseID, studentID).Limit(1).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.CertificateOf: %w", err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return &out[0], nil
}

// SaveCertificate stores a new certificate; a second one for the same
// course and student is ignored (the first stays).
func (r *LearningRepository) SaveCertificate(ctx context.Context, c *model.LearningCertificate) error {
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(c).Error; err != nil {
		return fmt.Errorf("LearningRepository.SaveCertificate: %w", err)
	}
	return nil
}

// Certificates lists the certificates of students of a school (all of
// them when studentIDs is nil), newest first.
func (r *LearningRepository) Certificates(ctx context.Context, schoolID string, studentIDs []string) ([]model.LearningCertificate, error) {
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if studentIDs != nil {
		if len(studentIDs) == 0 {
			return []model.LearningCertificate{}, nil
		}
		q = q.Where("student_id IN ?", studentIDs)
	}
	var out []model.LearningCertificate
	if err := q.Order("completed_at DESC, id").Limit(1000).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.Certificates: %w", err)
	}
	return out, nil
}

// Certificate is one certificate of a school.
func (r *LearningRepository) Certificate(ctx context.Context, schoolID, id string) (*model.LearningCertificate, error) {
	var c model.LearningCertificate
	if err := r.db.WithContext(ctx).Where("id = ? AND school_id = ?", id, schoolID).First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// SchoolName is the school's name, for a certificate.
func (r *LearningRepository) SchoolName(ctx context.Context, schoolID string) (string, error) {
	var names []string
	if err := r.db.WithContext(ctx).Model(&model.School{}).Where("id = ?", schoolID).Limit(1).Pluck("name", &names).Error; err != nil {
		return "", fmt.Errorf("LearningRepository.SchoolName: %w", err)
	}
	if len(names) == 0 {
		return "", nil
	}
	return names[0], nil
}

// ParentsOf returns a student's active parents (linked or on the student
// record), leaving out a parent barred by a court order.
func (r *LearningRepository) ParentsOf(ctx context.Context, schoolID, studentID string) ([]Recipient, error) {
	linked := r.db.Model(&model.ParentStudent{}).Select("parent_user_id").Where("student_user_id = ?", studentID).
		Where("NOT EXISTS (SELECT 1 FROM parent_access_blocks b WHERE b.parent_user_id = parent_students.parent_user_id " +
			"AND b.student_user_id = parent_students.student_user_id AND b.lifted_at IS NULL)")
	direct := r.db.Model(&model.Student{}).Select("parent_id").Where("user_id = ? AND school_id = ? AND parent_id IS NOT NULL", studentID, schoolID).
		Where("NOT EXISTS (SELECT 1 FROM parent_access_blocks b WHERE b.parent_user_id = students.parent_id AND b.student_user_id = students.user_id AND b.lifted_at IS NULL)")
	var out []Recipient
	err := r.db.WithContext(ctx).Model(&model.User{}).Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND is_active = ? AND role = ?", schoolID, true, model.RoleParent).
		Where("id IN (?) OR id IN (?)", linked, direct).Order("id").Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.ParentsOf: %w", err)
	}
	return out, nil
}

// ---------------------------------------------- premium and Premium Pro ---

// PremiumPackage is a school's Premium package, or nil when it never had one.
func (r *LearningRepository) PremiumPackage(ctx context.Context, schoolID string) (*model.PremiumPackage, error) {
	if schoolID == "" {
		return nil, nil
	}
	var p model.PremiumPackage
	err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.PremiumPackage: %w", err)
	}
	return &p, nil
}

// SavePremiumPackage writes a school's package.
func (r *LearningRepository) SavePremiumPackage(ctx context.Context, p *model.PremiumPackage) error {
	if err := r.db.WithContext(ctx).Save(p).Error; err != nil {
		return fmt.Errorf("LearningRepository.SavePremiumPackage: %w", err)
	}
	return nil
}

// PremiumPackages is every school's package, by school.
func (r *LearningRepository) PremiumPackages(ctx context.Context) (map[string]model.PremiumPackage, error) {
	var rows []model.PremiumPackage
	if err := r.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.PremiumPackages: %w", err)
	}
	out := make(map[string]model.PremiumPackage, len(rows))
	for _, p := range rows {
		out[p.SchoolID] = p
	}
	return out, nil
}

// SchoolRef is a school's id and name.
type SchoolRef struct {
	ID   string
	Name string
}

// SchoolNames lists every school by name.
func (r *LearningRepository) SchoolNames(ctx context.Context) ([]SchoolRef, error) {
	var out []SchoolRef
	if err := r.db.WithContext(ctx).Model(&model.School{}).Select("id, name").Order("name, id").Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.SchoolNames: %w", err)
	}
	return out, nil
}

// ProFilter selects Premium Pro enrolments.
type ProFilter struct {
	SchoolID   string
	StudentIDs []string
	CourseIDs  []string
	Status     string
}

// ProEnrolments lists Premium Pro enrolments, newest change first.
func (r *LearningRepository) ProEnrolments(ctx context.Context, f ProFilter) ([]model.ProEnrolment, error) {
	q := r.db.WithContext(ctx).Model(&model.ProEnrolment{})
	if f.SchoolID != "" {
		q = q.Where("school_id = ?", f.SchoolID)
	}
	if f.StudentIDs != nil {
		if len(f.StudentIDs) == 0 {
			return []model.ProEnrolment{}, nil
		}
		q = q.Where("student_id IN ?", f.StudentIDs)
	}
	if f.CourseIDs != nil {
		if len(f.CourseIDs) == 0 {
			return []model.ProEnrolment{}, nil
		}
		q = q.Where("course_id IN ?", f.CourseIDs)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	var out []model.ProEnrolment
	if err := q.Order("updated_at DESC, id").Limit(1000).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.ProEnrolments: %w", err)
	}
	return out, nil
}

// ProEnrolment loads one Premium Pro enrolment.
func (r *LearningRepository) ProEnrolment(ctx context.Context, id string) (*model.ProEnrolment, error) {
	var e model.ProEnrolment
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&e).Error; err != nil {
		return nil, err
	}
	return &e, nil
}

// ProEnrolmentOf is a student's enrolment in a course, or nil.
func (r *LearningRepository) ProEnrolmentOf(ctx context.Context, courseID, studentID string) (*model.ProEnrolment, error) {
	var e model.ProEnrolment
	err := r.db.WithContext(ctx).Where("course_id = ? AND student_id = ?", courseID, studentID).First(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.ProEnrolmentOf: %w", err)
	}
	return &e, nil
}

// SaveProEnrolment writes a Premium Pro enrolment.
func (r *LearningRepository) SaveProEnrolment(ctx context.Context, e *model.ProEnrolment) error {
	if err := r.db.WithContext(ctx).Save(e).Error; err != nil {
		return fmt.Errorf("LearningRepository.SaveProEnrolment: %w", err)
	}
	return nil
}

// ------------------------------------------------ Premium package orders ---

// ErrStale: the row changed since it was read (another request won).
var ErrStale = errors.New("stale")

// PackagePriceList is the platform's price list (the defaults when the
// row is missing).
func (r *LearningRepository) PackagePriceList(ctx context.Context) ([3]int, error) {
	var p model.PackagePriceList
	err := r.db.WithContext(ctx).Where("id = ?", "platform").First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.DefaultPackagePrices, nil
	}
	if err != nil {
		return [3]int{}, fmt.Errorf("LearningRepository.PackagePriceList: %w", err)
	}
	return [3]int{p.Price1Y, p.Price2Y, p.Price3Y}, nil
}

// SavePackagePriceList sets the platform's price list.
func (r *LearningRepository) SavePackagePriceList(ctx context.Context, prices [3]int, by string, at time.Time) error {
	row := &model.PackagePriceList{ID: "platform", Price1Y: prices[0], Price2Y: prices[1], Price3Y: prices[2], UpdatedBy: &by, UpdatedAt: at}
	if err := r.db.WithContext(ctx).Save(row).Error; err != nil {
		return fmt.Errorf("LearningRepository.SavePackagePriceList: %w", err)
	}
	return nil
}

// SchoolPackagePrice is a school's own prices, or nil.
func (r *LearningRepository) SchoolPackagePrice(ctx context.Context, schoolID string) (*model.SchoolPackagePrice, error) {
	var p model.SchoolPackagePrice
	err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.SchoolPackagePrice: %w", err)
	}
	return &p, nil
}

// SchoolPackagePrices is every school's own prices, by school.
func (r *LearningRepository) SchoolPackagePrices(ctx context.Context) (map[string]model.SchoolPackagePrice, error) {
	var rows []model.SchoolPackagePrice
	if err := r.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.SchoolPackagePrices: %w", err)
	}
	out := make(map[string]model.SchoolPackagePrice, len(rows))
	for _, p := range rows {
		out[p.SchoolID] = p
	}
	return out, nil
}

// SaveSchoolPackagePrice sets a school's own prices; nil removes them.
func (r *LearningRepository) SaveSchoolPackagePrice(ctx context.Context, schoolID string, p *model.SchoolPackagePrice) error {
	db := r.db.WithContext(ctx)
	var err error
	if p == nil {
		err = db.Where("school_id = ?", schoolID).Delete(&model.SchoolPackagePrice{}).Error
	} else {
		err = db.Save(p).Error
	}
	if err != nil {
		return fmt.Errorf("LearningRepository.SaveSchoolPackagePrice: %w", err)
	}
	return nil
}

// PackageOrder is one order by id.
func (r *LearningRepository) PackageOrder(ctx context.Context, id string) (*model.PackageOrder, error) {
	var o model.PackageOrder
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&o).Error; err != nil {
		return nil, err
	}
	return &o, nil
}

// PackageOrders lists orders, newest first: one school's (schoolID set)
// or every school's, optionally of one status.
func (r *LearningRepository) PackageOrders(ctx context.Context, schoolID, status string) ([]model.PackageOrder, error) {
	q := r.db.WithContext(ctx).Model(&model.PackageOrder{})
	if schoolID != "" {
		q = q.Where("school_id = ?", schoolID)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var out []model.PackageOrder
	if err := q.Order("updated_at DESC, id").Limit(1000).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("LearningRepository.PackageOrders: %w", err)
	}
	return out, nil
}

// OpenPackageOrder is the school's order waiting for payment or approval,
// or nil.
func (r *LearningRepository) OpenPackageOrder(ctx context.Context, schoolID string) (*model.PackageOrder, error) {
	var o model.PackageOrder
	err := r.db.WithContext(ctx).Where("school_id = ? AND status IN ?", schoolID,
		[]string{model.OrderAwaitingPayment, model.OrderPaymentSubmitted}).First(&o).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.OpenPackageOrder: %w", err)
	}
	return &o, nil
}

// CreatePackageOrder inserts a new order.
func (r *LearningRepository) CreatePackageOrder(ctx context.Context, o *model.PackageOrder) error {
	if err := r.db.WithContext(ctx).Create(o).Error; err != nil {
		return fmt.Errorf("LearningRepository.CreatePackageOrder: %w", err)
	}
	return nil
}

// MovePackageOrder writes o only if its stored status is still from
// (ErrStale otherwise). With pkg set (an approval) the school's package is
// written in the same transaction.
func (r *LearningRepository) MovePackageOrder(ctx context.Context, o *model.PackageOrder, from string, pkg *model.PremiumPackage) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.PackageOrder{}).Where("id = ? AND status = ?", o.ID, from).Select("*").Updates(o)
		if res.Error != nil {
			return fmt.Errorf("LearningRepository.MovePackageOrder: %w", res.Error)
		}
		if res.RowsAffected != 1 {
			return ErrStale
		}
		if pkg != nil {
			if err := tx.Save(pkg).Error; err != nil {
				return fmt.Errorf("LearningRepository.MovePackageOrder package: %w", err)
			}
		}
		return nil
	})
}

// PaymentRefUsed reports whether a payment reference was already given,
// for a Premium Pro enrolment or a Premium package order, other than the
// row exceptID.
func (r *LearningRepository) PaymentRefUsed(ctx context.Context, ref, exceptID string) (bool, error) {
	var n, m int64
	if err := r.db.WithContext(ctx).Model(&model.ProEnrolment{}).Where("payment_ref = ? AND id <> ?", ref, exceptID).Count(&n).Error; err != nil {
		return false, fmt.Errorf("LearningRepository.PaymentRefUsed: %w", err)
	}
	if err := r.db.WithContext(ctx).Model(&model.PackageOrder{}).Where("payment_ref = ? AND id <> ?", ref, exceptID).Count(&m).Error; err != nil {
		return false, fmt.Errorf("LearningRepository.PaymentRefUsed: %w", err)
	}
	return n+m > 0, nil
}

// Principals lists the school's active principals.
func (r *LearningRepository) Principals(ctx context.Context, schoolID string) ([]Recipient, error) {
	var out []Recipient
	err := r.db.WithContext(ctx).Model(&model.User{}).Select("id AS user_id, first_name, email, role").
		Where("school_id = ? AND is_active = ? AND role = ?", schoolID, true, model.RolePrincipal).Scan(&out).Error
	if err != nil {
		return nil, fmt.Errorf("LearningRepository.Principals: %w", err)
	}
	return out, nil
}
