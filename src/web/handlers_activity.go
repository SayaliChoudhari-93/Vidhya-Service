package web

import (
	"fmt"
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/activity"
	"vidhya-service/src/services/operations"
	"vidhya-service/src/util"
)

// Co-curricular activities. Roles on each route are the outer gate; the
// activity service then decides by status, audience and who is in charge
// (see the package comment of services/activity).

// activityViewer describes the caller for the activity service. Handlers
// first resolve the school and prove {activity_id} belongs to it.
func activityViewer(r *http.Request, a *app.App, schoolID string) (activity.Viewer, error) {
	claims := ClaimsFromContext(r.Context())
	v := activity.Viewer{UserID: claims.UserID, Role: claims.Role}
	var err error
	switch claims.Role {
	case model.RoleTeacher, model.RoleStaff:
		if v.Divisions, err = visibleDivisions(r.Context(), a, claims); err != nil {
			return v, err
		}
	case model.RoleParent:
		children, err := a.ParentService.ListChildren(r.Context(), schoolID, claims.UserID)
		if err != nil {
			return v, err
		}
		for _, c := range children {
			v.ChildIDs = append(v.ChildIDs, c.UserID)
		}
	}
	return v, nil
}

func handleCreateActivity(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req activity.ActivityRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.ActivityService.Create(r.Context(), schoolID, v, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACTIVITY_CREATED", "activity", out.ID)
		if len(out.InCharges) > 0 {
			recordAudit(r, a, "ACTIVITY_IN_CHARGES_SET", "activity", out.ID)
		}
		util.WriteCreated(w, out)
	}
}

func handleListActivities(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		q := r.URL.Query()
		page := util.ParsePagination(r)
		out, err := a.ActivityService.List(r.Context(), schoolID, v, activity.ListFilter{
			Status: q.Get("status"), Category: q.Get("category"), From: q.Get("from"), To: q.Get("to"),
			InCharge: q.Get("inCharge") == "true",
		}, page.Limit, page.Offset)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

func handleGetActivity(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.ActivityService.Get(r.Context(), schoolID, mux.Vars(r)["activity_id"], v)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

func handleUpdateActivity(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req activity.UpdateActivityRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.ActivityService.Update(r.Context(), schoolID, mux.Vars(r)["activity_id"], v, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACTIVITY_UPDATED", "activity", out.ID)
		util.WriteOK(w, out)
	}
}

func handleDeleteActivity(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["activity_id"]
		if err := a.ActivityService.Delete(r.Context(), schoolID, id); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACTIVITY_DELETED", "activity", id)
		util.WriteNoContent(w)
	}
}

func handleSetActivityInCharges(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req activity.SetInChargesRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.ActivityService.SetInCharges(r.Context(), schoolID, mux.Vars(r)["activity_id"], v, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACTIVITY_IN_CHARGES_SET", "activity", out.ID)
		util.WriteOK(w, out)
	}
}

// PublishActivityResult is the published activity and the announcements
// posted for it.
type PublishActivityResult struct {
	Activity      *activity.ActivityView           `json:"activity"`
	Announcements []*operations.AnnouncementResult `json:"announcements"`
}

func handlePublishActivity(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req activity.PublishRequest
		if r.ContentLength != 0 {
			if err := util.DecodeJSON(r, &req); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		out, err := a.ActivityService.Publish(r.Context(), schoolID, mux.Vars(r)["activity_id"], v)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACTIVITY_PUBLISHED", "activity", out.ID)
		res := PublishActivityResult{Activity: out, Announcements: []*operations.AnnouncementResult{}}
		if req.Announce {
			// One announcement per audience row (a standard or a division),
			// or one for the whole school.
			body := fmt.Sprintf("%s (%s) on %s", out.Title, out.Category, out.StartDate.Format("2 Jan 2006"))
			if !out.EndDate.Equal(out.StartDate) {
				body += " to " + out.EndDate.Format("2 Jan 2006")
			}
			if out.Venue != "" {
				body += " at " + out.Venue
			}
			body += fmt.Sprintf(". Register from %s to %s in the Activities tab.",
				out.RegistrationOpens.Format("2 Jan 2006"), out.RegistrationCloses.Format("2 Jan 2006"))
			if out.Description != "" {
				body += "\n\n" + out.Description
			}
			reqs := []operations.AnnouncementRequest{}
			for _, au := range out.Audience {
				reqs = append(reqs, operations.AnnouncementRequest{ClassID: au.ClassID, GradeLevel: au.GradeLevel})
			}
			if len(reqs) == 0 {
				reqs = append(reqs, operations.AnnouncementRequest{})
			}
			for _, ar := range reqs {
				ar.Title, ar.Body, ar.NotifyEmail = "New activity: "+out.Title, body, req.NotifyEmail
				if len(ar.Title) > 200 {
					ar.Title = ar.Title[:200]
				}
				ann, err := a.OperationsService.PublishAnnouncement(r.Context(), schoolID, v.UserID, ar)
				if err != nil {
					util.WriteError(w, r, err)
					return
				}
				res.Announcements = append(res.Announcements, ann)
			}
		}
		util.WriteOK(w, res)
	}
}

func handleCancelActivity(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req activity.CancelRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.ActivityService.Cancel(r.Context(), schoolID, mux.Vars(r)["activity_id"], v, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACTIVITY_CANCELLED", "activity", out.ID)
		util.WriteOK(w, out)
	}
}

func handleCompleteActivity(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.ActivityService.Complete(r.Context(), schoolID, mux.Vars(r)["activity_id"], v)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACTIVITY_COMPLETED", "activity", out.ID)
		util.WriteOK(w, out)
	}
}

