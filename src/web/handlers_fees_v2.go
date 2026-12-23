package web

import (
	"net/http"
	"time"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/fees"
	"vidhya-service/src/services/principal"
	"vidhya-service/src/util"
)

func actorID(r *http.Request) string { return ClaimsFromContext(r.Context()).UserID }

// queryDate parses an optional YYYY-MM-DD query parameter.
func queryDate(r *http.Request, name string, def time.Time) (time.Time, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, nil
	}
	d, err := time.Parse("2006-01-02", v)
	if err != nil {
		return time.Time{}, apperrors.WithMessage(apperrors.ErrInvalidPayload, name+" must be YYYY-MM-DD")
	}
	return d, nil
}

func today() time.Time {
	n := time.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// yearParam reads ?academicYearId= and proves it belongs to the school.
func yearParam(r *http.Request, a *app.App, schoolID string, required bool) (string, error) {
	id := r.URL.Query().Get("academicYearId")
	if id == "" {
		if required {
			return "", apperrors.WithMessage(apperrors.ErrInvalidPayload, "academicYearId is required")
		}
		return "", nil
	}
	return id, own(r.Context(), a, schoolID, refOf(repository.ResAcademicYear, id))
}

// ------------------------------------------------------------ accountants

func handleCreateAccountant(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req principal.CreateRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		u, err := a.PrincipalService.CreateAccountant(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "ACCOUNTANT_CREATED", "user", u.ID)
		util.WriteCreated(w, u)
	}
}

// ------------------------------------------------------------ fee policy

func handleGetFeePolicy(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		yearID, err := yearParam(r, a, schoolID, true)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		p, err := a.FeesService.GetPolicy(r.Context(), schoolID, yearID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, p)
	}
}

func handlePutFeePolicy(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		yearID, err := yearParam(r, a, schoolID, true)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.PolicyRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		p, err := a.FeesService.SavePolicy(r.Context(), schoolID, yearID, actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "FEE_POLICY_SAVED", "fee_policy", p.ID)
		util.WriteOK(w, p)
	}
}

// ------------------------------------------------------------- fee plans

func handleCreateFeePlan(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.CreatePlanRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		refs := []ref{refOf(repository.ResAcademicYear, req.AcademicYearID), refOf(repository.ResFeeItem, req.FeeItemID)}
		for _, c := range req.ClassIDs {
			refs = append(refs, refOf(repository.ResClass, c))
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		p, err := a.FeesService.CreatePlan(r.Context(), schoolID, actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "FEE_PLAN_CREATED", "fee_plan", p.ID)
		util.WriteCreated(w, p)
	}
}

