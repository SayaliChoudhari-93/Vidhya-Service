package web

import (
	"net/http"
	"strings"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/util"
)

// myClassView is a student's own division: the division, its class
// teacher's name and its subjects with their teachers' names.
type myClassView struct {
	Class            model.Class                    `json:"class"`
	ClassTeacherName string                         `json:"classTeacherName,omitempty"`
	Subjects         []repository.ClassSubjectNamed `json:"subjects"`
}

// handleMyClass handles GET .../me/class: a student's own division, so the
// student's pages need no class ID. 404 when the student is in no division.
func handleMyClass(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		if claims.Role != model.RoleStudent {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrNotFound, "only a student has a division of their own"))
			return
		}
		classID, err := a.Tenant.ClassOfStudent(r.Context(), claims.UserID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if classID == "" {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrNotFound, "you are not in a division yet"))
			return
		}
		class, err := a.AcademicService.GetClass(r.Context(), schoolID, classID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		subjects, err := a.AcademicService.ListSubjectsForClass(r.Context(), classID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out := myClassView{Class: *class, Subjects: subjects}
		if class.ClassTeacherID != nil {
			if u, err := a.UserRepo.GetByID(r.Context(), *class.ClassTeacherID); err == nil {
				out.ClassTeacherName = strings.TrimSpace(u.FirstName + " " + u.LastName)
			}
		}
		util.WriteOK(w, out)
	}
}
