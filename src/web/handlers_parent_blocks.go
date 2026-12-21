package web

import (
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/parent"
	"vidhya-service/src/util"
)

// handleBlockParent handles POST .../students/{student_id}/parent-blocks:
// the principal bars a parent from a child (court order, child protection).
// From the parent's next request they cannot see the child, get the
// child's class notices or appear as the child's contact to teachers.
func handleBlockParent(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		var req parent.BlockRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, studentID), refOf(repository.ResParent, req.ParentUserID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		b, err := a.ParentService.Block(r.Context(), schoolID, studentID, ClaimsFromContext(r.Context()).UserID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteCreated(w, b)
	}
}

// handleListParentBlocks handles GET .../students/{student_id}/parent-blocks.
// ADMIN and PRINCIPAL see every block with its reason and order reference.
// The student's teachers see only who is currently barred (name, since
// when): they must not hand the child over to that person, but the court
// details are not theirs to read.
func handleListParentBlocks(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		teacher := ClaimsFromContext(r.Context()).Role == model.RoleTeacher
		rows, err := a.ParentService.Blocks(r.Context(), schoolID, studentID, teacher)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if rows == nil {
			rows = []repository.ParentBlockRow{}
		}
		if teacher {
			for i := range rows {
				rows[i].Reason, rows[i].OrderReference, rows[i].BlockedBy = "", "", nil
			}
		}
		util.WriteOK(w, rows)
	}
}

// handleLiftParentBlock handles POST .../students/{student_id}/parent-blocks/{block_id}/lift.
func handleLiftParentBlock(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, studentID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req parent.LiftRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.ParentService.Lift(r.Context(), schoolID, studentID, mux.Vars(r)["block_id"], ClaimsFromContext(r.Context()).UserID, req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteNoContent(w)
	}
}
