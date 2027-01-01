package web

import (
	"context"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
)

// Names next to IDs on list responses (see repository/names_repository.go).
// A lookup failure never fails the list: the IDs are still there.

func nameExamResults(ctx context.Context, a *app.App, schoolID string, rows []model.ExamResult) {
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.StudentID)
	}
	labels, err := a.Tenant.StudentLabels(ctx, schoolID, ids)
	if err != nil {
		return
	}
	for i := range rows {
		l := labels[rows[i].StudentID]
		rows[i].StudentName, rows[i].AdmissionNumber, rows[i].RollNumber = l.Name, l.AdmissionNumber, l.RollNumber
	}
}

// nameClasses fills each class's classTeacherName (same school only).
func nameClasses(ctx context.Context, a *app.App, schoolID string, rows []model.Class) {
	ids := make([]string, 0, len(rows))
	for _, c := range rows {
		if c.ClassTeacherID != nil {
			ids = append(ids, *c.ClassTeacherID)
		}
	}
	names, err := a.Tenant.UserNames(ctx, schoolID, ids)
	if err != nil {
		return
	}
	for i := range rows {
		if rows[i].ClassTeacherID != nil {
			rows[i].ClassTeacherName = names[*rows[i].ClassTeacherID]
		}
	}
}

func nameLeaveRequests(ctx context.Context, a *app.App, schoolID string, rows []model.LeaveRequest) {
	ids := make([]string, 0, 2*len(rows))
	for _, r := range rows {
		ids = append(ids, r.UserID)
		if r.ReviewedBy != nil {
			ids = append(ids, *r.ReviewedBy)
		}
	}
	names, err := a.Tenant.UserNames(ctx, schoolID, ids)
	if err != nil {
		return
	}
	for i := range rows {
		rows[i].UserName = names[rows[i].UserID]
		if rows[i].ReviewedBy != nil {
			rows[i].ReviewedByName = names[*rows[i].ReviewedBy]
		}
	}
}

func nameAssignments(ctx context.Context, a *app.App, schoolID string, rows []model.StaffAssignment) {
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.CustomRoleID)
	}
	names, err := a.Tenant.CustomRoleNames(ctx, schoolID, ids)
	if err != nil {
		return
	}
	for i := range rows {
		rows[i].RoleName = names[rows[i].CustomRoleID]
	}
}

func nameConcessions(ctx context.Context, a *app.App, schoolID string, rows []model.StudentConcession) {
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ConcessionTypeID)
	}
	names, err := a.Tenant.ConcessionTypeNames(ctx, schoolID, ids)
	if err != nil {
		return
	}
	for i := range rows {
		rows[i].ConcessionName = names[rows[i].ConcessionTypeID]
	}
}
