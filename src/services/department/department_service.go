// Package department implements subject expertise and heads of
// department (HOD).
//
// A teacher is expert in one or more subjects; a subject's department is
// its experts. The principal appoints one expert as the subject's HOD. An
// HOD is a TEACHER with every teacher's access plus, for their own
// department only: its list of teachers, their attendance (see and mark)
// and their leave (see and approve). An HOD never acts on their own leave
// or attendance, and never on another department's teachers.
package department

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// Service manages expertise and departments.
type Service struct {
	db *gorm.DB
}

// NewService creates a Service.
func NewService(db *gorm.DB) *Service { return &Service{db: db} }

// SubjectRef names a subject.
type SubjectRef struct {
	SubjectID string `json:"subjectId"`
	Name      string `json:"name"`
	Code      string `json:"code,omitempty"`
}

// Member is a teacher of a department.
type Member struct {
	UserID         string `json:"userId"`
	Name           string `json:"name"`
	EmployeeNumber string `json:"employeeNumber,omitempty"`
	IsHOD          bool   `json:"isHod"`
}

// Department is a subject with its HOD and its teachers (the experts).
type Department struct {
	SubjectID string   `json:"subjectId"`
	Subject   string   `json:"subject"`
	Code      string   `json:"code,omitempty"`
	HOD       *Member  `json:"hod,omitempty"`
	Teachers  []Member `json:"teachers"`
}

// Expertise lists the subjects a teacher is expert in.
func (s *Service) Expertise(ctx context.Context, schoolID, teacherID string) ([]SubjectRef, error) {
	m, err := s.ExpertiseOf(ctx, schoolID, []string{teacherID})
	if err != nil {
		return nil, err
	}
	if m[teacherID] == nil {
		return []SubjectRef{}, nil
	}
	return m[teacherID], nil
}

// ExpertiseOf maps each teacher to their subjects.
func (s *Service) ExpertiseOf(ctx context.Context, schoolID string, teacherIDs []string) (map[string][]SubjectRef, error) {
	out := map[string][]SubjectRef{}
	if len(teacherIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		TeacherUserID, SubjectID, Name, Code string
	}
	if err := s.db.WithContext(ctx).Table("teacher_subjects ts").
		Select("ts.teacher_user_id, ts.subject_id, s.name, COALESCE(s.code, '') AS code").
		Joins("JOIN subjects s ON s.id = ts.subject_id").
		Where("ts.school_id = ? AND ts.teacher_user_id IN ?", schoolID, teacherIDs).
		Order("s.name").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("department.ExpertiseOf: %w", err)
	}
	for _, r := range rows {
		out[r.TeacherUserID] = append(out[r.TeacherUserID], SubjectRef{SubjectID: r.SubjectID, Name: r.Name, Code: r.Code})
	}
	return out, nil
}

// SetExpertiseRequest replaces a teacher's subjects.
type SetExpertiseRequest struct {
	SubjectIDs []string `json:"subjectIds"`
}

