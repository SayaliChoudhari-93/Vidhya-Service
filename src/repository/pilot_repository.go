package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"vidhya-service/src/model"
)

// PilotRepository persists pilot-phase academic and operations tables.
type PilotRepository struct {
	db *gorm.DB
}

// NewPilotRepository creates a PilotRepository.
func NewPilotRepository(db *gorm.DB) *PilotRepository {
	return &PilotRepository{db: db}
}

// --- academic years ---

func (r *PilotRepository) CreateAcademicYear(ctx context.Context, y *model.AcademicYear) error {
	if err := r.db.WithContext(ctx).Create(y).Error; err != nil {
		return fmt.Errorf("PilotRepository.CreateAcademicYear: %w", err)
	}
	return nil
}

func (r *PilotRepository) ListAcademicYears(ctx context.Context, schoolID string) ([]model.AcademicYear, error) {
	var rows []model.AcademicYear
	err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).Order("start_date DESC").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListAcademicYears: %w", err)
	}
	return rows, nil
}

func (r *PilotRepository) GetAcademicYear(ctx context.Context, id string) (*model.AcademicYear, error) {
	var y model.AcademicYear
	if err := r.db.WithContext(ctx).First(&y, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("PilotRepository.GetAcademicYear: %w", err)
	}
	return &y, nil
}

func (r *PilotRepository) ClearCurrentYear(ctx context.Context, schoolID string) error {
	if err := r.db.WithContext(ctx).Model(&model.AcademicYear{}).
		Where("school_id = ?", schoolID).Update("is_current", false).Error; err != nil {
		return fmt.Errorf("PilotRepository.ClearCurrentYear: %w", err)
	}
	return nil
}

func (r *PilotRepository) SetCurrentYear(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Model(&model.AcademicYear{}).
		Where("id = ?", id).Update("is_current", true).Error; err != nil {
		return fmt.Errorf("PilotRepository.SetCurrentYear: %w", err)
	}
	return nil
}

// --- terms ---

func (r *PilotRepository) CreateTerm(ctx context.Context, t *model.Term) error {
	if err := r.db.WithContext(ctx).Create(t).Error; err != nil {
		return fmt.Errorf("PilotRepository.CreateTerm: %w", err)
	}
	return nil
}

func (r *PilotRepository) ListTerms(ctx context.Context, academicYearID string) ([]model.Term, error) {
	var rows []model.Term
	err := r.db.WithContext(ctx).Where("academic_year_id = ?", academicYearID).Order("start_date").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListTerms: %w", err)
	}
	return rows, nil
}

// --- holidays ---

func (r *PilotRepository) CreateHoliday(ctx context.Context, h *model.Holiday) error {
	if err := r.db.WithContext(ctx).Create(h).Error; err != nil {
		return fmt.Errorf("PilotRepository.CreateHoliday: %w", err)
	}
	return nil
}

func (r *PilotRepository) ListHolidays(ctx context.Context, schoolID string) ([]model.Holiday, error) {
	var rows []model.Holiday
	err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).Order("date").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListHolidays: %w", err)
	}
	return rows, nil
}

// --- timetable ---

func (r *PilotRepository) UpsertTimetableSlot(ctx context.Context, slot *model.TimetableSlot) error {
	if err := r.db.WithContext(ctx).Save(slot).Error; err != nil {
		return fmt.Errorf("PilotRepository.UpsertTimetableSlot: %w", err)
	}
	return nil
}

func (r *PilotRepository) ListTimetableByClass(ctx context.Context, classID string) ([]model.TimetableSlot, error) {
	var rows []model.TimetableSlot
	err := r.db.WithContext(ctx).Where("class_id = ?", classID).
		Order("day_of_week, period_number").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListTimetableByClass: %w", err)
	}
	return rows, nil
}

