package web

import (
	"net/http"

	"vidhya-service/src/app"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/student"
	"vidhya-service/src/util"
)

// handleCreateStudent handles POST /v1/schools/{school_id}/students - the
// core "create student record" API. If no password is supplied the student
// receives an invitation email to set one.
func handleCreateStudent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req student.CreateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID,
			refPtr(repository.ResClass, req.ClassID), refPtr(repository.ResParent, req.ParentID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		created, err := a.StudentService.Create(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, created)
	}
}

// handleListStudents handles GET /v1/schools/{school_id}/students, with an
// optional ?classId= filter.
func handleListStudents(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		scope, err := visibleDivisions(r.Context(), a, ClaimsFromContext(r.Context()))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		classID, err := divisionFilter(r, scope)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		students, err := a.StudentService.List(r.Context(), schoolID, classID, scope, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := limitStudentList(r, a, students); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, students)
	}
}

// handleGetStudent handles GET /v1/schools/{school_id}/students/{student_id}.
// A STUDENT/PARENT may only fetch their own (or their child's) record.
func handleGetStudent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		s, err := a.StudentService.Get(r.Context(), studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := limitStudentFields(r, a, s); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, s)
	}
}

func handleUpdateStudent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req student.UpdateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID,
			refPtr(repository.ResClass, req.ClassID), refPtr(repository.ResParent, req.ParentID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		updated, err := a.StudentService.Update(r.Context(), studentID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, updated)
	}
}

func handleDeleteStudent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.StudentService.Delete(r.Context(), studentID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}
