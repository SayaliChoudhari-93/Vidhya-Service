// Package me answers what the signed-in user needs first: a teacher's
// classes and timetable, a parent's children at a glance, the user's own
// leave requests, and finding a student.
package me

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/fees"
)

// Service implements the "me" views.
type Service struct {
	repo   *repository.MeRepository
	people *repository.FeeRepository // student names and classes
	fees   *fees.Service
	now    func() time.Time
}

// NewService creates a me Service.
func NewService(repo *repository.MeRepository, people *repository.FeeRepository, feeSvc *fees.Service) *Service {
	return &Service{repo: repo, people: people, fees: feeSvc, now: time.Now}
}

// SetClock replaces the clock; for tests.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// SubjectRef names a subject.
type SubjectRef struct {
	SubjectID string `json:"subjectId"`
	Name      string `json:"name"`
}

// MyClass is a class the teacher teaches.
type MyClass struct {
	ClassID        string       `json:"classId"`
	Name           string       `json:"name"`
	Section        string       `json:"section"`
	IsClassTeacher bool         `json:"isClassTeacher"`
	Subjects       []SubjectRef `json:"subjects"`
}

// MyClasses lists the classes a teacher is class teacher of or teaches a
// subject in, with the subjects they teach there.
func (s *Service) MyClasses(ctx context.Context, schoolID, teacherID string) ([]MyClass, error) {
	rows, err := s.repo.TaughtClasses(ctx, schoolID, teacherID)
	if err != nil {
		return nil, err
	}
	out := []MyClass{}
	idx := map[string]int{}
	for _, r := range rows {
		i, ok := idx[r.ClassID]
		if !ok {
			i = len(out)
			idx[r.ClassID] = i
			out = append(out, MyClass{ClassID: r.ClassID, Name: r.ClassName, Section: r.Section, Subjects: []SubjectRef{}})
		}
		out[i].IsClassTeacher = out[i].IsClassTeacher || r.IsClassTeacher
		if r.SubjectID != "" {
			out[i].Subjects = append(out[i].Subjects, SubjectRef{SubjectID: r.SubjectID, Name: r.SubjectName})
		}
	}
	return out, nil
}

// MyTimetable lists a teacher's periods for the week, by day and period.
func (s *Service) MyTimetable(ctx context.Context, schoolID, teacherID string) ([]repository.MySlot, error) {
	rows, err := s.repo.TeacherTimetable(ctx, schoolID, teacherID)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []repository.MySlot{}
	}
	return rows, nil
}

// MyLeave lists leave requests for the user and, for a parent, for their
// children, newest first.
func (s *Service) MyLeave(ctx context.Context, schoolID string, claims Caller, limit, offset int) ([]model.LeaveRequest, error) {
	ids := []string{claims.UserID}
	if claims.Role == model.RoleParent {
		kids, err := s.repo.ChildIDs(ctx, schoolID, claims.UserID)
		if err != nil {
			return nil, err
		}
		ids = append(ids, kids...)
	}
	rows, err := s.repo.LeaveOf(ctx, schoolID, ids, limit, offset)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []model.LeaveRequest{}
	}
	return rows, nil
}

// Caller is who is asking.
type Caller struct {
	UserID string
	Role   model.Role
	// Divisions, when set, limits results to these divisions (custom-role
	// STAFF callers).
	Divisions *repository.DivisionScope
}

// ChildSummary is one child at a glance for a parent.
type ChildSummary struct {
	repository.StudentInfo
	// Attendance over the last 30 days.
	DaysMarked        float64   `json:"daysMarked"`
	DaysPresent       float64   `json:"daysPresent"`
	AttendancePercent *float64  `json:"attendancePercent,omitempty"`
	Fees              fees.Dues `json:"fees"`
}

// MyChildren summarises each of a parent's children: class, attendance of
// the last 30 days and fees due.
func (s *Service) MyChildren(ctx context.Context, schoolID, parentID string) ([]ChildSummary, error) {
	ids, err := s.repo.ChildIDs(ctx, schoolID, parentID)
	if err != nil {
		return nil, err
	}
	out := []ChildSummary{}
	if len(ids) == 0 {
		return out, nil
	}
	info, err := s.people.StudentsInfo(ctx, schoolID, ids)
	if err != nil {
		return nil, err
	}
	today := s.now()
	att, err := s.repo.AttendanceCounts(ctx, schoolID, ids, today.AddDate(0, 0, -30), today)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		c := ChildSummary{StudentInfo: info[id]}
		c.UserID = id
		a := att[id]
		c.DaysMarked, c.DaysPresent = a[0], a[1]
		if a[0] > 0 {
			p := math.Round(a[1]/a[0]*1000) / 10
			c.AttendancePercent = &p
		}
		d, err := s.fees.StudentDues(ctx, schoolID, id, today)
		if err != nil {
			return nil, fmt.Errorf("me.MyChildren: %w", err)
		}
		c.Fees = *d
		out = append(out, c)
	}
	return out, nil
}

// SearchStudents finds students by name, admission number or roll number.
// A teacher finds only students of the classes they teach.
func (s *Service) SearchStudents(ctx context.Context, schoolID, q string, caller Caller) ([]repository.StudentInfo, error) {
	q = strings.TrimSpace(q)
	if (len([]rune(q)) < 2 && !isDigits(q)) || len(q) > 100 {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "q must be 2-100 characters (or a roll number)")
	}
	var classes []string
	if caller.Role == model.RoleTeacher {
		mine, err := s.MyClasses(ctx, schoolID, caller.UserID)
		if err != nil {
			return nil, err
		}
		classes = []string{}
		for _, c := range mine {
			classes = append(classes, c.ClassID)
		}
	}
	if caller.Divisions != nil && !caller.Divisions.All {
		classes = append([]string{}, caller.Divisions.ClassIDs...)
	}
	rows, err := s.repo.SearchStudents(ctx, schoolID, q, classes, 20)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []repository.StudentInfo{}
	}
	return rows, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
