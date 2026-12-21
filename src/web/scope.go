package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/gorilla/mux"
	"gorm.io/gorm"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// resolveSchoolID reads the {school_id} path variable and enforces tenant
// isolation: ADMIN may operate on any school; every other role may only
// operate within their own school (the one on their JWT).
//
// RULE: every handler under /v1/schools/{school_id}/... MUST call this
// first, and MUST then call own(...) for every other ID it receives.
func resolveSchoolID(r *http.Request) (string, error) {
	schoolID := mux.Vars(r)["school_id"]
	if schoolID == "" {
		return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "school_id path parameter is required")
	}

	claims := ClaimsFromContext(r.Context())
	if claims == nil {
		return "", apperrors.ErrUnauthorized
	}
	if claims.Role == model.RoleAdmin {
		return schoolID, nil
	}
	if claims.SchoolID != schoolID {
		return "", apperrors.WithMessage(apperrors.ErrForbidden, "you do not have access to this school")
	}
	return schoolID, nil
}

// ref is one (resource, id) pair to verify. Empty IDs are skipped so that
// optional body fields can be passed directly; required-field validation
// stays in the service layer.
type ref struct {
	res repository.Resource
	id  string
}

func refOf(res repository.Resource, id string) ref { return ref{res: res, id: id} }

func refPtr(res repository.Resource, id *string) ref {
	if id == nil {
		return ref{res: res}
	}
	return ref{res: res, id: *id}
}

// own verifies every referenced record belongs to schoolID. It answers 404
// (not 403) so that callers cannot probe for IDs in other schools.
func own(ctx context.Context, a *app.App, schoolID string, refs ...ref) error {
	for _, rf := range refs {
		if rf.id == "" {
			continue
		}
		ok, err := a.Tenant.BelongsToSchool(ctx, rf.res, rf.id, schoolID)
		if err != nil {
			return err
		}
		if !ok {
			return apperrors.WithMessage(apperrors.ErrNotFound, string(rf.res)+" not found")
		}
	}
	return nil
}

// requireTeachesClass narrows TEACHER callers to classes they teach (class
// teacher or assigned subject teacher). Other roles pass through; their
// access is already bounded by RequireRoles + resolveSchoolID.
func requireTeachesClass(ctx context.Context, a *app.App, classID string) error {
	claims := ClaimsFromContext(ctx)
	if claims == nil {
		return apperrors.ErrUnauthorized
	}
	if claims.Role == model.RoleStaff {
		return requireStaffClass(ctx, classID)
	}
	if claims.Role != model.RoleTeacher {
		return nil
	}
	ok, err := a.Tenant.TeacherTeachesClass(ctx, claims.UserID, classID)
	if err != nil {
		return err
	}
	if !ok {
		return apperrors.WithMessage(apperrors.ErrForbidden, "teachers may only manage classes they teach")
	}
	return nil
}

// requireStudentsInClass refuses a request that names a student who is not
// currently in the division, so attendance and marks cannot be filed under
// the wrong division.
func requireStudentsInClass(ctx context.Context, a *app.App, classID string, studentIDs ...string) error {
	uniq := map[string]bool{}
	ids := make([]string, 0, len(studentIDs))
	for _, id := range studentIDs {
		if id != "" && !uniq[id] {
			uniq[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	n, err := a.Tenant.StudentsInClass(ctx, classID, ids)
	if err != nil {
		return err
	}
	if n != int64(len(ids)) {
		return apperrors.WithMessage(apperrors.ErrInvalidPayload, "every student must currently be in this class division")
	}
	return nil
}

// requireStudentsInExamClass applies requireStudentsInClass to an exam's division.
func requireStudentsInExamClass(ctx context.Context, a *app.App, examID string, studentIDs ...string) error {
	classID, err := a.Tenant.ClassOfExam(ctx, examID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.ErrNotFound
		}
		return err
	}
	return requireStudentsInClass(ctx, a, classID, studentIDs...)
}

// requireTeachesExam applies requireTeachesClass to an exam's class.
func requireTeachesExam(ctx context.Context, a *app.App, examID string) error {
	claims := ClaimsFromContext(ctx)
	if claims == nil || (claims.Role != model.RoleTeacher && claims.Role != model.RoleStaff) {
		return nil
	}
	classID, err := a.Tenant.ClassOfExam(ctx, examID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.ErrNotFound
		}
		return err
	}
	return requireTeachesClass(ctx, a, classID)
}

// requireClassVisible lets callers read division-level data (timetable,
// homework, exam schedule, subjects) only for divisions they belong to:
// students their own, parents their children's, teachers those they are
// allocated to. Staff pass.
func requireClassVisible(ctx context.Context, a *app.App, classID string) error {
	claims := ClaimsFromContext(ctx)
	if claims == nil {
		return apperrors.ErrUnauthorized
	}
	switch claims.Role {
	case model.RoleTeacher, model.RoleStaff:
		return requireTeachesClass(ctx, a, classID)
	case model.RoleStudent:
		mine, err := a.Tenant.ClassOfStudent(ctx, claims.UserID)
		if err != nil || mine != classID {
			return apperrors.WithMessage(apperrors.ErrForbidden, "students may only view their own class")
		}
	case model.RoleParent:
		children, err := a.ParentService.ListChildren(ctx, claims.SchoolID, claims.UserID)
		if err != nil {
			return err
		}
		for _, c := range children {
			if c.ClassID != nil && *c.ClassID == classID {
				return nil
			}
		}
		return apperrors.WithMessage(apperrors.ErrForbidden, "parents may only view their children's classes")
	}
	return nil
}

// Chain applies middleware in the given order (left-most runs first) and
// returns the fully wrapped handler, ready to register on the router.
func Chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}