func handleListFeePlans(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		yearID, err := yearParam(r, a, schoolID, false)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.FeesService.ListPlans(r.Context(), schoolID, yearID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleDeleteFeePlan(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["fee_plan_id"]
		if err := a.FeesService.DeletePlan(r.Context(), schoolID, mux.Vars(r)["fee_plan_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "FEE_PLAN_DELETED", "fee_plan", id)
		util.WriteNoContent(w)
	}
}

func handleGenerateFeePlan(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["fee_plan_id"]
		res, err := a.FeesService.GeneratePlan(r.Context(), schoolID, mux.Vars(r)["fee_plan_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "FEE_PLAN_GENERATED", "fee_plan", id)
		util.WriteOK(w, res)
	}
}

// handleAddFeePlanClasses handles POST .../fee-plans/{fee_plan_id}/classes:
// add divisions (by id or by standard) to a plan, e.g. one opened mid-year.
func handleAddFeePlanClasses(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.AddPlanClassesRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		refs := []ref{}
		for _, c := range req.ClassIDs {
			refs = append(refs, refOf(repository.ResClass, c))
		}
		if err := own(r.Context(), a, schoolID, refs...); err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["fee_plan_id"]
		p, err := a.FeesService.AddPlanClasses(r.Context(), schoolID, id, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "FEE_PLAN_CLASSES_ADDED", "fee_plan", id)
		util.WriteOK(w, p)
	}
}

// handleUnbilledDivisions handles GET .../fees/unbilled-divisions: divisions
// with students that no fee plan of the year charges.
func handleUnbilledDivisions(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		yearID, err := yearParam(r, a, schoolID, true)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.FeesService.UnbilledDivisions(r.Context(), schoolID, yearID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// ----------------------------------------------------------- concessions

func handleCreateConcessionType(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.ConcessionTypeRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, refPtr(repository.ResFeeItem, req.FeeItemID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		t, err := a.FeesService.CreateConcessionType(r.Context(), schoolID, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "CONCESSION_TYPE_CREATED", "fee_concession_type", t.ID)
		util.WriteCreated(w, t)
	}
}

func handleListConcessionTypes(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.FeesService.ListConcessionTypes(r.Context(), schoolID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleDeleteConcessionType(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["concession_type_id"]
		if err := a.FeesService.DeleteConcessionType(r.Context(), schoolID, mux.Vars(r)["concession_type_id"]); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "CONCESSION_TYPE_DELETED", "fee_concession_type", id)
		util.WriteNoContent(w)
	}
}

func handleGrantConcession(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.GrantConcessionRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.FeesService.GrantConcession(r.Context(), schoolID, studentID, actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "CONCESSION_GRANTED", "student_concession", c.ID)
		util.WriteCreated(w, c)
	}
}

func handleListStudentConcessions(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.FeesService.StudentConcessions(r.Context(), schoolID, studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		nameConcessions(r.Context(), a, schoolID, rows)
		util.WriteOK(w, rows)
	}
}

func handleRevokeConcession(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["concession_id"]
		if err := a.FeesService.RevokeConcession(r.Context(), schoolID, studentID, id); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "CONCESSION_REVOKED", "student_concession", id)
		util.WriteNoContent(w)
	}
}

// -------------------------------------------------------------- payments

func handleCollectPayment(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.CollectRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		p, err := a.FeesService.Collect(r.Context(), schoolID, studentID, actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "FEE_PAYMENT_COLLECTED", "fee_payment", p.ID)
		util.WriteCreated(w, p)
	}
}

func handleListStudentPayments(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, studentID, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.FeesService.StudentPayments(r.Context(), schoolID, studentID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

func handleDayBook(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		from, err := queryDate(r, "from", today())
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		to, err := queryDate(r, "to", from)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		q := r.URL.Query()
		if err := own(r.Context(), a, schoolID, refOf(repository.ResUser, q.Get("collectedBy"))); err != nil {
			util.WriteError(w, r, err)
			return
		}
		b, err := a.FeesService.DayBook(r.Context(), schoolID, fees.DayBookFilter{From: from, To: to, Mode: q.Get("mode"), CollectedBy: q.Get("collectedBy")})
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, b)
	}
}

// handleGetReceipt serves a payment's receipt (JSON, or PDF when asPDF) to
// staff, accountants, teachers and the student or a linked parent.
func handleGetReceipt(a *app.App, asPDF bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		p, err := a.FeesService.Payment(r.Context(), schoolID, mux.Vars(r)["payment_id"])
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := CanAccessStudent(r.Context(), a, ClaimsFromContext(r.Context()), p.StudentUserID); err != nil {
			// Do not reveal that the payment exists.
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrNotFound, "payment not found"))
			return
		}
		rc, err := a.FeesService.Receipt(r.Context(), schoolID, p.ID)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if asPDF {
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", `inline; filename="receipt.pdf"`)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(fees.ReceiptPDF(rc))
			return
		}
		util.WriteOK(w, rc)
	}
}

func handleReversePayment(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.ReverseRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		p, err := a.FeesService.Reverse(r.Context(), schoolID, mux.Vars(r)["payment_id"], actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, "FEE_PAYMENT_REVERSED", "fee_payment", p.ID)
		util.WriteOK(w, p)
	}
}

func handleWaiveFee(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req fees.WaiveRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		sf, err := a.FeesService.Waive(r.Context(), schoolID, mux.Vars(r)["student_fee_id"], actorID(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		action := "FEE_WAIVED"
		if req.LateFeeOnly {
			action = "LATE_FEE_WAIVED"
		}
		recordAudit(r, a, action, "student_fee", sf.ID)
		util.WriteOK(w, sf)
	}
}

func handleApplyLateFees(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		asOf, err := queryDate(r, "asOf", today())
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		res, err := a.FeesService.ApplyLateFees(r.Context(), schoolID, asOf)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, res)
	}
}

func handleOutstanding(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		classID := r.URL.Query().Get("classId")
		if err := own(r.Context(), a, schoolID, refOf(repository.ResClass, classID)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		asOf, err := queryDate(r, "asOf", today())
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rep, err := a.FeesService.Outstanding(r.Context(), schoolID, classID, asOf)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		// Parent contacts for fee reminders, for students with dues only.
		ids := make([]string, len(rep.Students))
		for i, st := range rep.Students {
			ids[i] = st.UserID
		}
		contacts, err := a.ParentRepo.ContactsOf(r.Context(), schoolID, ids)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		for i := range rep.Students {
			rep.Students[i].Parents = contacts[rep.Students[i].UserID]
			if rep.Students[i].Parents == nil {
				rep.Students[i].Parents = []repository.ParentContact{}
			}
		}
		util.WriteOK(w, rep)
	}
}