func (r *PilotRepository) DeleteTimetableSlot(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.TimetableSlot{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("PilotRepository.DeleteTimetableSlot: %w", err)
	}
	return nil
}

// --- homework ---

func (r *PilotRepository) CreateHomework(ctx context.Context, h *model.Homework) error {
	if err := r.db.WithContext(ctx).Create(h).Error; err != nil {
		return fmt.Errorf("PilotRepository.CreateHomework: %w", err)
	}
	return nil
}

func (r *PilotRepository) ListHomeworkByClass(ctx context.Context, classID string, limit, offset int) ([]model.Homework, error) {
	var rows []model.Homework
	err := r.db.WithContext(ctx).Where("class_id = ?", classID).
		Order("due_date DESC").Limit(limit).Offset(offset).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListHomeworkByClass: %w", err)
	}
	return rows, nil
}

// --- leave ---

func (r *PilotRepository) CreateLeaveRequest(ctx context.Context, lr *model.LeaveRequest) error {
	if err := r.db.WithContext(ctx).Create(lr).Error; err != nil {
		return fmt.Errorf("PilotRepository.CreateLeaveRequest: %w", err)
	}
	return nil
}

func (r *PilotRepository) ListLeaveRequests(ctx context.Context, schoolID string, status *model.LeaveStatus, limit, offset int) ([]model.LeaveRequest, error) {
	var rows []model.LeaveRequest
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if status != nil {
		q = q.Where("status = ?", *status)
	}
	err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListLeaveRequests: %w", err)
	}
	return rows, nil
}

func (r *PilotRepository) UpdateLeaveStatus(ctx context.Context, id string, status model.LeaveStatus, reviewedBy string) error {
	updates := map[string]interface{}{"status": status, "reviewed_by": reviewedBy}
	if err := r.db.WithContext(ctx).Model(&model.LeaveRequest{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return fmt.Errorf("PilotRepository.UpdateLeaveStatus: %w", err)
	}
	return nil
}

// ListClassLeave lists the leave requests of students now in divisions
// whose class teacher is teacherID: the class teacher's approvals.
func (r *PilotRepository) ListClassLeave(ctx context.Context, schoolID, teacherID string, status *model.LeaveStatus, limit, offset int) ([]model.LeaveRequest, error) {
	var rows []model.LeaveRequest
	q := r.db.WithContext(ctx).Table("leave_requests lr").Select("lr.*").
		Joins("JOIN students s ON s.user_id = lr.user_id AND s.school_id = lr.school_id").
		Joins("JOIN classes c ON c.id = s.class_id AND c.school_id = s.school_id").
		Where("lr.school_id = ? AND lr.user_type = ? AND c.class_teacher_id = ?", schoolID, string(model.RoleStudent), teacherID)
	if status != nil {
		q = q.Where("lr.status = ?", *status)
	}
	if err := q.Order("lr.created_at DESC").Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("PilotRepository.ListClassLeave: %w", err)
	}
	return rows, nil
}

// IsClassTeacherOfStudent reports whether teacherID is the class teacher of
// the student's current division in the school.
func (r *PilotRepository) IsClassTeacherOfStudent(ctx context.Context, schoolID, teacherID, studentID string) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Table("students s").
		Joins("JOIN classes c ON c.id = s.class_id AND c.school_id = s.school_id").
		Where("s.school_id = ? AND s.user_id = ? AND c.class_teacher_id = ?", schoolID, studentID, teacherID).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("PilotRepository.IsClassTeacherOfStudent: %w", err)
	}
	return n > 0, nil
}

