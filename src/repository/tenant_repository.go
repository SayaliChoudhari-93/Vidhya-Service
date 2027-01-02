package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"vidhya-service/src/model"
)

// Resource identifies a tenant-owned table for ownership checks. Only the
// constants below can be used, so table/column names are never built from
// user input (no SQL injection surface).
type Resource string

// Tenant-owned resources that can be referenced by ID in a request.
const (
	ResStudent      Resource = "student"
	ResTeacher      Resource = "teacher"
	ResParent       Resource = "parent"
	ResUser         Resource = "user"
	ResClass        Resource = "class"
	ResSubject      Resource = "subject"
	ResClassSubject Resource = "class_subject"
	ResAttendance   Resource = "attendance"
	ResExam         Resource = "exam"
	ResFeeItem      Resource = "fee_item"
	ResAcademicYear Resource = "academic_year"
	ResActivity     Resource = "activity"
	ResMeeting      Resource = "meeting"
	// ResNotification is a user's in-app notification. own() proves only
	// that it is of the school; services/meeting then refuses another
	// person's notification (404).
	ResNotification Resource = "notification"
	// ResComplaint is a complaint-box entry.
	ResComplaint Resource = "complaint"
	// ResComplaintMeeting is a meeting set up from a complaint.
	ResComplaintMeeting Resource = "complaint_meeting"
	// ResEmergency is an emergency raised with the emergency button.
	ResEmergency Resource = "emergency"
	// ResSyllabus is a standard's syllabus.
	ResSyllabus Resource = "syllabus"
	// ResLearningEnrolment is a student's enrolment in a premium course.
	ResLearningEnrolment Resource = "learning_enrolment"
	// ResLearningCertificate is a course completion certificate.
	ResLearningCertificate Resource = "learning_certificate"
	// ResFamilyConcern is a parent-school thread about a child.
	ResFamilyConcern Resource = "family_concern"
	// ResPackageOrder is a school's order for the Premium package.
	ResPackageOrder Resource = "premium_package_order"
)

// TenantRepository answers "does record X belong to school S?" - the check
// every handler must perform for each ID it receives in a path or body
// before acting on it (prevents cross-school IDOR).
type TenantRepository struct {
	db *gorm.DB
}

// NewTenantRepository creates a TenantRepository.
func NewTenantRepository(db *gorm.DB) *TenantRepository {
	return &TenantRepository{db: db}
}

