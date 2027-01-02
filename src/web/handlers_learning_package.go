package web

// The school buys the Premium package (services/learning/package_order.go).
//
// Prices are the platform admin's alone: the price list for every school
// and a school's own prices (a concession). The principal orders 1 to 3
// years, pays by UPI with the reference and may cancel before paying; the
// platform admin approves or refuses. The package is the school's own
// business with the company, so, unlike Premium Pro, these steps stay in
// the school's audit trail (the admin's decision included).

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/learning"
	"vidhya-service/src/util"
)

// Audit actions of the Premium package purchase.
const (
	ActionPackagePriceListSet   = "PREMIUM_PACKAGE_PRICE_LIST_SET"
	ActionPackageSchoolPriceSet = "PREMIUM_PACKAGE_SCHOOL_PRICE_SET"
	ActionPackageOrdered        = "PREMIUM_PACKAGE_ORDERED"
	ActionPackagePaid           = "PREMIUM_PACKAGE_PAYMENT_SUBMITTED"
	ActionPackageCancelled      = "PREMIUM_PACKAGE_ORDER_CANCELLED"
	ActionPackageApproved       = "PREMIUM_PACKAGE_ORDER_APPROVED"
	ActionPackageRejected       = "PREMIUM_PACKAGE_ORDER_REJECTED"
)

// packageAudit is what the audit log keeps of an order step.
type packageAudit struct {
	SchoolID    string  `json:"schoolId"`
	Years       int     `json:"years"`
	AmountPaise int     `json:"amountPaise"`
	ListPaise   int     `json:"listPricePaise"`
	Status      string  `json:"status"`
	PaymentMode *string `json:"paymentMode,omitempty"`
	PaymentRef  *string `json:"paymentRef,omitempty"`
	EndsOn      string  `json:"endsOn,omitempty"`
}

func packageAuditOf(o *learning.PackageOrderView) packageAudit {
	return packageAudit{SchoolID: o.SchoolID, Years: o.Years, AmountPaise: o.AmountPaise, ListPaise: o.ListPricePaise,
		Status: o.Status, PaymentMode: o.PaymentMode, PaymentRef: o.PaymentRef, EndsOn: o.EndsOn}
}

// recordSchoolAudit writes a named event to a school's trail, for a route
// whose path carries no school (the admin's decision on an order).
func recordSchoolAudit(r *http.Request, a *app.App, schoolID, action, entityType, entityID string, after interface{}) {
	row := &model.AuditLog{
		Action: action, EntityType: entityType, EntityID: entityID, SchoolID: &schoolID,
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

// ------------------------------------------------------------- prices ---

// handlePackagePriceList handles GET /v1/learning/premium-package-prices.
func handlePackagePriceList(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := a.LearningService.PackagePriceList(r.Context(), learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleSetPackagePriceList handles PUT /v1/learning/premium-package-prices:
// the admin sets the price list for every school.
func handleSetPackagePriceList(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req learning.PriceListRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		before, err := a.LearningService.PackagePriceList(r.Context(), learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.SetPackagePriceList(r.Context(), learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAuditChange(r, a, ActionPackagePriceListSet, "premium_package_prices", "platform", before, out)
		util.WriteOK(w, out)
	}
}

// handleSetSchoolPackagePrice handles PUT
// /v1/schools/{school_id}/premium-package/prices: the admin gives a school
// its own prices (a concession), or removes them.
func handleSetSchoolPackagePrice(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.SchoolPriceRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		before, err := a.LearningService.PremiumPackage(r.Context(), schoolID, learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.SetSchoolPackagePrice(r.Context(), schoolID, learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAuditChange(r, a, ActionPackageSchoolPriceSet, "premium_package_prices", schoolID,
			map[string]interface{}{"plans": before.Plans, "ownPrices": before.OwnPrices},
			map[string]interface{}{"plans": out.Plans, "ownPrices": out.OwnPrices, "reason": out.PriceReason})
		util.WriteOK(w, out)
	}
}

// ---------------------------------------------------- the school orders ---

// handleSchoolPackageOrders handles GET
// /v1/schools/{school_id}/premium-package/orders.
func handleSchoolPackageOrders(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.LearningService.SchoolPackageOrders(r.Context(), schoolID, learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleOrderPackage handles POST
// /v1/schools/{school_id}/premium-package/orders: the principal orders.
func handleOrderPackage(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.PackageOrderRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.OrderPackage(r.Context(), schoolID, learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAuditChange(r, a, ActionPackageOrdered, "premium_package_order", out.ID, nil, packageAuditOf(out))
		util.WriteCreated(w, out)
	}
}

// handlePackagePayment handles POST
// /v1/schools/{school_id}/premium-package/orders/{order_id}/payment.
func handlePackagePayment(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.ProPaymentRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["order_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResPackageOrder, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.SubmitPackagePayment(r.Context(), schoolID, id, learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAuditChange(r, a, ActionPackagePaid, "premium_package_order", id, nil, packageAuditOf(out))
		util.WriteOK(w, out)
	}
}

// handleCancelPackageOrder handles POST
// /v1/schools/{school_id}/premium-package/orders/{order_id}/cancel.
func handleCancelPackageOrder(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["order_id"]
		if err := own(r.Context(), a, schoolID, refOf(repository.ResPackageOrder, id)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.CancelPackageOrder(r.Context(), schoolID, id, learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAuditChange(r, a, ActionPackageCancelled, "premium_package_order", id, nil, packageAuditOf(out))
		util.WriteOK(w, out)
	}
}

// ------------------------------------------------ the admin decides ---

// handleAdminPackageOrders handles GET /v1/learning/premium-package-orders.
func handleAdminPackageOrders(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := a.LearningService.AdminPackageOrders(r.Context(), learningViewer(r), r.URL.Query().Get("status"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleDecidePackageOrder handles POST
// /v1/learning/premium-package-orders/{order_id}/approve|reject.
func handleDecidePackageOrder(a *app.App, to string) http.HandlerFunc {
	action := map[string]string{model.OrderApproved: ActionPackageApproved, model.OrderRejected: ActionPackageRejected}[to]
	return func(w http.ResponseWriter, r *http.Request) {
		var req learning.ProDecideRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["order_id"]
		out, err := a.LearningService.DecidePackageOrder(r.Context(), id, learningViewer(r), to, req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordSchoolAudit(r, a, out.SchoolID, action, "premium_package_order", id, packageAuditOf(out))
		util.WriteOK(w, out)
	}
}