// ApplyStudentLeave writes a reviewed student leave into the attendance
// register, one whole-day row per school day (not Sundays or holidays).
// Approved: a day with no mark, or marked ABSENT, becomes LEAVE; a day the
// student was marked present, late or half day keeps that mark (they came).
// Taken back (approved, then rejected): LEAVE rows up to today go back to
// ABSENT, later ones are removed so the day can be marked as usual.
func (r *PilotRepository) ApplyStudentLeave(ctx context.Context, lr *model.LeaveRequest, approved bool, reviewerID string, today time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var st model.Student
		if err := tx.Where("user_id = ? AND school_id = ?", lr.UserID, lr.SchoolID).First(&st).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return fmt.Errorf("PilotRepository.ApplyStudentLeave: %w", err)
		}
		var hols []model.Holiday
		if err := tx.Where("school_id = ? AND date >= ? AND date <= ?", lr.SchoolID, lr.FromDate, lr.ToDate).Find(&hols).Error; err != nil {
			return fmt.Errorf("PilotRepository.ApplyStudentLeave: %w", err)
		}
		off := map[string]bool{}
		for _, h := range hols {
			off[h.Date.Format("2006-01-02")] = true
		}
		from := time.Date(lr.FromDate.Year(), lr.FromDate.Month(), lr.FromDate.Day(), 0, 0, 0, 0, time.UTC)
		to := time.Date(lr.ToDate.Year(), lr.ToDate.Month(), lr.ToDate.Day(), 0, 0, 0, 0, time.UTC)
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if d.Weekday() == time.Sunday || off[d.Format("2006-01-02")] {
				continue
			}
			var row model.Attendance
			err := tx.Where("student_id = ? AND date = ? AND subject_id IS NULL", lr.UserID, d).First(&row).Error
			found := err == nil
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("PilotRepository.ApplyStudentLeave: %w", err)
			}
			switch {
			case approved && !found:
				if st.ClassID == nil {
					continue
				}
				row = model.Attendance{ID: uuid.NewString(), SchoolID: lr.SchoolID, StudentID: lr.UserID, ClassID: *st.ClassID,
					Date: d, Status: model.AttendanceLeave, MarkedBy: reviewerID, Remarks: "Approved leave"}
				if err := tx.Create(&row).Error; err != nil {
					return fmt.Errorf("PilotRepository.ApplyStudentLeave: %w", err)
				}
			case approved && row.Status == model.AttendanceAbsent:
				if err := tx.Model(&row).Updates(map[string]interface{}{"status": model.AttendanceLeave, "marked_by": reviewerID, "remarks": "Approved leave"}).Error; err != nil {
					return fmt.Errorf("PilotRepository.ApplyStudentLeave: %w", err)
				}
			case !approved && found && row.Status == model.AttendanceLeave:
				var err error
				if d.After(today) {
					err = tx.Delete(&row).Error
				} else {
					err = tx.Model(&row).Updates(map[string]interface{}{"status": model.AttendanceAbsent, "marked_by": reviewerID, "remarks": "Leave not approved"}).Error
				}
				if err != nil {
					return fmt.Errorf("PilotRepository.ApplyStudentLeave: %w", err)
				}
			}
		}
		return nil
	})
}

func (r *PilotRepository) GetLeaveRequest(ctx context.Context, id string) (*model.LeaveRequest, error) {
	var lr model.LeaveRequest
	if err := r.db.WithContext(ctx).First(&lr, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("PilotRepository.GetLeaveRequest: %w", err)
	}
	return &lr, nil
}

// --- announcements ---

func (r *PilotRepository) CreateAnnouncement(ctx context.Context, a *model.Announcement) error {
	if err := r.db.WithContext(ctx).Create(a).Error; err != nil {
		return fmt.Errorf("PilotRepository.CreateAnnouncement: %w", err)
	}
	return nil
}