// BelongsToSchool reports whether the record of the given kind and ID is
// owned by schoolID.
func (r *TenantRepository) BelongsToSchool(ctx context.Context, res Resource, id, schoolID string) (bool, error) {
	if id == "" || schoolID == "" {
		return false, nil
	}
	q := r.db.WithContext(ctx)
	var count int64
	var err error
	switch res {
	case ResStudent:
		err = q.Table("students s").Joins("JOIN users u ON u.id = s.user_id").
			Where("s.user_id = ? AND s.school_id = ? AND u.role = ?", id, schoolID, model.RoleStudent).Count(&count).Error
	case ResTeacher:
		err = q.Model(&model.User{}).Where("id = ? AND school_id = ? AND role = ?", id, schoolID, model.RoleTeacher).Count(&count).Error
	case ResParent:
		err = q.Model(&model.User{}).Where("id = ? AND school_id = ? AND role = ?", id, schoolID, model.RoleParent).Count(&count).Error
	case ResUser:
		err = q.Model(&model.User{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResClass:
		err = q.Model(&model.Class{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResSubject:
		err = q.Model(&model.Subject{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResClassSubject:
		err = q.Table("class_subjects cs").Joins("JOIN classes c ON c.id = cs.class_id").
			Where("cs.id = ? AND c.school_id = ?", id, schoolID).Count(&count).Error
	case ResAttendance:
		err = q.Model(&model.Attendance{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResExam:
		err = q.Model(&model.Exam{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResFeeItem:
		err = q.Model(&model.FeeItem{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResAcademicYear:
		err = q.Model(&model.AcademicYear{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResActivity:
		err = q.Model(&model.Activity{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResMeeting:
		err = q.Model(&model.Meeting{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResFamilyConcern:
		err = q.Model(&model.FamilyConcern{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResComplaintMeeting:
		err = q.Model(&model.ComplaintMeeting{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResSyllabus:
		err = q.Model(&model.Syllabus{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResLearningEnrolment:
		err = q.Model(&model.LearningEnrolment{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResLearningCertificate:
		err = q.Model(&model.LearningCertificate{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResEmergency:
		err = q.Model(&model.Emergency{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResComplaint:
		err = q.Model(&model.Complaint{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResPackageOrder:
		err = q.Model(&model.PackageOrder{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	case ResNotification:
		err = q.Model(&model.UserNotification{}).Where("id = ? AND school_id = ?", id, schoolID).Count(&count).Error
	default:
		return false, fmt.Errorf("TenantRepository.BelongsToSchool: unknown resource %q", res)
	}
	if err != nil {
		return false, fmt.Errorf("TenantRepository.BelongsToSchool(%s): %w", res, err)
	}
	return count > 0, nil
}

// TeacherTeachesClass reports whether a teacher is the class teacher of, or
// assigned a subject in, the given class.
func (r *TenantRepository) TeacherTeachesClass(ctx context.Context, teacherID, classID string) (bool, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.Class{}).
		Where("id = ? AND class_teacher_id = ?", classID, teacherID).Count(&count).Error; err != nil {
		return false, fmt.Errorf("TenantRepository.TeacherTeachesClass: %w", err)
	}
	if count > 0 {
		return true, nil
	}
	if err := r.db.WithContext(ctx).Model(&model.ClassSubject{}).
		Where("class_id = ? AND teacher_id = ?", classID, teacherID).Count(&count).Error; err != nil {
		return false, fmt.Errorf("TenantRepository.TeacherTeachesClass: %w", err)
	}
	return count > 0, nil
}

// TaughtClassIDs returns the divisions (class rows) a teacher is allocated
// to: those they are class teacher of and those they teach a subject in.
func (r *TenantRepository) TaughtClassIDs(ctx context.Context, teacherID string) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).Raw(`SELECT id FROM classes WHERE class_teacher_id = ?
		UNION SELECT class_id FROM class_subjects WHERE teacher_id = ?`, teacherID, teacherID).Scan(&ids).Error
	if err != nil {
		return nil, fmt.Errorf("TenantRepository.TaughtClassIDs: %w", err)
	}
	return ids, nil
}

// ClassTeacherOf returns the divisions the teacher is class teacher of.
func (r *TenantRepository) ClassTeacherOf(ctx context.Context, teacherID string) ([]string, error) {
	var ids []string
	if err := r.db.WithContext(ctx).Model(&model.Class{}).Where("class_teacher_id = ?", teacherID).Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("TenantRepository.ClassTeacherOf: %w", err)
	}
	return ids, nil
}

// TeacherTeachesStudent reports whether the student's current division is
// one the teacher is allocated to.
func (r *TenantRepository) TeacherTeachesStudent(ctx context.Context, teacherID, studentID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Raw(`SELECT COUNT(*) FROM students s
		WHERE s.user_id = ? AND s.class_id IS NOT NULL AND (
		  EXISTS (SELECT 1 FROM classes c WHERE c.id = s.class_id AND c.class_teacher_id = ?)
		  OR EXISTS (SELECT 1 FROM class_subjects cs WHERE cs.class_id = s.class_id AND cs.teacher_id = ?))`,
		studentID, teacherID, teacherID).Scan(&n).Error
	if err != nil {
		return false, fmt.Errorf("TenantRepository.TeacherTeachesStudent: %w", err)
	}
	return n > 0, nil
}

// StudentsInClass counts how many of the given students are currently in
// the division.
func (r *TenantRepository) StudentsInClass(ctx context.Context, classID string, studentIDs []string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.Student{}).
		Where("class_id = ? AND user_id IN ?", classID, studentIDs).Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("TenantRepository.StudentsInClass: %w", err)
	}
	return n, nil
}

// ClassOfAttendance returns the class ID of an attendance row.
func (r *TenantRepository) ClassOfAttendance(ctx context.Context, attendanceID string) (string, error) {
	var a model.Attendance
	if err := r.db.WithContext(ctx).Select("class_id").First(&a, "id = ?", attendanceID).Error; err != nil {
		return "", fmt.Errorf("TenantRepository.ClassOfAttendance: %w", err)
	}
	return a.ClassID, nil
}

// ClassOfExam returns the class ID of an exam.
func (r *TenantRepository) ClassOfExam(ctx context.Context, examID string) (string, error) {
	var e model.Exam
	if err := r.db.WithContext(ctx).Select("class_id").First(&e, "id = ?", examID).Error; err != nil {
		return "", fmt.Errorf("TenantRepository.ClassOfExam: %w", err)
	}
	return e.ClassID, nil
}

// ClassOfStudent returns the class ID a student is enrolled in ("" if none).
func (r *TenantRepository) ClassOfStudent(ctx context.Context, studentID string) (string, error) {
	var s model.Student
	if err := r.db.WithContext(ctx).Select("class_id").First(&s, "user_id = ?", studentID).Error; err != nil {
		return "", fmt.Errorf("TenantRepository.ClassOfStudent: %w", err)
	}
	if s.ClassID == nil {
		return "", nil
	}
	return *s.ClassID, nil
}
