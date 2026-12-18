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

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/student"
	"vidhya-service/src/util"
)

// TimetableSlotRequest is the payload for upserting a timetable slot.
type TimetableSlotRequest struct {
	ClassID      string  `json:"classId"`
	DayOfWeek    int     `json:"dayOfWeek"`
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
	// NotifyEmail also emails the announcement to every active member of
	// the audience (whole school, or the class's students, their parents
	// and teachers).
	NotifyEmail bool `json:"notifyEmail,omitempty"`
}

// AnnouncementResult is the published announcement plus email fan-out count.
type AnnouncementResult struct {
	model.Announcement
	EmailsQueued int `json:"emailsQueued"`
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
}

// NewService creates an operations Service.
func NewService(repo *repository.PilotRepository, studentRepo *repository.StudentRepository, studentSvc *student.Service, outbox *notify.Outbox) *Service {
	return &Service{repo: repo, studentRepo: studentRepo, studentSvc: studentSvc, outbox: outbox}
}

// UpsertTimetableSlot creates or updates a timetable slot.
func (s *Service) UpsertTimetableSlot(ctx context.Context, schoolID string, req TimetableSlotRequest) (*model.TimetableSlot, error) {
	if req.ClassID == "" || req.SubjectID == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "classId and subjectId are required")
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
	if err := s.repo.UpdateLeaveStatus(ctx, leaveID, status, reviewerID); err != nil {
		return nil, fmt.Errorf("operations.ReviewLeave: %w", err)
	}
	lr.Status = status
	reviewer := reviewerID
	lr.ReviewedBy = &reviewer
	return lr, nil
}

// PublishAnnouncement creates a school or class announcement.
func (s *Service) PublishAnnouncement(ctx context.Context, schoolID, publishedBy string, req AnnouncementRequest) (*AnnouncementResult, error) {
	if req.Title == "" || req.Body == "" {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "title and body are required")
	}
	if len(req.Title) > 200 || len(req.Body) > 10000 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "title max 200 and body max 10000 characters")
	}
	a := &model.Announcement{
		ID:          uuid.NewString(),
		SchoolID:    schoolID,
		Title:       req.Title,
		Body:        req.Body,
		ClassID:     req.ClassID,
		PublishedBy: publishedBy,
		PublishedAt: time.Now(),
	}
	if err := s.repo.CreateAnnouncement(ctx, a); err != nil {
		return nil, fmt.Errorf("operations.PublishAnnouncement: %w", err)
	}
	res := &AnnouncementResult{Announcement: *a}
	if req.NotifyEmail && s.outbox != nil {
		recipients, schoolName, err := s.repo.ListAnnouncementRecipients(ctx, schoolID, req.ClassID)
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