// SetExpertise replaces a teacher's expertise. The caller has proved the
// teacher and the subjects belong to the school. A subject the teacher
// still teaches somewhere, or heads, cannot be taken away until that
// changes.
func (s *Service) SetExpertise(ctx context.Context, schoolID, teacherID string, req SetExpertiseRequest) ([]SubjectRef, error) {
	want := map[string]bool{}
	for _, id := range req.SubjectIDs {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	if len(want) > 30 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "at most 30 subjects")
	}
	current, err := s.Expertise(ctx, schoolID, teacherID)
	if err != nil {
		return nil, err
	}
	db := s.db.WithContext(ctx)
	for _, c := range current {
		if want[c.SubjectID] {
			continue
		}
		var n int64
		if err := db.Model(&model.ClassSubject{}).Where("teacher_id = ? AND subject_id = ?", teacherID, c.SubjectID).Count(&n).Error; err != nil {
			return nil, fmt.Errorf("department.SetExpertise: %w", err)
		}
		var m int64
		if err := db.Model(&model.TimetableSlot{}).Where("teacher_id = ? AND subject_id = ?", teacherID, c.SubjectID).Count(&m).Error; err != nil {
			return nil, fmt.Errorf("department.SetExpertise: %w", err)
		}
		if n+m > 0 {
			return nil, apperrors.WithMessage(apperrors.ErrConflict,
				fmt.Sprintf("the teacher still teaches %s in a division or the timetable; give those periods to another teacher first", c.Name))
		}
		var h int64
		if err := db.Model(&model.Subject{}).Where("id = ? AND hod_teacher_id = ?", c.SubjectID, teacherID).Count(&h).Error; err != nil {
			return nil, fmt.Errorf("department.SetExpertise: %w", err)
		}
		if h > 0 {
			return nil, apperrors.WithMessage(apperrors.ErrConflict,
				fmt.Sprintf("the teacher is head of the %s department; appoint another head first", c.Name))
		}
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("teacher_user_id = ? AND school_id = ?", teacherID, schoolID).Delete(&model.TeacherSubject{}).Error; err != nil {
			return err
		}
		ids := make([]string, 0, len(want))
		for id := range want {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			if err := tx.Create(&model.TeacherSubject{TeacherUserID: teacherID, SubjectID: id, SchoolID: schoolID, CreatedAt: time.Now()}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("department.SetExpertise: %w", err)
	}
	return s.Expertise(ctx, schoolID, teacherID)
}

// SetHODRequest appoints (or, with an empty teacherId, removes) a head of
// department.
type SetHODRequest struct {
	TeacherID string `json:"teacherId"`
}

// SetHOD appoints the head of a subject's department. The caller has
// proved the subject (and teacher) belong to the school. The teacher must
// be an active teacher expert in the subject.
func (s *Service) SetHOD(ctx context.Context, schoolID, subjectID string, req SetHODRequest) (*Department, error) {
	db := s.db.WithContext(ctx)
	var hod interface{}
	if id := strings.TrimSpace(req.TeacherID); id != "" {
		var u model.User
		err := db.Where("id = ? AND school_id = ? AND role = ? AND is_active = ? AND deleted_at IS NULL", id, schoolID, model.RoleTeacher, true).First(&u).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "the head of department must be an active teacher of this school")
		}
		if err != nil {
			return nil, fmt.Errorf("department.SetHOD: %w", err)
		}
		t := id
		if err := repository.RequireExpert(ctx, s.db, &t, subjectID); err != nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "the head of department must be an expert in the subject")
		}
		hod = id
	}
	res := db.Model(&model.Subject{}).Where("id = ? AND school_id = ?", subjectID, schoolID).
		Updates(map[string]interface{}{"hod_teacher_id": hod, "updated_at": time.Now()})
	if res.Error != nil {
		return nil, fmt.Errorf("department.SetHOD: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "subject not found")
	}
	deps, err := s.Departments(ctx, schoolID, "")
	if err != nil {
		return nil, err
	}
	for i := range deps {
		if deps[i].SubjectID == subjectID {
			return &deps[i], nil
		}
	}
	return nil, apperrors.ErrNotFound
}

// Departments lists the school's subjects with their HOD and teachers.
// With headedBy, only the departments that teacher heads.
func (s *Service) Departments(ctx context.Context, schoolID, headedBy string) ([]Department, error) {
	db := s.db.WithContext(ctx)
	var subs []model.Subject
	q := db.Where("school_id = ?", schoolID)
	if headedBy != "" {
		q = q.Where("hod_teacher_id = ?", headedBy)
	}
	if err := q.Order("name").Find(&subs).Error; err != nil {
		return nil, fmt.Errorf("department.Departments: %w", err)
	}
	ids := make([]string, 0, len(subs))
	for _, sb := range subs {
		ids = append(ids, sb.ID)
	}
	members, err := s.members(ctx, schoolID, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Department, 0, len(subs))
	for _, sb := range subs {
		d := Department{SubjectID: sb.ID, Subject: sb.Name, Code: sb.Code, Teachers: []Member{}}
		for _, m := range members[sb.ID] {
			if sb.HODTeacherID != nil && *sb.HODTeacherID == m.UserID {
				m.IsHOD = true
				mm := m
				d.HOD = &mm
			}
			d.Teachers = append(d.Teachers, m)
		}
		out = append(out, d)
	}
	return out, nil
}

// members maps each subject to its active expert teachers.
func (s *Service) members(ctx context.Context, schoolID string, subjectIDs []string) (map[string][]Member, error) {
	out := map[string][]Member{}
	if len(subjectIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		SubjectID, UserID, FirstName, LastName, EmployeeNumber string
	}
	if err := s.db.WithContext(ctx).Table("teacher_subjects ts").
		Select("ts.subject_id, u.id AS user_id, u.first_name, u.last_name, COALESCE(t.employee_number, '') AS employee_number").
		Joins("JOIN users u ON u.id = ts.teacher_user_id").
		Joins("LEFT JOIN teachers t ON t.user_id = u.id").
		Where("ts.school_id = ? AND ts.subject_id IN ? AND u.is_active = ? AND u.deleted_at IS NULL AND u.role = ?", schoolID, subjectIDs, true, model.RoleTeacher).
		Order("u.first_name, u.last_name").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("department.members: %w", err)
	}
	for _, r := range rows {
		out[r.SubjectID] = append(out[r.SubjectID], Member{UserID: r.UserID,
			Name: strings.TrimSpace(r.FirstName + " " + r.LastName), EmployeeNumber: r.EmployeeNumber})
	}
	return out, nil
}

// IsHOD reports whether the teacher heads the subject's department.
func (s *Service) IsHOD(ctx context.Context, schoolID, teacherID, subjectID string) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&model.Subject{}).
		Where("id = ? AND school_id = ? AND hod_teacher_id = ?", subjectID, schoolID, teacherID).Count(&n).Error
	return n > 0, err
}