// School-wide announcements (no class) are always included; division
// announcements only for divisions in the scope.
func (r *PilotRepository) ListAnnouncements(ctx context.Context, schoolID string, classID *string, scope DivisionScope, limit, offset int) ([]model.Announcement, error) {
	var rows []model.Announcement
	q := r.db.WithContext(ctx).Where("school_id = ?", schoolID)
	if classID != nil {
		q = q.Where("(class_id IS NULL AND grade_level IS NULL) OR class_id = ? OR grade_level = (SELECT grade_level FROM classes WHERE id = ?)", *classID, *classID)
	}
	if !scope.All {
		if len(scope.ClassIDs) == 0 {
			q = q.Where("class_id IS NULL AND grade_level IS NULL")
		} else {
			q = q.Where("(class_id IS NULL AND grade_level IS NULL) OR class_id IN ? OR grade_level IN (SELECT grade_level FROM classes WHERE id IN ? AND grade_level IS NOT NULL)",
				scope.ClassIDs, scope.ClassIDs)
		}
	}
	err := q.Order("published_at DESC").Limit(limit).Offset(offset).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListAnnouncements: %w", err)
	}
	return rows, nil
}

// GradeHasDivisions reports whether the school has a division of the
// standard.
func (r *PilotRepository) GradeHasDivisions(ctx context.Context, schoolID string, gradeLevel int) (bool, error) {
	var n int64
	if err := r.db.WithContext(ctx).Model(&model.Class{}).Where("school_id = ? AND grade_level = ?", schoolID, gradeLevel).
		Count(&n).Error; err != nil {
		return false, fmt.Errorf("PilotRepository.GradeHasDivisions: %w", err)
	}
	return n > 0, nil
}

// --- teacher attendance ---

// UpsertTeacherAttendance records a teacher's status for a day. Marking
// the same teacher and day again (a correction, or the head of department
// after the principal) replaces the status; the row keeps its ID.
func (r *PilotRepository) UpsertTeacherAttendance(ctx context.Context, ta *model.TeacherAttendance) error {
	db := r.db.WithContext(ctx)
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "teacher_user_id"}, {Name: "date"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "marked_by"}),
	}).Create(ta).Error; err != nil {
		return fmt.Errorf("PilotRepository.UpsertTeacherAttendance: %w", err)
	}
	var saved model.TeacherAttendance
	if err := db.Where("teacher_user_id = ? AND date = ?", ta.TeacherUserID, ta.Date).First(&saved).Error; err != nil {
		return fmt.Errorf("PilotRepository.UpsertTeacherAttendance: reload: %w", err)
	}
	*ta = saved
	return nil
}

// ListTeacherAttendance returns rows with from <= date < until.
func (r *PilotRepository) ListTeacherAttendance(ctx context.Context, schoolID string, from, until time.Time) ([]model.TeacherAttendance, error) {
	var rows []model.TeacherAttendance
	err := r.db.WithContext(ctx).Where("school_id = ? AND date >= ? AND date < ?", schoolID, from, until).
		Order("date, teacher_user_id").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListTeacherAttendance: %w", err)
	}
	return rows, nil
}

// --- grading bands ---

func (r *PilotRepository) CreateGradingBand(ctx context.Context, b *model.GradingBand) error {
	if err := r.db.WithContext(ctx).Create(b).Error; err != nil {
		return fmt.Errorf("PilotRepository.CreateGradingBand: %w", err)
	}
	return nil
}

func (r *PilotRepository) ListGradingBands(ctx context.Context, schoolID string) ([]model.GradingBand, error) {
	var rows []model.GradingBand
	err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).Order("sort_order").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListGradingBands: %w", err)
	}
	return rows, nil
}

func (r *PilotRepository) GetGradingBand(ctx context.Context, id string) (*model.GradingBand, error) {
	var b model.GradingBand
	if err := r.db.WithContext(ctx).First(&b, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("PilotRepository.GetGradingBand: %w", err)
	}
	return &b, nil
}

func (r *PilotRepository) UpdateGradingBand(ctx context.Context, b *model.GradingBand) error {
	if err := r.db.WithContext(ctx).Model(&model.GradingBand{}).Where("id = ?", b.ID).Updates(b).Error; err != nil {
		return fmt.Errorf("PilotRepository.UpdateGradingBand: %w", err)
	}
	return nil
}

