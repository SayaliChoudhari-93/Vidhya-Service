package web

import (
	"context"

	"vidhya-service/src/model"
)

// Sensitive personal data (see docs/architecture/sensitive-data.md).
//
// Date of birth identifies a child more than any other field we hold, so it
// is shown only to:
//   - ADMIN and PRINCIPAL;
//   - the student themselves and a parent of that student (their own data).
//
// TEACHER, ACCOUNTANT and STAFF never receive it, whatever custom role a
// STAFF user holds. Teachers keep contact details (email, phone), which they
// need to reach a family. STAFF without students.profile additionally loses
// contact details, address, blood group, gender and the parent link.

// canSeeDateOfBirth reports whether the caller may read studentID's date of
// birth. A STUDENT or PARENT reaching a record has already passed
// studentScope, so it is their own record (or their child's).
func canSeeDateOfBirth(ctx context.Context, studentID string) bool {
	claims := ClaimsFromContext(ctx)
	if claims == nil {
		return false
	}
	switch claims.Role {
	case model.RoleAdmin, model.RolePrincipal:
		return true
	case model.RoleStudent:
		return claims.UserID == studentID
	case model.RoleParent:
		return true // only reaches their own children (studentScope / parent_id check)
	default:
		return false
	}
}

// limitStudentFields clears what the caller may not read from s. Every
// handler that returns a student record calls it.
func limitStudentFields(ctx context.Context, s *model.StudentWithUser) {
	if s == nil {
		return
	}
	if !canSeeDateOfBirth(ctx, s.UserID) {
		s.DateOfBirth = nil
	}
	redactForStaff(ctx, s)
}

// limitStudentList applies limitStudentFields to every row.
func limitStudentList(ctx context.Context, rows []model.StudentWithUser) {
	for i := range rows {
		limitStudentFields(ctx, &rows[i])
	}
}
