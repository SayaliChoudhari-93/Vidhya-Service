// Package analytics implements school dashboard statistics.
package analytics

import (
	"context"
	"fmt"
	"math"
	"time"

	"vidhya-service/src/repository"
)

// DashboardStats is the school analytics summary.
type DashboardStats struct {
	StudentCount      int64 `json:"studentCount"`
	TeacherCount      int64 `json:"teacherCount"`
	ClassCount        int64 `json:"classCount"`
	PendingLeaveCount int64 `json:"pendingLeaveCount"`
	// Totals a trustee or management committee asks for. Aggregates only:
	// no field names or identifies a child.
	AttendanceRate30d  float64 `json:"attendanceRate30d"`  // % of marked student-days present, last 30 days
	FeesCollected30d   float64 `json:"feesCollected30d"`   // successful payments, last 30 days
	FeesCollectedTotal float64 `json:"feesCollectedTotal"` // successful payments, all time
	UpcomingMeetings   int64   `json:"upcomingMeetings"`   // scheduled parent-teacher meetings ahead
}

// Service implements analytics queries.
type Service struct {
	repo *repository.PilotRepository
}

// NewService creates an analytics Service.
func NewService(repo *repository.PilotRepository) *Service {
	return &Service{repo: repo}
}

// SchoolDashboard returns aggregate counts for a school.
func (s *Service) SchoolDashboard(ctx context.Context, schoolID string) (*DashboardStats, error) {
	students, err := s.repo.CountStudents(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("analytics.SchoolDashboard: %w", err)
	}
	teachers, err := s.repo.CountTeachers(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("analytics.SchoolDashboard: %w", err)
	}
	classes, err := s.repo.CountClasses(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("analytics.SchoolDashboard: %w", err)
	}
	pending, err := s.repo.CountPendingLeave(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("analytics.SchoolDashboard: %w", err)
	}
	t, err := s.repo.Totals(ctx, schoolID, time.Now())
	if err != nil {
		return nil, fmt.Errorf("analytics.SchoolDashboard: %w", err)
	}
	rate := 0.0
	if t.MarkedDays > 0 {
		rate = math.Round(float64(t.PresentDays)*1000/float64(t.MarkedDays)) / 10
	}
	return &DashboardStats{
		StudentCount:       students,
		TeacherCount:       teachers,
		ClassCount:         classes,
		PendingLeaveCount:  pending,
		AttendanceRate30d:  rate,
		FeesCollected30d:   t.Collected30d,
		FeesCollectedTotal: t.CollectedEver,
		UpcomingMeetings:   t.UpcomingMeetings,
	}, nil
}