func handleRegisterForActivity(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req activity.RegisterRequest
		if r.ContentLength != 0 {
			if err := util.DecodeJSON(r, &req); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		if req.StudentUserID != "" {
			if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, req.StudentUserID)); err != nil {
				util.WriteError(w, r, err)
				return
			}
		}
		reg, err := a.ActivityService.Register(r.Context(), schoolID, mux.Vars(r)["activity_id"], v, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACTIVITY_REGISTERED", "activity_registration", reg.ID)
		util.WriteCreated(w, reg)
	}
}

func handleWithdrawFromActivity(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		studentID := mux.Vars(r)["student_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResStudent, studentID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.ActivityService.Withdraw(r.Context(), schoolID, mux.Vars(r)["activity_id"], studentID, v); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACTIVITY_WITHDRAWN", "student", studentID)
		util.WriteNoContent(w)
	}
}

func handleListActivityRegistrations(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.ActivityService.Registrations(r.Context(), schoolID, mux.Vars(r)["activity_id"], v,
			r.URL.Query().Get("withdrawn") == "true")
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

func handleRecordActivityResults(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req activity.ResultsRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["activity_id"]
		out, err := a.ActivityService.RecordResults(r.Context(), schoolID, id, v, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACTIVITY_RESULTS_RECORDED", "activity", id)
		util.WriteOK(w, out)
	}
}

func handleActivityResults(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refOf(repository.ResActivity, mux.Vars(r)["activity_id"])); err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.ActivityService.Results(r.Context(), schoolID, mux.Vars(r)["activity_id"], v)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleMyActivities handles GET .../me/activities: the student's (or each
// child's) open and recent activities, for the home-page banner.
func handleMyActivities(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		v, err := activityViewer(r, a, schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.ActivityService.Feed(r.Context(), schoolID, v)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleStudentActivities handles GET .../students/{student_id}/activities:
// a student's co-curricular record.
func handleStudentActivities(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.ActivityService.History(r.Context(), schoolID, studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleActivityCategories handles GET .../activities/categories.
func handleActivityCategories(_ *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := resolveSchoolID(r); err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, map[string][]string{"categories": model.ActivityCategories, "positions": model.ResultPositions})
	}
}