// HeadsAny reports whether the teacher heads at least one department.
func (s *Service) HeadsAny(ctx context.Context, schoolID, teacherID string) (bool, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&model.Subject{}).Where("school_id = ? AND hod_teacher_id = ?", schoolID, teacherID).Count(&n).Error
	return n > 0, err
}

// TeacherIDs lists the department's active teachers.
func (s *Service) TeacherIDs(ctx context.Context, schoolID, subjectID string) ([]string, error) {
	m, err := s.members(ctx, schoolID, []string{subjectID})
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, t := range m[subjectID] {
		ids = append(ids, t.UserID)
	}
	return ids, nil
}

// InDepartment reports whether the user is an active teacher of the
// department.
func (s *Service) InDepartment(ctx context.Context, schoolID, subjectID, userID string) (bool, error) {
	ids, err := s.TeacherIDs(ctx, schoolID, subjectID)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if id == userID {
			return true, nil
		}
	}
	return false, nil
}

// Attendance lists the department's teacher attendance between from and
// to (inclusive dates).
func (s *Service) Attendance(ctx context.Context, schoolID, subjectID string, from, to time.Time) ([]model.TeacherAttendance, error) {
	ids, err := s.TeacherIDs(ctx, schoolID, subjectID)
	if err != nil {
		return nil, err
	}
	out := []model.TeacherAttendance{}
	if len(ids) == 0 {
		return out, nil
	}
	if err := s.db.WithContext(ctx).Where("school_id = ? AND teacher_user_id IN ? AND date >= ? AND date < ?", schoolID, ids, from, to.AddDate(0, 0, 1)).
		Order("date DESC").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("department.Attendance: %w", err)
	}
	return out, nil
}

// Leave lists the department's teachers' leave requests, newest first.
func (s *Service) Leave(ctx context.Context, schoolID, subjectID string, status *model.LeaveStatus, limit, offset int) ([]model.LeaveRequest, error) {
	ids, err := s.TeacherIDs(ctx, schoolID, subjectID)
	if err != nil {
		return nil, err
	}
	out := []model.LeaveRequest{}
	if len(ids) == 0 {
		return out, nil
	}
	q := s.db.WithContext(ctx).Where("school_id = ? AND user_id IN ?", schoolID, ids)
	if status != nil {
		q = q.Where("status = ?", *status)
	}
	if err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&out).Error; err != nil {
		return nil, fmt.Errorf("department.Leave: %w", err)
	}
	return out, nil
}

// LeaveOwner returns who asked for a leave request of the school.
func (s *Service) LeaveOwner(ctx context.Context, schoolID, leaveID string) (string, error) {
	var lr model.LeaveRequest
	err := s.db.WithContext(ctx).Where("id = ? AND school_id = ?", leaveID, schoolID).First(&lr).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", apperrors.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("department.LeaveOwner: %w", err)
	}
	return lr.UserID, nil
}

// ReviewPending records a head of department's decision on a leave
// request that is still pending. A decided request (by the principal or
// another head) is never changed by a head: 409. The update is
// conditional, so a principal and a head deciding at once cannot both win.
func (s *Service) ReviewPending(ctx context.Context, schoolID, leaveID, reviewerID, status string) (*model.LeaveRequest, error) {
	st := model.LeaveStatus(status)
	if st != model.LeaveApproved && st != model.LeaveRejected {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "status must be APPROVED or REJECTED")
	}
	db := s.db.WithContext(ctx)
	res := db.Model(&model.LeaveRequest{}).
		Where("id = ? AND school_id = ? AND status = ?", leaveID, schoolID, model.LeavePending).
		Updates(map[string]interface{}{"status": st, "reviewed_by": reviewerID})
	if res.Error != nil {
		return nil, fmt.Errorf("department.ReviewPending: %w", res.Error)
	}
	var lr model.LeaveRequest
	if err := db.Where("id = ? AND school_id = ?", leaveID, schoolID).First(&lr).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("department.ReviewPending: %w", err)
	}
	if res.RowsAffected == 0 {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "this leave request is already decided; only the principal can change it")
	}
	return &lr, nil
}

// HeadOf maps each teacher to the subjects whose department they head.
func (s *Service) HeadOf(ctx context.Context, schoolID string) (map[string][]SubjectRef, error) {
	var subs []model.Subject
	if err := s.db.WithContext(ctx).Where("school_id = ? AND hod_teacher_id IS NOT NULL", schoolID).Order("name").Find(&subs).Error; err != nil {
		return nil, fmt.Errorf("department.HeadOf: %w", err)
	}
	out := map[string][]SubjectRef{}
	for _, sb := range subs {
		out[*sb.HODTeacherID] = append(out[*sb.HODTeacherID], SubjectRef{SubjectID: sb.ID, Name: sb.Name, Code: sb.Code})
	}
	return out, nil
}
