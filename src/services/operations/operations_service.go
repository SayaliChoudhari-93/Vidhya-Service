// Package operations implements timetable, homework, leave, announcements,
// teacher attendance, promotions, and bulk student import.
package operations

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"vidhya-service/src/logger"
	"vidhya-service/src/services/familynotify"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/student"
	"vidhya-service/src/util"
)

// TimetableSlotRequest is the payload for upserting a timetable slot.
type TimetableSlotRequest struct {
	ClassID      string  `json:"classId"`
	DayOfWeek    int     `json:"dayOfWeek"` // 0 = Sunday ... 6 = Saturday
	PeriodNumber int     `json:"periodNumber"`
	SubjectID    string  `json:"subjectId"`
	TeacherID    *string `json:"teacherId,omitempty"`
	StartTime    string  `json:"startTime,omitempty"`
	EndTime      string  `json:"endTime,omitempty"`
}

// HomeworkRequest is the payload for creating homework.
type HomeworkRequest struct {
	ClassID     string `json:"classId"`
	SubjectID   string `json:"subjectId"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	DueDate     string `json:"dueDate"`
}

// LeaveRequestPayload is the payload for submitting leave.
type LeaveRequestPayload struct {
	UserID   string `json:"userId"`
	UserType string `json:"userType"`
	FromDate string `json:"fromDate"`
	ToDate   string `json:"toDate"`
	Reason   string `json:"reason,omitempty"`
}

// ReviewLeaveRequest is the payload for approving/rejecting leave.
type ReviewLeaveRequest struct {
	Status string `json:"status"` // APPROVED or REJECTED
}

// AnnouncementRequest is the payload for publishing an announcement.
type AnnouncementRequest struct {
	Title   string  `json:"title"`
	Body    string  `json:"body"`
	ClassID *string `json:"classId,omitempty"`
	// GradeLevel addresses every division of a standard (e.g. 6 for 6-A to
	// 6-K). At most one of classId and gradeLevel; neither means the whole
	// school.
	GradeLevel *int `json:"gradeLevel,omitempty"`
	// NotifyEmail also emails the announcement to every active member of
	// the audience (whole school, or the class's students, their parents
	// and teachers).
	NotifyEmail bool `json:"notifyEmail,omitempty"`
}

// AnnouncementResult is the published announcement plus email fan-out count.
type AnnouncementResult struct {
	model.Announcement
	EmailsQueued int `json:"emailsQueued"`
	// ParentsNotified is how many parents got it in the app (bell).
	ParentsNotified int `json:"parentsNotified"`
}

// TeacherAttendanceRequest is the payload for marking teacher attendance.
type TeacherAttendanceRequest struct {
	TeacherUserID string `json:"teacherUserId"`
	Date          string `json:"date"`
	Status        string `json:"status"`
}

// PromotionRequest is the payload for recording a class promotion.
type PromotionRequest struct {
	StudentUserID      string  `json:"studentUserId"`
	FromClassID        *string `json:"fromClassId,omitempty"`
	ToClassID          *string `json:"toClassId,omitempty"`
	FromAcademicYearID *string `json:"fromAcademicYearId,omitempty"`
	ToAcademicYearID   *string `json:"toAcademicYearId,omitempty"`
	// Graduate moves the student out of any class (they have passed out).
	Graduate bool `json:"graduate,omitempty"`
}

// BulkImportResult summarizes a CSV student import.
type BulkImportResult struct {
	Imported int      `json:"imported"`
	Failed   int      `json:"failed"`
	Errors   []string `json:"errors,omitempty"`
}

// Service implements school operations.
type Service struct {
	repo        *repository.PilotRepository
	studentRepo *repository.StudentRepository
	studentSvc  *student.Service
	outbox      *notify.Outbox
	notices     *familynotify.Notifier // nil: no in-app notices (tests)
}

// EnableFamilyNotices puts every announcement in the bell of the parents
// it is addressed to (email stays the publisher's choice, notifyEmail).
func (s *Service) EnableFamilyNotices(n *familynotify.Notifier) { s.notices = n }

// NewService creates an operations Service.
func NewService(repo *repository.PilotRepository, studentRepo *repository.StudentRepository, studentSvc *student.Service, outbox *notify.Outbox) *Service {
	return &Service{repo: repo, studentRepo: studentRepo, studentSvc: studentSvc, outbox: outbox}
}

// UpsertTimetableSlot creates or updates a timetable slot.
func (s *Service) UpsertTimetableSlot(ctx context.Context, schoolID string, req TimetableSlotRequest) (*model.TimetableSlot, error) {
	if req.ClassID == "" || req.SubjectID == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "classId and subjectId are required")
	}
	// Checked here as well as by the database (CHECK day_of_week BETWEEN 0
	// AND 6), so every store gives the same clear 400.
	if req.DayOfWeek < 0 || req.DayOfWeek > 6 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "dayOfWeek must be 0 (Sunday) to 6 (Saturday)")
	}
	if req.PeriodNumber < 1 || req.PeriodNumber > 20 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "periodNumber must be 1 to 20")
	}
	for _, t := range []string{req.StartTime, req.EndTime} {
		if t == "" {
			continue
		}
		if _, err := time.Parse("15:04", t); err != nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "startTime and endTime must be HH:MM (24-hour)")
		}
	}
	if req.StartTime != "" && req.EndTime != "" && req.EndTime <= req.StartTime {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "endTime must be after startTime")
	}
	if err := s.repo.RequireExpert(ctx, req.TeacherID, req.SubjectID); err != nil {
		return nil, err
	}
	slot := &model.TimetableSlot{
		ID:           uuid.NewString(),
		SchoolID:     schoolID,
		ClassID:      req.ClassID,
		DayOfWeek:    req.DayOfWeek,
		PeriodNumber: req.PeriodNumber,
		SubjectID:    req.SubjectID,
		TeacherID:    req.TeacherID,
		StartTime:    req.StartTime,
		EndTime:      req.EndTime,
	}
	if err := s.repo.UpsertTimetableSlot(ctx, slot); err != nil {
		return nil, fmt.Errorf("operations.UpsertTimetableSlot: %w", err)
	}
	return slot, nil
}

// ListTimetable returns the weekly timetable for a class.
func (s *Service) ListTimetable(ctx context.Context, classID string) ([]model.TimetableSlot, error) {
	slots, err := s.repo.ListTimetableByClass(ctx, classID)
	if err != nil {
		return nil, fmt.Errorf("operations.ListTimetable: %w", err)
	}
	return slots, nil
}

// DeleteTimetableSlot removes a timetable slot.
func (s *Service) DeleteTimetableSlot(ctx context.Context, id string) error {
	return s.repo.DeleteTimetableSlot(ctx, id)
}

// CreateHomework assigns homework to a class.
func (s *Service) CreateHomework(ctx context.Context, schoolID, createdBy string, req HomeworkRequest) (*model.Homework, error) {
	if req.Title == "" || req.ClassID == "" || req.SubjectID == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "title, classId and subjectId are required")
	}
	due, err := time.Parse("2006-01-02", req.DueDate)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "dueDate must be YYYY-MM-DD")
	}
	hw := &model.Homework{
		ID:          uuid.NewString(),
		SchoolID:    schoolID,
		ClassID:     req.ClassID,
		SubjectID:   req.SubjectID,
		Title:       req.Title,
		Description: req.Description,
		DueDate:     due,
		CreatedBy:   createdBy,
	}
	if err := s.repo.CreateHomework(ctx, hw); err != nil {
		return nil, fmt.Errorf("operations.CreateHomework: %w", err)
	}
	return hw, nil
}

// ListHomework returns homework for a class.
func (s *Service) ListHomework(ctx context.Context, classID string, limit, offset int) ([]model.Homework, error) {
	return s.repo.ListHomeworkByClass(ctx, classID, limit, offset)
}

// SubmitLeave creates a leave request.
func (s *Service) SubmitLeave(ctx context.Context, schoolID string, req LeaveRequestPayload) (*model.LeaveRequest, error) {
	if req.UserID == "" || req.UserType == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "userId and userType are required")
	}
	from, err := time.Parse("2006-01-02", req.FromDate)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "fromDate must be YYYY-MM-DD")
	}
	to, err := time.Parse("2006-01-02", req.ToDate)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "toDate must be YYYY-MM-DD")
	}
	if to.Before(from) {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "toDate must not be before fromDate")
	}
	if to.Sub(from) > 366*24*time.Hour {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "a leave request may span at most one year")
	}
	if err := util.CheckLengths(util.Field{Name: "reason", Value: req.Reason, Max: 500}); err != nil {
		return nil, err
	}
	lr := &model.LeaveRequest{
		ID:       uuid.NewString(),
		SchoolID: schoolID,
		UserID:   req.UserID,
		UserType: req.UserType,
		FromDate: from,
		ToDate:   to,
		Reason:   req.Reason,
		Status:   model.LeavePending,
	}
	if err := s.repo.CreateLeaveRequest(ctx, lr); err != nil {
		return nil, fmt.Errorf("operations.SubmitLeave: %w", err)
	}
	return lr, nil
}

// ListLeave returns leave requests for a school.
func (s *Service) ListLeave(ctx context.Context, schoolID string, status *model.LeaveStatus, limit, offset int) ([]model.LeaveRequest, error) {
	return s.repo.ListLeaveRequests(ctx, schoolID, status, limit, offset)
}

// ReviewLeave approves or rejects a leave request.
func (s *Service) ReviewLeave(ctx context.Context, schoolID, leaveID, reviewerID string, req ReviewLeaveRequest) (*model.LeaveRequest, error) {
	lr, err := s.repo.GetLeaveRequest(ctx, leaveID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("operations.ReviewLeave: %w", err)
	}
	if lr.SchoolID != schoolID {
		return nil, apperrors.ErrNotFound
	}
	status := model.LeaveStatus(req.Status)
	if status != model.LeaveApproved && status != model.LeaveRejected {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "status must be APPROVED or REJECTED")
	}
	before := lr.Status
	if err := s.repo.UpdateLeaveStatus(ctx, leaveID, status, reviewerID); err != nil {
		return nil, fmt.Errorf("operations.ReviewLeave: %w", err)
	}
	// A student's approved leave shows as LEAVE in the attendance register;
	// if it is taken back, those days are absences again.
	if lr.UserType == string(model.RoleStudent) && (status == model.LeaveApproved || before == model.LeaveApproved) {
		if err := s.repo.ApplyStudentLeave(ctx, lr, status == model.LeaveApproved, reviewerID, daily.Today(time.Now())); err != nil {
			return nil, fmt.Errorf("operations.ReviewLeave: %w", err)
		}
	}
	lr.Status = status
	reviewer := reviewerID
	lr.ReviewedBy = &reviewer
	return lr, nil
}

// ListClassLeave lists the leave requests of the students in the divisions
// the teacher is class teacher of.
func (s *Service) ListClassLeave(ctx context.Context, schoolID, teacherID string, status *model.LeaveStatus, limit, offset int) ([]model.LeaveRequest, error) {
	rows, err := s.repo.ListClassLeave(ctx, schoolID, teacherID, status, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("operations.ListClassLeave: %w", err)
	}
	return rows, nil
}

// ReviewClassLeave is the class teacher's review of a student's leave: only
// a leave of a student now in one of their divisions (anything else reads
// as not found, so no one can probe other students' leave).
func (s *Service) ReviewClassLeave(ctx context.Context, schoolID, leaveID, teacherID string, req ReviewLeaveRequest) (*model.LeaveRequest, error) {
	lr, err := s.repo.GetLeaveRequest(ctx, leaveID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("operations.ReviewClassLeave: %w", err)
	}
	if lr.SchoolID != schoolID || lr.UserType != string(model.RoleStudent) {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "leave request not found")
	}
	ok, err := s.repo.IsClassTeacherOfStudent(ctx, schoolID, teacherID, lr.UserID)
	if err != nil {
		return nil, fmt.Errorf("operations.ReviewClassLeave: %w", err)
	}
	if !ok {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "leave request not found")
	}
	return s.ReviewLeave(ctx, schoolID, leaveID, teacherID, req)
}

// PublishAnnouncement creates a school or class announcement.
func (s *Service) PublishAnnouncement(ctx context.Context, schoolID, publishedBy string, req AnnouncementRequest) (*AnnouncementResult, error) {
	if req.Title == "" || req.Body == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "title and body are required")
	}
	if len(req.Title) > 200 || len(req.Body) > 10000 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "title max 200 and body max 10000 characters")
	}
	if req.ClassID != nil && *req.ClassID == "" {
		req.ClassID = nil
	}
	if req.GradeLevel != nil {
		if req.ClassID != nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "give classId or gradeLevel, not both")
		}
		ok, err := s.repo.GradeHasDivisions(ctx, schoolID, *req.GradeLevel)
		if err != nil {
			return nil, fmt.Errorf("operations.PublishAnnouncement: %w", err)
		}
		if !ok {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "this school has no division of that standard")
		}
	}
	a := &model.Announcement{
		ID:          uuid.NewString(),
		SchoolID:    schoolID,
		Title:       req.Title,
		Body:        req.Body,
		ClassID:     req.ClassID,
		GradeLevel:  req.GradeLevel,
		PublishedBy: publishedBy,
		PublishedAt: time.Now(),
	}
	if err := s.repo.CreateAnnouncement(ctx, a); err != nil {
		return nil, fmt.Errorf("operations.PublishAnnouncement: %w", err)
	}
	res := &AnnouncementResult{Announcement: *a}
	if s.notices != nil {
		n, err := s.notices.Audience(ctx, schoolID, req.ClassID, req.GradeLevel, familynotify.Notice{
			Kind: model.NotifyAnnouncement, Title: req.Title, Body: req.Body, LinkType: "ANNOUNCEMENT", LinkID: a.ID, InAppOnly: true})
		if err != nil {
			logger.Log.ErrorCtx(ctx, "ANNOUNCEMENT_NOTICE_FAILED", "announcement %s published but the parents' notices failed: %v", a.ID, err)
		}
		res.ParentsNotified = n
	}
	if req.NotifyEmail && s.outbox != nil {
		recipients, schoolName, err := s.repo.ListAnnouncementRecipients(ctx, schoolID, req.ClassID, req.GradeLevel)
		if err != nil {
			return nil, fmt.Errorf("operations.PublishAnnouncement: recipients: %w", err)
		}
		msg := notify.AnnouncementEmail(schoolName, req.Title, req.Body)
		sid := schoolID
		for _, to := range recipients {
			if err := s.outbox.EnqueueEmail(ctx, &sid, to, msg); err == nil {
				res.EmailsQueued++
			}
		}
	}
	return res, nil
}

// ListAnnouncements returns announcements for a school.
func (s *Service) ListAnnouncements(ctx context.Context, schoolID string, classID *string, scope repository.DivisionScope, limit, offset int) ([]model.Announcement, error) {
	return s.repo.ListAnnouncements(ctx, schoolID, classID, scope, limit, offset)
}

// MarkTeacherAttendance records staff attendance for a day.
func (s *Service) MarkTeacherAttendance(ctx context.Context, schoolID, markedBy string, req TeacherAttendanceRequest) (*model.TeacherAttendance, error) {
	if req.TeacherUserID == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "teacherUserId is required")
	}
	d, err := time.Parse("2006-01-02", req.Date)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "date must be YYYY-MM-DD")
	}
	ta := &model.TeacherAttendance{
		ID:            uuid.NewString(),
		SchoolID:      schoolID,
		TeacherUserID: req.TeacherUserID,
		Date:          d,
		Status:        model.TeacherAttendanceStatus(req.Status),
		MarkedBy:      &markedBy,
	}
	if err := s.repo.UpsertTeacherAttendance(ctx, ta); err != nil {
		return nil, fmt.Errorf("operations.MarkTeacherAttendance: %w", err)
	}
	return ta, nil
}

// ListTeacherAttendance returns teacher attendance in a date range.
//
// from and to are YYYY-MM-DD and inclusive. Without from, the range starts on
// the first of the current month; without to, it ends today.
func (s *Service) ListTeacherAttendance(ctx context.Context, schoolID, from, to string) ([]model.TeacherAttendance, error) {
	start, end, err := dateRange(from, to, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	return s.repo.ListTeacherAttendance(ctx, schoolID, start, end.AddDate(0, 0, 1))
}

// dateRange parses an inclusive YYYY-MM-DD range with month-to-date defaults.
func dateRange(fromStr, toStr string, now time.Time) (time.Time, time.Time, error) {
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if fromStr != "" {
		parsed, err := time.Parse("2006-01-02", fromStr)
		if err != nil {
			return from, to, apperrors.WithMessage(apperrors.ErrInvalidPayload, "from must be in YYYY-MM-DD format")
		}
		from = parsed
	}
	if toStr != "" {
		parsed, err := time.Parse("2006-01-02", toStr)
		if err != nil {
			return from, to, apperrors.WithMessage(apperrors.ErrInvalidPayload, "to must be in YYYY-MM-DD format")
		}
		to = parsed
	}
	if to.Before(from) {
		return from, to, apperrors.WithMessage(apperrors.ErrInvalidPayload, "to must not be before from")
	}
	return from, to, nil
}

// RecordPromotion moves one student to another class (or, with Graduate,
// out of any class) and records the move in the promotion history. When
// fromClassId is given it must be the student's current class, so a stale
// screen cannot move a student twice.
func (s *Service) RecordPromotion(ctx context.Context, schoolID, promotedBy string, req PromotionRequest) (*model.ClassPromotion, error) {
	if req.StudentUserID == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "studentUserId is required")
	}
	if req.ToClassID == nil && !req.Graduate {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "toClassId is required unless graduate is true")
	}
	if req.ToClassID != nil && req.Graduate {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "send toClassId or graduate, not both")
	}
	current, err := s.repo.CurrentClassOf(ctx, schoolID, req.StudentUserID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.WithMessage(apperrors.ErrNotFound, "student not found")
	}
	if err != nil {
		return nil, fmt.Errorf("operations.RecordPromotion: %w", err)
	}
	if req.FromClassID != nil && (current == nil || *current != *req.FromClassID) {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "the student is no longer in fromClassId")
	}
	if req.ToClassID != nil && current != nil && *current == *req.ToClassID {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "the student is already in toClassId")
	}
	p := model.ClassPromotion{
		ID:                 uuid.NewString(),
		SchoolID:           schoolID,
		StudentUserID:      req.StudentUserID,
		FromClassID:        current,
		ToClassID:          req.ToClassID,
		FromAcademicYearID: req.FromAcademicYearID,
		ToAcademicYearID:   req.ToAcademicYearID,
		PromotedBy:         &promotedBy,
		PromotedAt:         time.Now().UTC(),
	}
	rows := []model.ClassPromotion{p}
	if err := s.repo.ApplyPromotions(ctx, schoolID, rows, true); err != nil {
		return nil, promotionErr("operations.RecordPromotion", err)
	}
	return &rows[0], nil
}

// BulkPromotionRequest moves a whole class at year end.
type BulkPromotionRequest struct {
	FromClassID        string   `json:"fromClassId"`
	ToClassID          *string  `json:"toClassId,omitempty"`
	Graduate           bool     `json:"graduate,omitempty"`
	FromAcademicYearID *string  `json:"fromAcademicYearId,omitempty"`
	ToAcademicYearID   *string  `json:"toAcademicYearId,omitempty"`
	HoldBack           []string `json:"holdBack,omitempty"`
}

// BulkPromotionResult says who moved and who stayed back.
type BulkPromotionResult struct {
	Promoted   int      `json:"promoted"`
	HeldBack   int      `json:"heldBack"`
	StudentIDs []string `json:"studentIds"`
}

// PromoteClass moves every active student of fromClassId to toClassId (or
// out of any class when graduate is true), except the students listed in
// holdBack, who stay in their class for another year. All moves and their
// history rows are written in one transaction.
func (s *Service) PromoteClass(ctx context.Context, schoolID, promotedBy string, req BulkPromotionRequest) (*BulkPromotionResult, error) {
	if req.FromClassID == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "fromClassId is required")
	}
	if req.ToClassID == nil && !req.Graduate {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "toClassId is required unless graduate is true")
	}
	if req.ToClassID != nil && req.Graduate {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "send toClassId or graduate, not both")
	}
	if req.ToClassID != nil && *req.ToClassID == req.FromClassID {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "toClassId must differ from fromClassId")
	}
	ids, err := s.repo.ActiveStudentIDsInClass(ctx, schoolID, req.FromClassID)
	if err != nil {
		return nil, fmt.Errorf("operations.PromoteClass: %w", err)
	}
	inClass := make(map[string]bool, len(ids))
	for _, id := range ids {
		inClass[id] = true
	}
	hold := make(map[string]bool, len(req.HoldBack))
	for _, id := range req.HoldBack {
		if !inClass[id] {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "holdBack lists a student who is not an active student of fromClassId")
		}
		hold[id] = true
	}
	now := time.Now().UTC()
	from := req.FromClassID
	res := &BulkPromotionResult{HeldBack: len(hold), StudentIDs: []string{}}
	rows := make([]model.ClassPromotion, 0, len(ids))
	for _, id := range ids {
		if hold[id] {
			continue
		}
		rows = append(rows, model.ClassPromotion{
			ID: uuid.NewString(), SchoolID: schoolID, StudentUserID: id,
			FromClassID: &from, ToClassID: req.ToClassID,
			FromAcademicYearID: req.FromAcademicYearID, ToAcademicYearID: req.ToAcademicYearID,
			PromotedBy: &promotedBy, PromotedAt: now,
		})
		res.StudentIDs = append(res.StudentIDs, id)
	}
	if len(rows) == 0 {
		return res, nil
	}
	if err := s.repo.ApplyPromotions(ctx, schoolID, rows, true); err != nil {
		return nil, promotionErr("operations.PromoteClass", err)
	}
	res.Promoted = len(rows)
	return res, nil
}

// StudentMove moves one student to another division, optionally with a new
// roll number there.
type StudentMove struct {
	StudentID  string `json:"studentId"`
	ToClassID  string `json:"toClassId"`
	RollNumber string `json:"rollNumber,omitempty"`
}

// BulkMoveRequest re-divides students, e.g. 6-A to 6-D shuffled into 7-A to
// 7-E at promotion, or a mid-year rebalance.
type BulkMoveRequest struct {
	Moves              []StudentMove `json:"moves"`
	FromAcademicYearID *string       `json:"fromAcademicYearId,omitempty"`
	ToAcademicYearID   *string       `json:"toAcademicYearId,omitempty"`
}

// BulkMoveResult reports the moves made.
type BulkMoveResult struct {
	Moved int `json:"moved"`
}

// MaxBulkMoves caps one bulk move.
const MaxBulkMoves = 500

// MoveStudents applies every move or none. It refuses a student listed
// twice, a move to the student's own division, and a roll number already
// taken in the target division (by a student who stays) or given twice.
// The caller has checked that students and classes belong to the school.
func (s *Service) MoveStudents(ctx context.Context, schoolID, movedBy string, req BulkMoveRequest) (*BulkMoveResult, error) {
	if len(req.Moves) == 0 || len(req.Moves) > MaxBulkMoves {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("moves must list 1-%d students", MaxBulkMoves))
	}
	seen := map[string]bool{}
	targets := []string{}
	for i, m := range req.Moves {
		m.RollNumber = strings.TrimSpace(m.RollNumber)
		req.Moves[i] = m
		if m.StudentID == "" || m.ToClassID == "" {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("move %d: studentId and toClassId are required", i+1))
		}
		if len(m.RollNumber) > 20 {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("move %d: rollNumber is at most 20 characters", i+1))
		}
		if seen[m.StudentID] {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("move %d: student listed twice", i+1))
		}
		seen[m.StudentID] = true
		targets = append(targets, m.ToClassID)
	}
	taken, err := s.repo.RollNumbersIn(ctx, schoolID, targets)
	if err != nil {
		return nil, fmt.Errorf("operations.MoveStudents: %w", err)
	}
	given := map[string]bool{}
	now := time.Now().UTC()
	rows := make([]model.ClassPromotion, 0, len(req.Moves))
	rolls := map[string]string{}
	currents := map[string]*string{}
	divIDs := append([]string{}, targets...)
	for i, m := range req.Moves {
		current, err := s.repo.CurrentClassOf(ctx, schoolID, m.StudentID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, fmt.Sprintf("move %d: student not found", i+1))
		}
		if err != nil {
			return nil, fmt.Errorf("operations.MoveStudents: %w", err)
		}
		currents[m.StudentID] = current
		if current != nil {
			divIDs = append(divIDs, *current)
		}
	}
	divs, err := s.repo.DivisionsOf(ctx, schoolID, divIDs)
	if err != nil {
		return nil, fmt.Errorf("operations.MoveStudents: %w", err)
	}
	for i, m := range req.Moves {
		current := currents[m.StudentID]
		if current != nil && *current == m.ToClassID {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, fmt.Sprintf("move %d: the student is already in that division", i+1))
		}
		// A move is between divisions of one standard in one year (5-A to
		// 5-B). Another standard is a promotion, not a move.
		to, ok := divs[m.ToClassID]
		if !ok {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, fmt.Sprintf("move %d: division not found", i+1))
		}
		if current == nil {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
				fmt.Sprintf("move %d: the student has no division yet; set it on the student's record", i+1))
		}
		from := divs[*current]
		if from.GradeLevel == nil || to.GradeLevel == nil || *from.GradeLevel != *to.GradeLevel {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
				fmt.Sprintf("move %d: a student moves only between divisions of the same standard (from %s-%s, not to %s-%s); use promotion to change the standard",
					i+1, from.Name, from.Section, to.Name, to.Section))
		}
		if from.AcademicYear != to.AcademicYear {
			return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload,
				fmt.Sprintf("move %d: both divisions must be of the same academic year (%s, not %s)", i+1, from.AcademicYear, to.AcademicYear))
		}
		if m.RollNumber != "" {
			key := m.ToClassID + "|" + m.RollNumber
			if holder, ok := taken[m.ToClassID][m.RollNumber]; (ok && !seen[holder]) || given[key] {
				return nil, apperrors.WithMessage(apperrors.ErrConflict,
					fmt.Sprintf("move %d: roll number %s is already taken in that division", i+1, m.RollNumber))
			}
			given[key] = true
			rolls[m.StudentID] = m.RollNumber
		}
		toID := m.ToClassID
		rows = append(rows, model.ClassPromotion{
			ID: uuid.NewString(), SchoolID: schoolID, StudentUserID: m.StudentID,
			FromClassID: current, ToClassID: &toID,
			FromAcademicYearID: req.FromAcademicYearID, ToAcademicYearID: req.ToAcademicYearID,
			PromotedBy: &movedBy, PromotedAt: now,
		})
	}
	if err := s.repo.ApplyMoves(ctx, schoolID, rows, rolls); err != nil {
		return nil, promotionErr("operations.MoveStudents", err)
	}
	return &BulkMoveResult{Moved: len(rows)}, nil
}

func promotionErr(op string, err error) error {
	if errors.Is(err, repository.ErrStudentNotInSchool) {
		return apperrors.WithMessage(apperrors.ErrNotFound, "student not found")
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) || isUniqueViolation(err) {
		return apperrors.WithMessage(apperrors.ErrConflict, "the move clashes with another record; try again")
	}
	return fmt.Errorf("%s: %w", op, err)
}

func isUniqueViolation(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate key")
}

// ListPromotions returns promotion history for a school.
func (s *Service) ListPromotions(ctx context.Context, schoolID string, limit, offset int) ([]model.ClassPromotion, error) {
	return s.repo.ListPromotions(ctx, schoolID, limit, offset)
}

// BulkImportStudents imports students from a CSV with header:
// firstName,lastName,email,phone,password,admissionNumber,rollNumber,classId
func (s *Service) BulkImportStudents(ctx context.Context, schoolID string, r io.Reader) (*BulkImportResult, error) {
	reader := csv.NewReader(r)
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "invalid CSV: "+err.Error())
	}
	_ = header
	result := &BulkImportResult{}
	const maxRows = 5000
	for {
		if result.Imported+result.Failed >= maxRows {
			result.Errors = append(result.Errors, fmt.Sprintf("stopped after %d rows; split the file", maxRows))
			break
		}
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		if len(row) < 6 {
			result.Failed++
			result.Errors = append(result.Errors, "row has fewer than 6 columns")
			continue
		}
		req := student.CreateRequest{
			FirstName:       strings.TrimSpace(row[0]),
			LastName:        strings.TrimSpace(row[1]),
			Email:           strings.TrimSpace(row[2]),
			Phone:           strings.TrimSpace(row[3]),
			Password:        strings.TrimSpace(row[4]),
			AdmissionNumber: strings.TrimSpace(row[5]),
		}
		if len(row) > 6 && row[6] != "" {
			roll := strings.TrimSpace(row[6])
			req.RollNumber = roll
		}
		if len(row) > 7 && row[7] != "" {
			classID := strings.TrimSpace(row[7])
			req.ClassID = &classID
		}
		if _, err := s.studentSvc.Create(ctx, schoolID, req); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, fmt.Sprintf("%s %s: %v", req.FirstName, req.LastName, err))
			continue
		}
		result.Imported++
	}
	return result, nil
}