func (r *PilotRepository) DeleteGradingBand(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.GradingBand{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("PilotRepository.DeleteGradingBand: %w", err)
	}
	return nil
}

// --- promotions ---

func (r *PilotRepository) CreatePromotion(ctx context.Context, p *model.ClassPromotion) error {
	if err := r.db.WithContext(ctx).Create(p).Error; err != nil {
		return fmt.Errorf("PilotRepository.CreatePromotion: %w", err)
	}
	return nil
}

func (r *PilotRepository) ListPromotions(ctx context.Context, schoolID string, limit, offset int) ([]model.ClassPromotion, error) {
	var rows []model.ClassPromotion
	err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).
		Order("promoted_at DESC").Limit(limit).Offset(offset).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListPromotions: %w", err)
	}
	return rows, nil
}

// --- fees ---

func (r *PilotRepository) CreateFeeItem(ctx context.Context, f *model.FeeItem) error {
	if err := r.db.WithContext(ctx).Create(f).Error; err != nil {
		return fmt.Errorf("PilotRepository.CreateFeeItem: %w", err)
	}
	return nil
}

func (r *PilotRepository) ListFeeItems(ctx context.Context, schoolID string) ([]model.FeeItem, error) {
	var rows []model.FeeItem
	err := r.db.WithContext(ctx).Where("school_id = ?", schoolID).Order("name").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListFeeItems: %w", err)
	}
	return rows, nil
}

func (r *PilotRepository) CreateStudentFee(ctx context.Context, sf *model.StudentFee) error {
	if err := r.db.WithContext(ctx).Create(sf).Error; err != nil {
		return fmt.Errorf("PilotRepository.CreateStudentFee: %w", err)
	}
	return nil
}

func (r *PilotRepository) GetStudentFee(ctx context.Context, id string) (*model.StudentFee, error) {
	var sf model.StudentFee
	if err := r.db.WithContext(ctx).First(&sf, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("PilotRepository.GetStudentFee: %w", err)
	}
	return &sf, nil
}

func (r *PilotRepository) UpdateStudentFee(ctx context.Context, sf *model.StudentFee) error {
	if err := r.db.WithContext(ctx).Model(&model.StudentFee{}).Where("id = ?", sf.ID).Updates(sf).Error; err != nil {
		return fmt.Errorf("PilotRepository.UpdateStudentFee: %w", err)
	}
	return nil
}

func (r *PilotRepository) ListStudentFees(ctx context.Context, studentUserID string) ([]model.StudentFee, error) {
	var rows []model.StudentFee
	err := r.db.WithContext(ctx).Where("student_user_id = ?", studentUserID).Order("created_at DESC").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListStudentFees: %w", err)
	}
	return rows, nil
}

// --- consent ---

func (r *PilotRepository) UpsertConsent(ctx context.Context, c *model.ConsentRecord) error {
	if err := r.db.WithContext(ctx).Save(c).Error; err != nil {
		return fmt.Errorf("PilotRepository.UpsertConsent: %w", err)
	}
	return nil
}

func (r *PilotRepository) GetConsent(ctx context.Context, studentUserID, consentType string) (*model.ConsentRecord, error) {
	var c model.ConsentRecord
	err := r.db.WithContext(ctx).First(&c, "student_user_id = ? AND consent_type = ?", studentUserID, consentType).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.GetConsent: %w", err)
	}
	return &c, nil
}

// StudentWithoutConsent is a current student with no granted consent of a
// type.
type StudentWithoutConsent struct {
	UserID          string  `json:"userId"`
	FirstName       string  `json:"firstName"`
	LastName        string  `json:"lastName"`
	AdmissionNumber string  `json:"admissionNumber"`
	ClassID         *string `json:"classId,omitempty"`
}

