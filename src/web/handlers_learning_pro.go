package web

// Premium package and Premium Pro (services/learning/pro.go).
//
// Premium Pro is the company's business with the student: the school's
// staff must not learn who enrolled, paid or watched. So:
//   - the student's and parent's writes go through /v1/learning/pro/...
//     (no school in the path); AuditWrites keeps those entries out of the
//     school's trail (proRoute), and the named events below carry no
//     school either;
//   - the admin decides through /v1/learning/pro-enrolments/...;
//   - the school's play and progress routes refuse a Premium Pro video.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/services/learning"
	"vidhya-service/src/util"
)

// proRoute reports whether a route template (without the URL prefix) is a
// Premium Pro route: its writes, refused ones included, are audited without
// a school, whoever makes them.
func proRoute(template string) bool {
	return strings.HasPrefix(template, "/v1/learning/pro/") || template == "/v1/learning/pro-enrolments" ||
		strings.HasPrefix(template, "/v1/learning/pro-enrolments/")
}

// Audit actions of the platform's paid learning.
const (
	ActionPremiumPackageSet    = "PREMIUM_PACKAGE_SET"
	ActionProEnrolled          = "PRO_ENROLLED"
	ActionProPaymentSubmitted  = "PRO_PAYMENT_SUBMITTED"
	ActionProEnrolmentApproved = "PRO_ENROLMENT_APPROVED"
	ActionProEnrolmentRejected = "PRO_ENROLMENT_REJECTED"
	ActionProEnrolmentRevoked  = "PRO_ENROLMENT_REVOKED"
)

// proAudit is what the platform's audit log keeps of a Premium Pro step:
// ids and the amount, no names.
type proAudit struct {
	CourseID    string  `json:"courseId"`
	StudentID   string  `json:"studentId"`
	SchoolID    string  `json:"schoolId"`
	Status      string  `json:"status"`
	AmountPaise int     `json:"amountPaise"`
	PaymentMode *string `json:"paymentMode,omitempty"`
	PaymentRef  *string `json:"paymentRef,omitempty"`
}

// recordPlatformAudit writes a named event to the platform's trail (no
// school), which only the platform admin reads.
func recordPlatformAudit(r *http.Request, a *app.App, action, entityType, entityID string, after interface{}) {
	row := &model.AuditLog{
		Action: action, EntityType: entityType, EntityID: entityID,
		RequestID: util.RequestIDFromContext(r.Context()), HTTPMethod: r.Method, Outcome: OutcomeSuccess,
	}
	if after != nil {
		if b, err := json.Marshal(after); err == nil {
			row.AfterJSON = string(b)
		}
	}
	if route := mux.CurrentRoute(r); route != nil {
		row.Route, _ = route.GetPathTemplate()
	}
	if claims := ClaimsFromContext(r.Context()); claims != nil {
		actor := claims.UserID
		row.ActorID, row.ActorRole = &actor, string(claims.Role)
	}
	_ = a.AuditRecorder.RecordEntry(context.WithoutCancel(r.Context()), row)
}

func proAuditOf(e *learning.ProEnrolmentView) proAudit {
	return proAudit{CourseID: e.CourseID, StudentID: e.StudentID, SchoolID: e.SchoolID, Status: e.Status,
		AmountPaise: e.AmountPaise, PaymentMode: e.PaymentMode, PaymentRef: e.PaymentRef}
}

// learnerSchool is the signed-in student's or parent's own school (the pro
// routes carry none).
func learnerSchool(r *http.Request) (string, error) {
	c := ClaimsFromContext(r.Context())
	if c == nil || c.SchoolID == "" {
		return "", apperrors.ErrForbidden
	}
	return c.SchoolID, nil
}

// ------------------------------------------------------ premium package ---

// handleGetPremiumPackage handles GET /v1/schools/{school_id}/premium-package:
// the school's package (the admin, and the school's principal).
func handleGetPremiumPackage(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.PremiumPackage(r.Context(), schoolID, learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleSetPremiumPackage handles PUT /v1/schools/{school_id}/premium-package:
// the admin switches the package on until a day, or off. The school's trail
// shows it (the school bought it).
func handleSetPremiumPackage(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.PackageRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		before, err := a.LearningService.PremiumPackage(r.Context(), schoolID, learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.SetPremiumPackage(r.Context(), schoolID, learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAuditChange(r, a, ActionPremiumPackageSet, "premium_package", schoolID,
			map[string]interface{}{"until": before.Until, "active": before.Active},
			map[string]interface{}{"until": out.Until, "active": out.Active})
		util.WriteOK(w, out)
	}
}

// handlePremiumPackages handles GET /v1/learning/premium-packages: every
// school's package (the admin).
func handlePremiumPackages(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := a.LearningService.PremiumPackages(r.Context())
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// ---------------------------------------------- Premium Pro: the learner ---

// handleProEnrol handles POST /v1/learning/pro/courses/{course_id}/enrolments:
// a student enrols in a Premium Pro course.
func handleProEnrol(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := learnerSchool(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.ProEnrolRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.EnrolPro(r.Context(), schoolID, mux.Vars(r)["course_id"], learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordPlatformAudit(r, a, ActionProEnrolled, "pro_enrolment", out.ID, proAuditOf(out))
		util.WriteCreated(w, out)
	}
}

// handleProPayment handles POST /v1/learning/pro/enrolments/{enrolment_id}/payment:
// the student or a parent gives the payment reference.
func handleProPayment(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := learnerSchool(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.ProPaymentRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["enrolment_id"]
		out, err := a.LearningService.SubmitProPayment(r.Context(), schoolID, id, learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordPlatformAudit(r, a, ActionProPaymentSubmitted, "pro_enrolment", id, proAuditOf(out))
		util.WriteOK(w, out)
	}
}

// handleMyProEnrolments handles GET /v1/learning/pro/my-enrolments: the
// student's own, or a parent's children's.
func handleMyProEnrolments(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := learnerSchool(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.LearningService.MyProEnrolments(r.Context(), schoolID, learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleProPlay handles POST /v1/learning/pro/videos/{video_id}/play.
func handleProPlay(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := learnerSchool(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.PlayPro(r.Context(), schoolID, mux.Vars(r)["video_id"], learningViewer(r), streamPath(a), playBinding(w, r, a))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		util.WriteOK(w, out)
	}
}

// handleProProgress handles POST /v1/learning/pro/videos/{video_id}/progress.
func handleProProgress(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := learnerSchool(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.ProgressRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.RecordProgressPro(r.Context(), schoolID, mux.Vars(r)["video_id"], learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// ----------------------------------------------- Premium Pro: the admin ---

// handleAdminProEnrolments handles GET /v1/learning/pro-enrolments?status=.
func handleAdminProEnrolments(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := a.LearningService.AdminProEnrolments(r.Context(), learningViewer(r), r.URL.Query().Get("status"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleDecidePro handles POST /v1/learning/pro-enrolments/{enrolment_id}/
// approve|reject|revoke.
func handleDecidePro(a *app.App, to string) http.HandlerFunc {
	action := map[string]string{model.ProApproved: ActionProEnrolmentApproved, model.ProRejected: ActionProEnrolmentRejected,
		model.ProRevoked: ActionProEnrolmentRevoked}[to]
	return func(w http.ResponseWriter, r *http.Request) {
		var req learning.ProDecideRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["enrolment_id"]
		out, err := a.LearningService.DecidePro(r.Context(), id, learningViewer(r), to, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordPlatformAudit(r, a, action, "pro_enrolment", id, proAuditOf(out))
		util.WriteOK(w, out)
	}
}
