// Package analytics implements school dashboard statistics.
package analytics

import (
	"context"
	"fmt"

	"vidhya-service/src/repository"
)

// DashboardStats is the school analytics summary.
type DashboardStats struct {
	StudentCount      int64 `json:"studentCount"`
	TeacherCount      int64 `json:"teacherCount"`
	ClassCount        int64 `json:"classCount"`
	PendingLeaveCount int64 `json:"pendingLeaveCount"`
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
	return &DashboardStats{
		StudentCount:      students,
		TeacherCount:      teachers,
		ClassCount:        classes,
		PendingLeaveCount: pending,
	}, nil
}
