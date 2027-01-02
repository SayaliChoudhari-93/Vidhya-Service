package learning

// A school buys the Premium package (docs/product/learning.md, "The
// Premium package").
//
// Prices: the platform's price list (by default Rs. 20,000, 40,000 and
// 50,000 for 1, 2 and 3 years) applies to every school, unless the platform
// admin gives a school its own prices (a concession, with a reason). Only
// the platform admin sets either.
//
// Ordering: the principal (or the admin for the school) picks 1, 2 or 3
// years; the amount is fixed then. The principal pays the company by UPI
// and gives the reference, used once; the platform admin checks the money
// arrived and approves. Approval extends the school's package, after its
// current end when it is still on, in the same transaction as the order,
// and only once (a second approval finds the order already moved). The
// package then ends by itself after its last day.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/familynotify"
)

// NotifyPackageDecided is the notice kind sent to the principals.
const NotifyPackageDecided = "PREMIUM_PACKAGE_DECIDED"

// maxPackageYearsAhead: a package never runs more than this many years
// from today.
const maxPackageYearsAhead = 5

// PackagePlan is one plan with the school's price.
type PackagePlan struct {
	Years      int    `json:"years"`
	PricePaise int    `json:"pricePaise"`
	Price      string `json:"price"`
	ListPaise  int    `json:"listPricePaise"`
	ListPrice  string `json:"listPrice"`
	Discounted bool   `json:"discounted"`
}

// PriceList is the platform's price list.
type PriceList struct {
	Plans []PackagePlan `json:"plans"`
}

// PriceListRequest sets the price list, in paise.
type PriceListRequest struct {
	Price1YPaise int `json:"price1yPaise"`
	Price2YPaise int `json:"price2yPaise"`
	Price3YPaise int `json:"price3yPaise"`
}

// SchoolPriceRequest sets a school's own prices, in paise. A missing price
// is the price list's; all missing removes the school's prices. A reason is
// needed when any is set.
type SchoolPriceRequest struct {
	Price1YPaise *int   `json:"price1yPaise"`
	Price2YPaise *int   `json:"price2yPaise"`
	Price3YPaise *int   `json:"price3yPaise"`
	Reason       string `json:"reason,omitempty"`
}

// PackageOrderRequest orders the package.
type PackageOrderRequest struct {
	Years int    `json:"years"`
	Note  string `json:"note,omitempty"`
}

// PackageOrderView is an order as shown.
type PackageOrderView struct {
	model.PackageOrder
	SchoolName    string      `json:"schoolName,omitempty"`
	Amount        string      `json:"amount"`
	ListPrice     string      `json:"listPrice"`
	OrderedByName string      `json:"orderedByName,omitempty"`
	DecidedByName string      `json:"decidedByName,omitempty"`
	StartsOn      string      `json:"startsOn,omitempty"`
	EndsOn        string      `json:"endsOn,omitempty"`
	Payment       *ProPayment `json:"payment,omitempty"`
}

var maxPlanPaise = [3]int{100000000, 200000000, 300000000}

func checkPrice(years, paise int) error {
	if paise < MinProPricePaise || paise > maxPlanPaise[years-1] {
		return bad(fmt.Sprintf("the %d-year price must be between Rs. 1 and %s", years, Rupees(maxPlanPaise[years-1])))
	}
	return nil
}

// plans is the school's price of each plan (list: the price list).
func plans(list [3]int, own *model.SchoolPackagePrice) []PackagePlan {
	var mine [3]*int
	if own != nil {
		mine = [3]*int{own.Price1Y, own.Price2Y, own.Price3Y}
	}
	out := make([]PackagePlan, 0, 3)
	for i := 0; i < 3; i++ {
		p := list[i]
		if mine[i] != nil {
			p = *mine[i]
		}
		out = append(out, PackagePlan{Years: i + 1, PricePaise: p, Price: Rupees(p), ListPaise: list[i], ListPrice: Rupees(list[i]), Discounted: p < list[i]})
	}
	return out
}

// PackagePriceList is the platform's price list (the admin).
func (s *Service) PackagePriceList(ctx context.Context, v Viewer) (*PriceList, error) {
	if v.Role != model.RoleAdmin {
		return nil, apperrors.ErrForbidden
	}
	list, err := s.repo.PackagePriceList(ctx)
	if err != nil {
		return nil, err
	}
	return &PriceList{Plans: plans(list, nil)}, nil
}