// StudentsWithoutConsent lists the school's current students (not left)
// with no granted consent of consentType, by name.
func (r *PilotRepository) StudentsWithoutConsent(ctx context.Context, schoolID, consentType string) ([]StudentWithoutConsent, error) {
	var rows []StudentWithoutConsent
	err := r.db.WithContext(ctx).Table("students s").
		Select("s.user_id, u.first_name, u.last_name, s.admission_number, s.class_id").
		Joins("JOIN users u ON u.id = s.user_id").
		Where("s.school_id = ? AND u.left_on IS NULL AND u.deleted_at IS NULL", schoolID).
		Where("NOT EXISTS (SELECT 1 FROM consent_records c WHERE c.student_user_id = s.user_id AND c.school_id = s.school_id "+
			"AND c.consent_type = ? AND c.granted = ?)", consentType, true).
		Order("u.first_name, u.last_name, s.user_id").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.StudentsWithoutConsent: %w", err)
	}
	return rows, nil
}

func (r *PilotRepository) ListConsents(ctx context.Context, studentUserID string) ([]model.ConsentRecord, error) {
	var rows []model.ConsentRecord
	err := r.db.WithContext(ctx).Where("student_user_id = ?", studentUserID).Order("consent_type").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.ListConsents: %w", err)
	}
	return rows, nil
}

func (r *PilotRepository) DeleteConsent(ctx context.Context, id string) error {
	if err := r.db.WithContext(ctx).Delete(&model.ConsentRecord{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("PilotRepository.DeleteConsent: %w", err)
	}
	return nil
}

// --- retention policy ---

func (r *PilotRepository) GetRetentionPolicy(ctx context.Context, schoolID string) (*model.DataRetentionPolicy, error) {
	var p model.DataRetentionPolicy
	err := r.db.WithContext(ctx).First(&p, "school_id = ?", schoolID).Error
	if err != nil {
		return nil, fmt.Errorf("PilotRepository.GetRetentionPolicy: %w", err)
	}
	return &p, nil
}

func (r *PilotRepository) UpsertRetentionPolicy(ctx context.Context, p *model.DataRetentionPolicy) error {
	if err := r.db.WithContext(ctx).Save(p).Error; err != nil {
		return fmt.Errorf("PilotRepository.UpsertRetentionPolicy: %w", err)
	}
	return nil
}

// --- analytics counts ---

func (r *PilotRepository) CountStudents(ctx context.Context, schoolID string) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.Student{}).Where("school_id = ?", schoolID).Count(&count).Error
	return count, err
}

func (r *PilotRepository) CountTeachers(ctx context.Context, schoolID string) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.Teacher{}).Where("school_id = ?", schoolID).Count(&count).Error
	return count, err
}

func (r *PilotRepository) CountClasses(ctx context.Context, schoolID string) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Table("classes").Where("school_id = ?", schoolID).Count(&count).Error
	return count, err
}

func (r *PilotRepository) CountPendingLeave(ctx context.Context, schoolID string) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.LeaveRequest{}).
		Where("school_id = ? AND status = ?", schoolID, model.LeavePending).Count(&count).Error
	return count, err
}

// TrusteeTotals are the school-wide figures of the dashboard that go beyond
// plain counts. All aggregates: no row names a child.
type TrusteeTotals struct {
	PresentDays, MarkedDays     int64
	Collected30d, CollectedEver float64
	UpcomingMeetings            int64
}

