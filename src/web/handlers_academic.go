package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/academic"
	"vidhya-service/src/util"
)

// ------------------------------------------------------------------ classes ---

func handleCreateClass(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req academic.CreateClassRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refPtr(repository.ResTeacher, req.ClassTeacherID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		created, err := a.AcademicService.CreateClass(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, created)
	}
}

func handleListClasses(a *app.App) http.HandlerFunc {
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
		page := util.ParsePagination(r)
		classes, err := a.AcademicService.ListClasses(r.Context(), schoolID, scope, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		nameClasses(r.Context(), a, schoolID, classes)
		util.WriteOK(w, classes)
	}
}

func handleGetClass(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireClassVisible(r.Context(), a, mux.Vars(r)["class_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		class, err := a.AcademicService.GetClass(r.Context(), schoolID, mux.Vars(r)["class_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		one := []model.Class{*class}
		nameClasses(r.Context(), a, schoolID, one)
		util.WriteOK(w, one[0])
	}
}

func handleUpdateClass(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req academic.UpdateClassRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refPtr(repository.ResTeacher, req.ClassTeacherID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		updated, err := a.AcademicService.UpdateClass(r.Context(), schoolID, mux.Vars(r)["class_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if req.ClassTeacherID != nil {
			// Who is class teacher decides who sees the division's children.
			recordAudit(r, a, "ASSIGN_CLASS_TEACHER", "class", updated.ID)
		}
		one := []model.Class{*updated}
		nameClasses(r.Context(), a, schoolID, one)
		util.WriteOK(w, one[0])
	}
}

func handleDeleteClass(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.AcademicService.DeleteClass(r.Context(), schoolID, mux.Vars(r)["class_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "DELETE_CLASS", "class", mux.Vars(r)["class_id"])
		util.WriteNoContent(w)
	}
}

// ----------------------------------------------------------------- subjects ---

func handleCreateSubject(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req academic.CreateSubjectRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		created, err := a.AcademicService.CreateSubject(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, created)
	}
}

func handleListSubjects(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		subjects, err := a.AcademicService.ListSubjects(r.Context(), schoolID, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, subjects)
	}
}

func handleUpdateSubject(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req academic.UpdateSubjectRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		updated, err := a.AcademicService.UpdateSubject(r.Context(), schoolID, mux.Vars(r)["subject_id"], req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, updated)
	}
}

func handleDeleteSubject(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.AcademicService.DeleteSubject(r.Context(), schoolID, mux.Vars(r)["subject_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}

// ----------------------------------------------------------- class-subjects ---

func handleAssignSubjectToClass(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req academic.AssignSubjectRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		classID := mux.Vars(r)["class_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, classID),
			refOf(repository.ResSubject, req.SubjectID), refPtr(repository.ResTeacher, req.TeacherID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		created, err := a.AcademicService.AssignSubjectToClass(r.Context(), classID, req)
		if err == nil {
			recordAudit(r, a, "ALLOCATE_SUBJECT_TEACHER", "class", classID)
		}
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, created)
	}
}

func handleListClassSubjects(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, mux.Vars(r)["class_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireClassVisible(r.Context(), a, mux.Vars(r)["class_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.AcademicService.ListSubjectsForClass(r.Context(), mux.Vars(r)["class_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleRemoveClassSubject(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, mux.Vars(r)["class_id"]),
			refOf(repository.ResClassSubject, mux.Vars(r)["class_subject_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.AcademicService.RemoveSubjectFromClass(r.Context(), mux.Vars(r)["class_subject_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "REMOVE_SUBJECT_TEACHER", "class", mux.Vars(r)["class_id"])
		util.WriteNoContent(w)
	}
}

// handleCreateDivisions creates several divisions of one standard at once
// (e.g. 6-A to 6-J), each with an optional class teacher of this school.
func handleCreateDivisions(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req academic.CreateDivisionsRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		refs := make([]ref, 0, len(req.Divisions))
		for _, d := range req.Divisions {
			refs = append(refs, refPtr(repository.ResTeacher, d.ClassTeacherID))
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		created, err := a.AcademicService.CreateDivisions(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		for _, c := range created {
			recordAudit(r, a, "CREATE_DIVISION", "class", c.ID)
		}
		util.WriteCreated(w, created)
	}
}

// handleListGrades lists standards with their divisions, showing each
// caller only the divisions their role lets them see: a teacher the
// divisions they teach, a student their own, a parent their children's.
func handleListGrades(a *app.App) http.HandlerFunc {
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
		grades, err := a.AcademicService.ListGrades(r.Context(), schoolID, r.URL.Query().Get("academicYear"), scope)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, grades)
	}
}