// SetPackagePriceList sets the platform's price list: the admin only. Open
// orders keep the amount they were placed at.
func (s *Service) SetPackagePriceList(ctx context.Context, v Viewer, req PriceListRequest) (*PriceList, error) {
	if v.Role != model.RoleAdmin {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the platform admin sets Premium package prices")
	}
	prices := [3]int{req.Price1YPaise, req.Price2YPaise, req.Price3YPaise}
	for i, p := range prices {
		if err := checkPrice(i+1, p); err != nil {
			return nil, err
		}
	}
	if err := s.repo.SavePackagePriceList(ctx, prices, v.UserID, s.now().UTC()); err != nil {
		return nil, err
	}
	return &PriceList{Plans: plans(prices, nil)}, nil
}

// SetSchoolPackagePrice gives a school its own prices, or removes them:
// the admin only. Open orders keep the amount they were placed at.
func (s *Service) SetSchoolPackagePrice(ctx context.Context, schoolID string, v Viewer, req SchoolPriceRequest) (*Package, error) {
	if v.Role != model.RoleAdmin {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the platform admin sets a school's Premium package prices")
	}
	reason, err := text(req.Reason, "reason", 0, 400)
	if err != nil {
		return nil, err
	}
	own := [3]*int{req.Price1YPaise, req.Price2YPaise, req.Price3YPaise}
	var row *model.SchoolPackagePrice
	for i, p := range own {
		if p == nil {
			continue
		}
		if err := checkPrice(i+1, *p); err != nil {
			return nil, err
		}
		if row == nil {
			by := v.UserID
			row = &model.SchoolPackagePrice{SchoolID: schoolID, UpdatedBy: &by, UpdatedAt: s.now().UTC()}
		}
	}
	if row != nil {
		if reason == "" {
			return nil, bad("give the reason for this school's prices (for example: government school)")
		}
		row.Price1Y, row.Price2Y, row.Price3Y, row.Reason = own[0], own[1], own[2], reason
	}
	if err := s.repo.SaveSchoolPackagePrice(ctx, schoolID, row); err != nil {
		return nil, err
	}
	return s.PremiumPackage(ctx, schoolID, v)
}

// schoolPlans is the school's plans with their prices now, and whether the
// school has its own prices.
func (s *Service) schoolPlans(ctx context.Context, schoolID string) ([]PackagePlan, *model.SchoolPackagePrice, error) {
	list, err := s.repo.PackagePriceList(ctx)
	if err != nil {
		return nil, nil, err
	}
	own, err := s.repo.SchoolPackagePrice(ctx, schoolID)
	if err != nil {
		return nil, nil, err
	}
	return plans(list, own), own, nil
}

// packageEnd is when the package would end if an order of years were
// approved today: it starts today, or the day after the current end while
// the package is still on.
func (s *Service) packageEnd(p *model.PremiumPackage, years int) (start, end time.Time) {
	today := daily.Today(s.now())
	start = today
	if p.ActiveOn(today) {
		start = p.Until.AddDate(0, 0, 1)
	}
	return start, start.AddDate(years, 0, -1)
}

func mayOrder(v Viewer) bool { return v.Role == model.RolePrincipal || v.Role == model.RoleAdmin }