// Totals computes TrusteeTotals as of now.
func (r *PilotRepository) Totals(ctx context.Context, schoolID string, now time.Time) (TrusteeTotals, error) {
	var t TrusteeTotals
	db := r.db.WithContext(ctx)
	since := now.AddDate(0, 0, -30)
	if err := db.Model(&model.Attendance{}).Where("school_id = ? AND date >= ?", schoolID, since).Count(&t.MarkedDays).Error; err != nil {
		return t, fmt.Errorf("PilotRepository.Totals: %w", err)
	}
	if err := db.Model(&model.Attendance{}).Where("school_id = ? AND date >= ? AND status IN ?", schoolID, since,
		[]model.AttendanceStatus{model.AttendancePresent, model.AttendanceLate}).Count(&t.PresentDays).Error; err != nil {
		return t, fmt.Errorf("PilotRepository.Totals: %w", err)
	}
	sum := func(where string, args ...interface{}) (float64, error) {
		var v *float64
		err := db.Model(&model.FeePayment{}).Select("SUM(amount)").Where(where, args...).Scan(&v).Error
		if v == nil {
			return 0, err
		}
		return *v, err
	}
	var err error
	if t.CollectedEver, err = sum("school_id = ? AND status = ?", schoolID, model.PaymentSuccess); err != nil {
		return t, fmt.Errorf("PilotRepository.Totals: %w", err)
	}
	if t.Collected30d, err = sum("school_id = ? AND status = ? AND paid_on >= ?", schoolID, model.PaymentSuccess, since); err != nil {
		return t, fmt.Errorf("PilotRepository.Totals: %w", err)
	}
	if err := db.Model(&model.Meeting{}).Where("school_id = ? AND status = ? AND starts_at > ?",
		schoolID, model.MeetingScheduled, now).Count(&t.UpcomingMeetings).Error; err != nil {
		return t, fmt.Errorf("PilotRepository.Totals: %w", err)
	}
	return t, nil
}

// ListAnnouncementRecipients returns the distinct emails of active users who
// should receive an announcement: everyone in the school, or - for a class
// announcement - the class's students, their linked parents, the class
// teacher and subject teachers. Also returns the school's name.
func (r *PilotRepository) ListAnnouncementRecipients(ctx context.Context, schoolID string, classID *string, gradeLevel *int) ([]string, string, error) {
	var sch model.School
	if err := r.db.WithContext(ctx).Select("name").First(&sch, "id = ?", schoolID).Error; err != nil {
		return nil, "", fmt.Errorf("PilotRepository.ListAnnouncementRecipients: school: %w", err)
	}
	q := r.db.WithContext(ctx).Model(&model.User{}).Distinct("email").
		Where("school_id = ? AND is_active = ?", schoolID, true)
	var classes *gorm.DB
	switch {
	case classID != nil && *classID != "":
		classes = r.db.Model(&model.Class{}).Select("id").Where("id = ? AND school_id = ?", *classID, schoolID)
	case gradeLevel != nil:
		classes = r.db.Model(&model.Class{}).Select("id").Where("grade_level = ? AND school_id = ?", *gradeLevel, schoolID)
	}
	if classes != nil {
		students := r.db.Model(&model.Student{}).Select("user_id").Where("class_id IN (?)", classes)
		// A parent barred from a child (court order) gets no class notices through that child.
		parents := r.db.Model(&model.ParentStudent{}).Select("parent_user_id").Where("student_user_id IN (?)", students).
			Where("NOT EXISTS (SELECT 1 FROM parent_access_blocks b WHERE b.parent_user_id = parent_students.parent_user_id " +
				"AND b.student_user_id = parent_students.student_user_id AND b.lifted_at IS NULL)")
		classTeacher := r.db.Model(&model.Class{}).Select("class_teacher_id").Where("id IN (?) AND class_teacher_id IS NOT NULL", classes)
		subjectTeachers := r.db.Model(&model.ClassSubject{}).Select("teacher_id").Where("class_id IN (?) AND teacher_id IS NOT NULL", classes)
		q = q.Where("id IN (?) OR id IN (?) OR id IN (?) OR id IN (?)", students, parents, classTeacher, subjectTeachers)
	}
	var emails []string
	if err := q.Pluck("email", &emails).Error; err != nil {
		return nil, "", fmt.Errorf("PilotRepository.ListAnnouncementRecipients: %w", err)
	}
	return emails, sch.Name, nil
}
