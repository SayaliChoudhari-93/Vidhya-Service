package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/exam"
	"vidhya-service/src/services/familynotify"
	"vidhya-service/src/util"
)

// publishedOnly is true for callers who may see only published results.
func publishedOnly(r *http.Request) bool {
	c := ClaimsFromContext(r.Context())
	return c == nil || c.Role == model.RoleStudent || c.Role == model.RoleParent
}

// handlePublishExam handles POST .../exams/{exam_id}/publish and
// .../unpublish.
func handlePublishExam(a *app.App, publish bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var e *model.Exam
		action := ActionResultsPublished
		if publish {
			e, err = a.ExamService.Publish(r.Context(), schoolID, mux.Vars(r)["exam_id"], actorID(r))
		} else {
			action = ActionResultsUnpublished
			e, err = a.ExamService.Unpublish(r.Context(), schoolID, mux.Vars(r)["exam_id"])
		}
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, action, "exam", e.ID)
		util.WriteOK(w, e)
	}
}

// Audit actions of the marks lock.
const (
	ActionResultsPublished   = "EXAM_RESULTS_PUBLISHED"
	ActionResultsUnpublished = "EXAM_RESULTS_UNPUBLISHED"
	ActionMarksFinalised     = "EXAM_MARKS_FINALISED"
	// ActionMarksChanged records one change to a student's mark, with the
	// old and new mark (before/after) and the reason.
	ActionMarksChanged = "MARKS_CHANGED"
)

// handleFinaliseExam handles POST .../exams/{exam_id}/finalise: the
// principal locks the marks before the 10-day window ends. Final marks
// never change again.
func handleFinaliseExam(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		e, err := a.ExamService.Finalise(r.Context(), schoolID, mux.Vars(r)["exam_id"], actorID(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionMarksFinalised, "exam", e.ID)
		util.WriteOK(w, e)
	}
}

// marksChangeAuditor writes a MARKS_CHANGED audit row for each mark change
// (seen only by the principal and the admin) and, during the correction
// window, tells the student and their parents.
func marksChangeAuditor(a *app.App) exam.ChangeLog {
	return func(ctx context.Context, c exam.MarkChange) {
		mark := func(v *float64, remarks string) string {
			if v == nil {
				return ""
			}
			raw, _ := json.Marshal(map[string]interface{}{"marksObtained": *v, "remarks": remarks})
			return string(raw)
		}
		det, _ := json.Marshal(c)
		school := c.SchoolID
		row := &model.AuditLog{
			SchoolID: &school, Action: ActionMarksChanged, EntityType: "exam_result", EntityID: c.ResultID,
			BeforeJSON: mark(c.Before, c.BeforeRemarks), AfterJSON: mark(c.After, c.AfterRemarks),
			RequestID: util.RequestIDFromContext(ctx), Outcome: OutcomeSuccess, Details: string(det),
		}
		if claims := ClaimsFromContext(ctx); claims != nil {
			actor := claims.UserID
			row.ActorID, row.ActorRole = &actor, string(claims.Role)
		}
		_ = a.AuditRecorder.RecordEntry(context.WithoutCancel(ctx), row)
		if c.Stage != model.MarksCorrection || a.FamilyNotifier == nil {
			return
		}
		title := "A mark was corrected: " + c.ExamName
		body := "A mark in " + c.ExamName + " has been corrected"
		if c.Before != nil && c.After != nil {
			body += fmt.Sprintf(" from %g to %g (out of %g)", *c.Before, *c.After, c.MaxMarks)
		}
		body += ". Reason: " + c.Reason + "\n\nCorrections are possible only until the marks become final, 10 days after results were published."
		notice := familynotify.Notice{Kind: model.NotifyMarksCorrected, Title: title, Body: body, LinkType: "EXAM", LinkID: c.ExamID}
		ctx = context.WithoutCancel(ctx)
		if _, err := a.FamilyNotifier.Parents(ctx, c.SchoolID, []familynotify.ChildNotice{{StudentID: c.StudentID,
			Kind: notice.Kind, Title: notice.Title, Body: strings.Replace(body, "A mark", "{child}'s mark", 1), LinkType: notice.LinkType, LinkID: notice.LinkID}}); err != nil {
			logger.Log.ErrorCtx(ctx, "MARKS_NOTICE_FAILED", "mark corrected but the parents could not be told: %v", err)
		}
		if u, err := a.UserRepo.GetByID(ctx, c.StudentID); err == nil && u.IsActive {
			to := []repository.Recipient{{UserID: u.ID, FirstName: u.FirstName, Email: u.Email, Role: u.Role}}
			if _, err := a.FamilyNotifier.People(ctx, c.SchoolID, to, notice); err != nil {
				logger.Log.ErrorCtx(ctx, "MARKS_NOTICE_FAILED", "mark corrected but the student could not be told: %v", err)
			}
		}
	}
}

// handleSaveRemark handles PUT .../students/{student_id}/remarks: staff, or
// a teacher of the student's class.
func handleSaveRemark(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		yearID, err := yearParam(r, a, schoolID, true)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		classID, err := a.Tenant.ClassOfStudent(r.Context(), studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := requireTeachesClass(r.Context(), a, classID); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req exam.RemarkRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		m, err := a.ExamService.SaveRemark(r.Context(), schoolID, studentID, yearID, actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "REPORT_CARD_REMARK_SAVED", "report_card_remark", m.ID)
		util.WriteOK(w, m)
	}
}