// OrderPackage places a school's order: the principal, or the admin for
// the school. One open order at a time.
func (s *Service) OrderPackage(ctx context.Context, schoolID string, v Viewer, req PackageOrderRequest) (*PackageOrderView, error) {
	if !mayOrder(v) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal orders the Premium package")
	}
	if req.Years < 1 || req.Years > 3 {
		return nil, bad("years must be 1, 2 or 3")
	}
	note, err := text(req.Note, "note", 0, 400)
	if err != nil {
		return nil, err
	}
	open, err := s.repo.OpenPackageOrder(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	if open != nil {
		return nil, conflict("the school already has an order waiting for payment or approval; cancel it or wait for the decision")
	}
	pkg, err := s.repo.PremiumPackage(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	if _, end := s.packageEnd(pkg, req.Years); end.After(daily.Today(s.now()).AddDate(maxPackageYearsAhead, 0, 0)) {
		return nil, conflict(fmt.Sprintf("the package would run past %d years from today; order fewer years, or later", maxPackageYearsAhead))
	}
	ps, _, err := s.schoolPlans(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	plan := ps[req.Years-1]
	now := s.now().UTC()
	by := v.UserID
	o := &model.PackageOrder{ID: uuid.NewString(), SchoolID: schoolID, Years: req.Years, AmountPaise: plan.PricePaise, ListPricePaise: plan.ListPaise,
		Status: model.OrderAwaitingPayment, Note: note, OrderedBy: &by, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.CreatePackageOrder(ctx, o); err != nil {
		return nil, err
	}
	return s.orderView(ctx, o, false)
}

// schoolOrder loads an order of the school (404 for another school's).
func (s *Service) schoolOrder(ctx context.Context, schoolID, id string) (*model.PackageOrder, error) {
	o, err := s.repo.PackageOrder(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && o.SchoolID != schoolID) {
		return nil, notFound("order")
	}
	return o, err
}

// move writes an order still in from; a lost race is a conflict.
func (s *Service) move(ctx context.Context, o *model.PackageOrder, from string, pkg *model.PremiumPackage) error {
	err := s.repo.MovePackageOrder(ctx, o, from, pkg)
	if errors.Is(err, repository.ErrStale) {
		return conflict("this order was changed meanwhile; reload it")
	}
	return err
}

// SubmitPackagePayment records that the order was paid, with its UPI
// reference (used once), and sends it to the platform admin.
func (s *Service) SubmitPackagePayment(ctx context.Context, schoolID, id string, v Viewer, req ProPaymentRequest) (*PackageOrderView, error) {
	if !mayOrder(v) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal pays for the Premium package")
	}
	o, err := s.schoolOrder(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if o.Status != model.OrderAwaitingPayment {
		return nil, conflict("the order is paid once, after ordering; this order is " + strings.ToLower(strings.ReplaceAll(o.Status, "_", " ")))
	}
	mode, ref, err := s.paymentRef(req.Reference, "the Premium package")
	if err != nil {
		return nil, err
	}
	used, err := s.repo.PaymentRefUsed(ctx, ref, o.ID)
	if err != nil {
		return nil, err
	}
	if used {
		return nil, conflict("this payment reference was already given for another payment")
	}
	now := s.now().UTC()
	by := v.UserID
	o.Status, o.PaymentMode, o.PaymentRef, o.PaymentSubmittedAt, o.PaymentSubmittedBy, o.UpdatedAt =
		model.OrderPaymentSubmitted, &mode, &ref, &now, &by, now
	if err := s.move(ctx, o, model.OrderAwaitingPayment, nil); err != nil {
		return nil, err
	}
	return s.orderView(ctx, o, false)
}

// CancelPackageOrder cancels an order not paid yet (after paying, the
// platform admin decides).
func (s *Service) CancelPackageOrder(ctx context.Context, schoolID, id string, v Viewer) (*PackageOrderView, error) {
	if !mayOrder(v) {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal cancels a Premium package order")
	}
	o, err := s.schoolOrder(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	if o.Status != model.OrderAwaitingPayment {
		return nil, conflict("only an order not paid yet can be cancelled; after paying, Vidhya decides")
	}
	o.Status, o.UpdatedAt = model.OrderCancelled, s.now().UTC()
	if err := s.move(ctx, o, model.OrderAwaitingPayment, nil); err != nil {
		return nil, err
	}
	return s.orderView(ctx, o, false)
}

// SchoolPackageOrders is the school's orders, newest first.
func (s *Service) SchoolPackageOrders(ctx context.Context, schoolID string, v Viewer) ([]PackageOrderView, error) {
	if !mayOrder(v) {
		return nil, apperrors.ErrForbidden
	}
	rows, err := s.repo.PackageOrders(ctx, schoolID, "")
	if err != nil {
		return nil, err
	}
	return s.orderViews(ctx, rows, false)
}

// AdminPackageOrders is every school's orders (the admin), optionally of
// one status.
func (s *Service) AdminPackageOrders(ctx context.Context, v Viewer, status string) ([]PackageOrderView, error) {
	if v.Role != model.RoleAdmin {
		return nil, apperrors.ErrForbidden
	}
	status = strings.ToUpper(strings.TrimSpace(status))
	switch status {
	case "", model.OrderAwaitingPayment, model.OrderPaymentSubmitted, model.OrderApproved, model.OrderRejected, model.OrderCancelled:
	default:
		return nil, bad("status must be AWAITING_PAYMENT, PAYMENT_SUBMITTED, APPROVED, REJECTED or CANCELLED")
	}
	rows, err := s.repo.PackageOrders(ctx, "", status)
	if err != nil {
		return nil, err
	}
	return s.orderViews(ctx, rows, true)
}

// DecidePackageOrder approves (after the payment reference was given) or
// refuses (with a reason) an order: the platform admin only. Approval
// extends the school's package; the principals are told in the app.
func (s *Service) DecidePackageOrder(ctx context.Context, id string, v Viewer, to string, req ProDecideRequest) (*PackageOrderView, error) {
	if v.Role != model.RoleAdmin {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the platform admin decides Premium package orders")
	}
	o, err := s.repo.PackageOrder(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound("order")
	}
	if err != nil {
		return nil, err
	}
	reason, err := text(req.Reason, "reason", 0, 400)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	by := v.UserID
	from := o.Status
	var pkg *model.PremiumPackage
	switch to {
	case model.OrderApproved:
		if o.Status != model.OrderPaymentSubmitted {
			return nil, conflict("approve only after the payment reference is given, and once")
		}
		cur, err := s.repo.PremiumPackage(ctx, o.SchoolID)
		if err != nil {
			return nil, err
		}
		start, end := s.packageEnd(cur, o.Years)
		if end.After(daily.Today(s.now()).AddDate(maxPackageYearsAhead+1, 0, 0)) {
			return nil, conflict("the package would run too far ahead; refuse the order and refund")
		}
		pkg = &model.PremiumPackage{SchoolID: o.SchoolID, Until: &end, UpdatedBy: &by, UpdatedAt: now,
			Note: clipRunes(fmt.Sprintf("Order of %d year(s), paid %s, ref %s", o.Years, Rupees(o.AmountPaise), deref(o.PaymentRef)), 400)}
		o.StartsOn, o.EndsOn = &start, &end
	case model.OrderRejected:
		if !o.Open() {
			return nil, conflict("only an order waiting for payment or approval can be refused")
		}
		if reason == "" {
			return nil, bad("give the reason (for example: payment not received); the principal sees it")
		}
	default:
		return nil, bad("unknown decision")
	}
	o.Status, o.Reason, o.DecidedBy, o.DecidedAt, o.UpdatedAt = to, reason, &by, &now, now
	if err := s.move(ctx, o, from, pkg); err != nil {
		return nil, err
	}
	view, err := s.orderView(ctx, o, true)
	if err != nil {
		return nil, err
	}
	if s.notify != nil {
		if to2, err := s.repo.Principals(ctx, o.SchoolID); err == nil && len(to2) > 0 {
			body := fmt.Sprintf("Your order for %d year(s) of the Premium package (%s) was not approved.", o.Years, view.Amount)
			if to == model.OrderApproved {
				body = fmt.Sprintf("Your order for %d year(s) of the Premium package (%s) is approved. Every student can watch the premium courses until %s.",
					o.Years, view.Amount, view.EndsOn)
			}
			if reason != "" {
				body += "\n\nReason: " + reason
			}
			_, _ = s.notify.People(ctx, o.SchoolID, to2, familynotify.Notice{Kind: NotifyPackageDecided,
				Title: "Premium package", Body: body, LinkType: "PREMIUM_PACKAGE", LinkID: o.ID, InAppOnly: true})
		}
	}
	return view, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *Service) orderView(ctx context.Context, o *model.PackageOrder, withSchool bool) (*PackageOrderView, error) {
	rows, err := s.orderViews(ctx, []model.PackageOrder{*o}, withSchool)
	if err != nil {
		return nil, err
	}
	return &rows[0], nil
}

func (s *Service) orderViews(ctx context.Context, rows []model.PackageOrder, withSchool bool) ([]PackageOrderView, error) {
	users := []string{}
	schools := map[string]string{}
	for _, o := range rows {
		if o.OrderedBy != nil {
			users = append(users, *o.OrderedBy)
		}
		if o.DecidedBy != nil {
			users = append(users, *o.DecidedBy)
		}
		if _, ok := schools[o.SchoolID]; !ok {
			n, err := s.repo.SchoolName(ctx, o.SchoolID)
			if err != nil {
				return nil, err
			}
			schools[o.SchoolID] = n
		}
	}
	names, err := s.repo.Names(ctx, users)
	if err != nil {
		return nil, err
	}
	out := make([]PackageOrderView, 0, len(rows))
	for _, o := range rows {
		v := PackageOrderView{PackageOrder: o, Amount: Rupees(o.AmountPaise), ListPrice: Rupees(o.ListPricePaise)}
		if withSchool {
			v.SchoolName = schools[o.SchoolID]
		}
		if o.OrderedBy != nil {
			v.OrderedByName = names[*o.OrderedBy]
		}
		if o.DecidedBy != nil {
			v.DecidedByName = names[*o.DecidedBy]
		}
		if o.StartsOn != nil {
			v.StartsOn = o.StartsOn.Format("2006-01-02")
		}
		if o.EndsOn != nil {
			v.EndsOn = o.EndsOn.Format("2006-01-02")
		}
		if o.Status == model.OrderAwaitingPayment {
			v.Payment = s.proPayment(o.AmountPaise, "Vidhya Premium package: "+schools[o.SchoolID])
		}
		out = append(out, v)
	}
	return out, nil
}
