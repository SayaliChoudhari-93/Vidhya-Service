package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/department"
	"vidhya-service/src/services/teacher"
	"vidhya-service/src/util"
)

func handleCreateTeacher(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req teacher.CreateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		created, err := a.TeacherService.Create(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, created)
	}
}

func handleListTeachers(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		page := util.ParsePagination(r)
		subjectID := r.URL.Query().Get("subjectId")
		if subjectID != "" {
			// Only the subject's experts: what the timetable and subject
			// allocation offer.
			if err := own(r.Context(), a, schoolID, refOf(repository.ResSubject, subjectID)); err != nil {
				util.WriteError(w, r, err)
				return
			}
			page.Limit, page.Offset = 1000, 0
		}
		teachers, err := a.TeacherService.List(r.Context(), schoolID, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := withExpertise(r, a, schoolID, teachers); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if subjectID != "" {
			kept := teachers[:0]
			for _, t := range teachers {
				for _, e := range t.Expertise {
					if e.SubjectID == subjectID && t.IsActive {
						kept = append(kept, t)
						break
					}
				}
			}
			teachers = kept
		}
		if !staffMay(r.Context(), model.PermTeachersContact) {
			for i := range teachers {
				teachers[i].Email, teachers[i].Phone = "", ""
			}
		}
		util.WriteOK(w, teachers)
	}
}

func handleGetTeacher(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResTeacher, mux.Vars(r)["teacher_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		t, err := a.TeacherService.Get(r.Context(), mux.Vars(r)["teacher_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		one := []teacher.TeacherView{*t}
		if err := withExpertise(r, a, schoolID, one); err != nil {
			util.WriteError(w, r, err)
			return
		}
		t = &one[0]
		if !staffMay(r.Context(), model.PermTeachersContact) {
			t.Email, t.Phone = "", ""
		}
		util.WriteOK(w, t)
	}
}

func handleDeleteTeacher(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResTeacher, mux.Vars(r)["teacher_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.TeacherService.Delete(r.Context(), mux.Vars(r)["teacher_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}

// withExpertise fills each teacher's subjects and the departments they
// head. A STAFF caller sees subjects only with teachers.workload.
func withExpertise(r *http.Request, a *app.App, schoolID string, ts []teacher.TeacherView) error {
	if !staffMay(r.Context(), model.PermTeachersWorkload) {
		for i := range ts {
			ts[i].Expertise = []department.SubjectRef{}
		}
		return nil
	}
	ids := make([]string, 0, len(ts))
	for _, t := range ts {
		ids = append(ids, t.UserID)
	}
	ex, err := a.Departments.ExpertiseOf(r.Context(), schoolID, ids)
	if err != nil {
		return err
	}
	heads, err := a.Departments.HeadOf(r.Context(), schoolID)
	if err != nil {
		return err
	}
	for i := range ts {
		ts[i].Expertise = ex[ts[i].UserID]
		if ts[i].Expertise == nil {
			ts[i].Expertise = []department.SubjectRef{}
		}
		ts[i].HeadOf = heads[ts[i].UserID]
	}
	return nil
}
