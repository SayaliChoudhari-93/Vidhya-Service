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

// CanAccessStudent reports whether the caller may access the given student's
// data. Teachers reach only students of the divisions they are allocated to
// (class teacher or subject teacher), whatever the route.
func CanAccessStudent(ctx context.Context, a *app.App, claims *util.Claims, studentID string) error {
	if claims == nil {
		return apperrors.ErrUnauthorized
	}
	parentRepo := a.ParentRepo
	switch claims.Role {
	case model.RoleAdmin, model.RolePrincipal:
		return nil
	case model.RoleTeacher:
		ok, err := a.Tenant.TeacherTeachesStudent(ctx, claims.UserID, studentID)
		if err != nil {
			return err
		}
		if !ok {
			return apperrors.WithMessage(apperrors.ErrForbidden, "teachers may only view students of the divisions they teach")
		}
		return nil
	case model.RoleAccountant:
		// Accountants reach only the routes that list them (profile, fees,
		// payments); marks and attendance routes do not.
		return nil
	case model.RoleStaff:
		classID, err := a.Tenant.ClassOfStudent(ctx, studentID)
		if err != nil {
			return err
		}
		scope := staffScope(ctx)
		if scope.All || (classID != "" && scope.Has(classID)) {
			return nil
		}
		return apperrors.WithMessage(apperrors.ErrForbidden, "your custom role does not cover this student's division")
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
	if err = CanAccessStudent(r.Context(), a, ClaimsFromContext(r.Context()), studentID); err != nil {
		return "", "", err
	}
	return schoolID, studentID, nil
}

// visibleDivisions is the one place that decides which divisions (class
// rows) a caller may see in lists:
//   - ADMIN, PRINCIPAL, ACCOUNTANT: the whole school;
//   - TEACHER: the divisions they are class teacher or subject teacher of;
//   - STUDENT: their own division;
//   - PARENT: their children's divisions;
//   - STAFF: the divisions their custom roles cover for this route.
//
// Any new role must be added here; an unknown role sees nothing.
func visibleDivisions(ctx context.Context, a *app.App, claims *util.Claims) (repository.DivisionScope, error) {
	if claims == nil {
		return repository.DivisionScope{}, apperrors.ErrUnauthorized
	}
	switch claims.Role {
	case model.RoleAdmin, model.RolePrincipal, model.RoleAccountant:
		return repository.AllDivisions, nil
	case model.RoleTeacher:
		ids, err := a.Tenant.TaughtClassIDs(ctx, claims.UserID)
		return repository.DivisionScope{ClassIDs: ids}, err
	case model.RoleStaff:
		return staffScope(ctx), nil
	case model.RoleStudent:
		id, err := a.Tenant.ClassOfStudent(ctx, claims.UserID)
		if err != nil || id == "" {
			return repository.DivisionScope{}, nil
		}
		return repository.DivisionScope{ClassIDs: []string{id}}, nil
	case model.RoleParent:
		children, err := a.ParentService.ListChildren(ctx, claims.SchoolID, claims.UserID)
		if err != nil {
			return repository.DivisionScope{}, err
		}
		var ids []string
		for _, c := range children {
			if c.ClassID != nil {
				ids = append(ids, *c.ClassID)
			}
		}
		return repository.DivisionScope{ClassIDs: ids}, nil
	}
	return repository.DivisionScope{}, nil
}

// divisionFilter reads ?classId= and checks it against the caller's scope.
func divisionFilter(r *http.Request, scope repository.DivisionScope) (*string, error) {
	v := r.URL.Query().Get("classId")
	if v == "" {
		return nil, nil
	}
	if !scope.Has(v) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "that division is not one you can see")
	}
	return &v, nil
}
