package web

import (
	"context"
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// CanAccessStudent reports whether the caller may access the given student's data.
func CanAccessStudent(ctx context.Context, parentRepo *repository.ParentRepository, claims *util.Claims, studentID string) error {
	if claims == nil {
		return apperrors.ErrUnauthorized
	}
	switch claims.Role {
	case model.RoleAdmin, model.RolePrincipal, model.RoleTeacher:
		return nil
	case model.RoleAccountant:
		// Accountants reach only the routes that list them (profile, fees,
		// payments); marks and attendance routes do not.
		return nil
	case model.RoleStudent:
		if claims.UserID != studentID {
			return apperrors.WithMessage(apperrors.ErrForbidden, "students may only view their own record")
		}
		return nil
	case model.RoleParent:
		if parentRepo == nil {
			return apperrors.WithMessage(apperrors.ErrForbidden, "parent access is not configured")
		}
		linked, err := parentRepo.ExistsLink(ctx, claims.UserID, studentID)
		if err != nil {
			return err
		}
		if !linked {
			return apperrors.WithMessage(apperrors.ErrForbidden, "parents may only view their linked children")
		}
		return nil
	default:
		return apperrors.ErrForbidden
	}
}

// studentScope is the standard preamble for /students/{student_id}/...
// routes: tenant check, student-belongs-to-school check, then the
// self/parent/staff row-level check.
func studentScope(r *http.Request, a *app.App) (schoolID, studentID string, err error) {
	schoolID, err = resolveSchoolID(r)
	if err != nil {
		return "", "", err
	}
	studentID = mux.Vars(r)["student_id"]
	if err = own(r.Context(), a, schoolID, refOf(repository.ResStudent, studentID)); err != nil {
		return "", "", err
	}
	if err = CanAccessStudent(r.Context(), a.ParentRepo, ClaimsFromContext(r.Context()), studentID); err != nil {
		return "", "", err
	}
	return schoolID, studentID, nil
}
