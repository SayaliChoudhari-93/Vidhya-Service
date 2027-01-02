package learning

// The platform's paid learning: the school's Premium package and Premium
// Pro courses (docs/product/learning.md, "Premium and Premium Pro").
//
// Premium package: the platform admin switches it on for a school until a
// day; while it lasts, every student of the school watches the platform's
// PREMIUM courses free (the school pays the company, outside the app).
//
// Premium Pro: the company's own revenue. A student enrols in a course; the
// fee is fixed then (the course's price). The student, or a parent of the
// student, pays the company and gives the payment reference. The platform
// admin checks the money arrived and approves; only then do the videos play.
// The school's staff see none of it: the enrolments are in their own table,
// which no school route reads, every write goes through a /v1/learning/pro
// route (its audit entry carries no school) and notices are in-app only
// (no email sits in the school's outbox).

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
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

// MinProPricePaise is the lowest Premium Pro fee (₹1).
const MinProPricePaise = 100

// Notice kinds of Premium Pro.
const NotifyProDecided = "PRO_ENROLMENT_DECIDED"

var (
	upiIDPattern  = regexp.MustCompile(`^[a-zA-Z0-9._-]{2,256}@[a-zA-Z]{2,64}$`)
	paymentRefPat = regexp.MustCompile(`^[A-Z0-9-]{6,40}$`)
)

// ValidUPIID reports whether s looks like a UPI ID (name@bank).
func ValidUPIID(s string) bool { return upiIDPattern.MatchString(s) }

// SetProPayee sets where Premium Pro fees are paid: the company's UPI ID
// and the name shown with it. Empty: not set up (only the demo gateway
// then takes a payment).
func (s *Service) SetProPayee(upiID, name string) { s.proUPI, s.proPayee = upiID, name }

// ProPayment says how to pay a Premium Pro fee.
type ProPayment struct {
	AmountPaise int    `json:"amountPaise"`
	Amount      string `json:"amount"`
	// UPIID and Payee: pay the company here, then give the reference.
	UPIID string `json:"upiId,omitempty"`
	Payee string `json:"payee,omitempty"`
	// Link is a upi:// link that opens a UPI app with the amount filled in.
	Link string `json:"link,omitempty"`
	// Demo: a test payment (no money moves); the admin still approves.
	Demo bool `json:"demo,omitempty"`
	// Ready is false when no way to pay is set up yet.
	Ready bool `json:"ready"`
}

// proPayment says how to pay amount; note goes in the UPI link.
func (s *Service) proPayment(amount int, note string) *ProPayment {
	p := &ProPayment{AmountPaise: amount, Amount: Rupees(amount), Demo: s.gateway == GatewayDemo}
	if s.proUPI != "" {
		p.UPIID, p.Payee = s.proUPI, s.proPayee
		q := url.Values{}
		q.Set("pa", s.proUPI)
		if s.proPayee != "" {
			q.Set("pn", s.proPayee)
		}
		q.Set("am", fmt.Sprintf("%d.%02d", amount/100, amount%100))
		q.Set("cu", "INR")
		q.Set("tn", clipRunes(note, 60))
		p.Link = "upi://pay?" + q.Encode()
	}
	p.Ready = p.UPIID != "" || p.Demo
	return p
}

// paymentRef checks a payment reference (UPI UTR) and gives the mode it
// was paid by. With the demo gateway an empty one is a test payment.
func (s *Service) paymentRef(reference, what string) (mode, ref string, err error) {
	ref = strings.ToUpper(strings.Join(strings.Fields(reference), ""))
	mode = "UPI"
	switch {
	case ref == "" && s.gateway == GatewayDemo:
		return "DEMO", "DEMO-" + strings.TrimPrefix(s.receiptNo(), "LC-"), nil
	case ref == "":
		return "", "", bad("give the UPI transaction reference (UTR, 12 digits) of your payment")
	case !paymentRefPat.MatchString(ref):
		return "", "", bad("the payment reference is 6 to 40 letters, digits or dashes (a UPI UTR is 12 digits)")
	case s.proUPI == "" && s.gateway != GatewayDemo:
		return "", "", apperrors.New(409, "PAYMENT_NOT_SET_UP", "payments for "+what+" are not set up yet; please try again later")
	}
	return mode, ref, nil
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// ------------------------------------------------------ premium package ---

// Package is a school's Premium package as shown.
type Package struct {
	SchoolID   string     `json:"schoolId"`
	SchoolName string     `json:"schoolName,omitempty"`
	Until      *string    `json:"until,omitempty"` // YYYY-MM-DD, the last day included
	Active     bool       `json:"active"`
	Note       string     `json:"note,omitempty"`
	UpdatedAt  *time.Time `json:"updatedAt,omitempty"`
	// Plans: what the school pays now for 1, 2 or 3 years (its own price
	// where the admin gave one, else the price list's).
	Plans []PackagePlan `json:"plans,omitempty"`
	// OwnPrices: the admin gave the school its own prices. PriceReason is
	// why; only the platform admin sees it.
	OwnPrices   bool   `json:"ownPrices,omitempty"`
	PriceReason string `json:"priceReason,omitempty"`
	// OpenOrder: the school's order waiting for payment or approval.
	OpenOrder *PackageOrderView `json:"openOrder,omitempty"`
}

func (s *Service) packageView(schoolID, name string, p *model.PremiumPackage) Package {
	out := Package{SchoolID: schoolID, SchoolName: name}
	if p != nil {
		out.Note = p.Note
		if p.Until != nil {
			d := p.Until.Format("2006-01-02")
			out.Until = &d
		}
		out.Active = p.ActiveOn(daily.Today(s.now()))
		if !p.UpdatedAt.IsZero() {
			t := p.UpdatedAt
			out.UpdatedAt = &t
		}
	}
	return out
}

// PremiumPackage is a school's package with its prices and open order
// (the admin, or the school's principal).
func (s *Service) PremiumPackage(ctx context.Context, schoolID string, v Viewer) (*Package, error) {
	p, err := s.repo.PremiumPackage(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	name, err := s.repo.SchoolName(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	out := s.packageView(schoolID, name, p)
	plans, own, err := s.schoolPlans(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	out.Plans, out.OwnPrices = plans, own != nil
	if own != nil && v.Role == model.RoleAdmin {
		out.PriceReason = own.Reason
	}
	if o, err := s.repo.OpenPackageOrder(ctx, schoolID); err != nil {
		return nil, err
	} else if o != nil {
		if out.OpenOrder, err = s.orderView(ctx, o, false); err != nil {
			return nil, err
		}
	}
	return &out, nil
}

// PackageRequest sets a school's Premium package. Until "" (or absent)
// switches it off.
type PackageRequest struct {
	Until *string `json:"until"`
	Note  string  `json:"note,omitempty"`
}

// SetPremiumPackage switches a school's package on until a day, or off.
// The platform admin only.
func (s *Service) SetPremiumPackage(ctx context.Context, schoolID string, v Viewer, req PackageRequest) (*Package, error) {
	if v.Role != model.RoleAdmin {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the platform admin sets a school's Premium package")
	}
	note, err := text(req.Note, "note", 0, 400)
	if err != nil {
		return nil, err
	}
	p := &model.PremiumPackage{SchoolID: schoolID, Note: note, UpdatedAt: s.now().UTC()}
	by := v.UserID
	p.UpdatedBy = &by
	if req.Until != nil && strings.TrimSpace(*req.Until) != "" {
		d, err := time.Parse("2006-01-02", strings.TrimSpace(*req.Until))
		if err != nil {
			return nil, bad("until must be a day, YYYY-MM-DD")
		}
		if d.Before(daily.Today(s.now())) {
			return nil, bad("until must be today or later; send no date to switch the package off")
		}
		if d.After(daily.Today(s.now()).AddDate(5, 0, 0)) {
			return nil, bad("until can be at most 5 years ahead")
		}
		p.Until = &d
	}
	if err := s.repo.SavePremiumPackage(ctx, p); err != nil {
		return nil, err
	}
	return s.PremiumPackage(ctx, schoolID, v)
}

// PremiumPackages lists every school with its package and prices (the
// admin).
func (s *Service) PremiumPackages(ctx context.Context) ([]Package, error) {
	schools, err := s.repo.SchoolNames(ctx)
	if err != nil {
		return nil, err
	}
	pkgs, err := s.repo.PremiumPackages(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.repo.PackagePriceList(ctx)
	if err != nil {
		return nil, err
	}
	own, err := s.repo.SchoolPackagePrices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Package, 0, len(schools))
	for _, sc := range schools {
		var p *model.PremiumPackage
		if x, ok := pkgs[sc.ID]; ok {
			p = &x
		}
		v := s.packageView(sc.ID, sc.Name, p)
		var mine *model.SchoolPackagePrice
		if x, ok := own[sc.ID]; ok {
			mine = &x
			v.OwnPrices, v.PriceReason = true, x.Reason
		}
		v.Plans = plans(list, mine)
		out = append(out, v)
	}
	return out, nil
}

// -------------------------------------------------- Premium Pro enrolment ---

// ProEnrolRequest enrols in a Premium Pro course.
type ProEnrolRequest struct {
	Note string `json:"note,omitempty"`
}

// ProPaymentRequest says the fee was paid: the UPI transaction reference
// (UTR). With the demo gateway it may be empty (a test payment).
type ProPaymentRequest struct {
	Reference string `json:"reference,omitempty"`
}

// ProDecideRequest approves, refuses or withdraws a Premium Pro enrolment.
type ProDecideRequest struct {
	Reason string `json:"reason,omitempty"`
}

// ProEnrolmentView is a Premium Pro enrolment as shown to the student, a
// parent or the platform admin.
type ProEnrolmentView struct {
	model.ProEnrolment
	StudentName   string      `json:"studentName"`
	SchoolName    string      `json:"schoolName,omitempty"`
	GradeName     string      `json:"gradeName,omitempty"`
	CourseTitle   string      `json:"courseTitle"`
	Amount        string      `json:"amount"`
	DecidedByName string      `json:"decidedByName,omitempty"`
	Payment       *ProPayment `json:"payment,omitempty"`
}

// EnrolPro enrols a student in a Premium Pro course they can see. Enrolling
// again after a refusal or a withdrawal starts over (pay again).
func (s *Service) EnrolPro(ctx context.Context, schoolID, courseID string, v Viewer, req ProEnrolRequest) (*ProEnrolmentView, error) {
	if v.Role != model.RoleStudent {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only a student enrols")
	}
	c, a, err := s.loadCourse(ctx, schoolID, courseID, v)
	if err != nil {
		return nil, err
	}
	if c.Kind != model.CoursePremiumPro || a.student == nil {
		return nil, notFound("course")
	}
	if c.PricePaise < MinProPricePaise {
		return nil, conflict("this course has no price yet; try again later")
	}
	note, err := text(req.Note, "note", 0, 400)
	if err != nil {
		return nil, err
	}
	e, err := s.repo.ProEnrolmentOf(ctx, c.ID, v.UserID)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	switch {
	case e == nil:
		e = &model.ProEnrolment{ID: uuid.NewString(), CourseID: c.ID, StudentID: v.UserID, SchoolID: schoolID, CreatedAt: now}
	case e.Status == model.ProRejected || e.Status == model.ProRevoked:
	default:
		return nil, conflict("you have already enrolled in this course")
	}
	e.Status, e.Note, e.AmountPaise, e.UpdatedAt = model.ProAwaitingPayment, note, c.PricePaise, now
	e.PaymentMode, e.PaymentRef, e.PaymentSubmittedAt, e.PaymentSubmittedBy = nil, nil, nil, nil
	e.DecidedBy, e.DecidedAt, e.Reason = nil, nil, ""
	e.SchoolID = schoolID
	if err := s.repo.SaveProEnrolment(ctx, e); err != nil {
		return nil, err
	}
	return s.proView(ctx, e)
}

// mayPayFor reports whether v (in schoolID) is the enrolment's student or
// a parent of that student.
func (s *Service) mayPayFor(ctx context.Context, schoolID string, e *model.ProEnrolment, v Viewer) (bool, error) {
	if e.SchoolID != schoolID {
		return false, nil
	}
	switch v.Role {
	case model.RoleStudent:
		return e.StudentID == v.UserID, nil
	case model.RoleParent:
		kids, err := s.repo.ChildrenOf(ctx, schoolID, v.UserID)
		if err != nil {
			return false, err
		}
		for _, k := range kids {
			if k.UserID == e.StudentID {
				return true, nil
			}
		}
	}
	return false, nil
}

// SubmitProPayment records that the fee was paid, with its reference, and
// sends the enrolment to the platform admin. The student or their parent.
func (s *Service) SubmitProPayment(ctx context.Context, schoolID, id string, v Viewer, req ProPaymentRequest) (*ProEnrolmentView, error) {
	e, err := s.repo.ProEnrolment(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound("enrolment")
	}
	if err != nil {
		return nil, err
	}
	ok, err := s.mayPayFor(ctx, schoolID, e, v)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, notFound("enrolment")
	}
	if e.Status != model.ProAwaitingPayment {
		return nil, conflict("the fee is paid once, after enrolling; this enrolment is " + strings.ToLower(strings.ReplaceAll(e.Status, "_", " ")))
	}
	mode, ref, err := s.paymentRef(req.Reference, "Premium Pro courses")
	if err != nil {
		return nil, err
	}
	used, err := s.repo.PaymentRefUsed(ctx, ref, e.ID)
	if err != nil {
		return nil, err
	}
	if used {
		return nil, conflict("this payment reference was already given for another payment")
	}
	now := s.now().UTC()
	by := v.UserID
	e.Status, e.PaymentMode, e.PaymentRef, e.PaymentSubmittedAt, e.PaymentSubmittedBy, e.UpdatedAt =
		model.ProPaymentSubmitted, &mode, &ref, &now, &by, now
	if err := s.repo.SaveProEnrolment(ctx, e); err != nil {
		return nil, err
	}
	return s.proView(ctx, e)
}

// MyProEnrolments lists the student's own enrolments, or a parent's
// children's.
func (s *Service) MyProEnrolments(ctx context.Context, schoolID string, v Viewer) ([]ProEnrolmentView, error) {
	var students []string
	switch v.Role {
	case model.RoleStudent:
		students = []string{v.UserID}
	case model.RoleParent:
		kids, err := s.repo.ChildrenOf(ctx, schoolID, v.UserID)
		if err != nil {
			return nil, err
		}
		for _, k := range kids {
			students = append(students, k.UserID)
		}
		if len(students) == 0 {
			return []ProEnrolmentView{}, nil
		}
	default:
		return nil, apperrors.ErrForbidden
	}
	rows, err := s.repo.ProEnrolments(ctx, repository.ProFilter{SchoolID: schoolID, StudentIDs: students})
	if err != nil {
		return nil, err
	}
	return s.proViews(ctx, rows, false)
}

// AdminProEnrolments lists every school's Premium Pro enrolments for the
// platform admin, optionally of one status.
func (s *Service) AdminProEnrolments(ctx context.Context, v Viewer, status string) ([]ProEnrolmentView, error) {
	if v.Role != model.RoleAdmin {
		return nil, apperrors.ErrForbidden
	}
	status = strings.ToUpper(strings.TrimSpace(status))
	switch status {
	case "", model.ProAwaitingPayment, model.ProPaymentSubmitted, model.ProApproved, model.ProRejected, model.ProRevoked:
	default:
		return nil, bad("status must be AWAITING_PAYMENT, PAYMENT_SUBMITTED, APPROVED, REJECTED or REVOKED")
	}
	rows, err := s.repo.ProEnrolments(ctx, repository.ProFilter{Status: status})
	if err != nil {
		return nil, err
	}
	return s.proViews(ctx, rows, true)
}

// DecidePro approves (after the payment was given), refuses or withdraws a
// Premium Pro enrolment: the platform admin only. The student and their
// parents are told in the app.
func (s *Service) DecidePro(ctx context.Context, id string, v Viewer, to string, req ProDecideRequest) (*ProEnrolmentView, error) {
	if v.Role != model.RoleAdmin {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the platform admin decides Premium Pro enrolments")
	}
	e, err := s.repo.ProEnrolment(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound("enrolment")
	}
	if err != nil {
		return nil, err
	}
	reason, err := text(req.Reason, "reason", 0, 400)
	if err != nil {
		return nil, err
	}
	switch to {
	case model.ProApproved:
		if e.Status != model.ProPaymentSubmitted {
			return nil, conflict("approve only after the payment reference is given, and once")
		}
	case model.ProRejected:
		if e.Status != model.ProAwaitingPayment && e.Status != model.ProPaymentSubmitted {
			return nil, conflict("only an enrolment waiting for payment or approval can be refused")
		}
		if reason == "" {
			return nil, bad("give the reason (for example: payment not received); the student sees it")
		}
	case model.ProRevoked:
		if e.Status != model.ProApproved {
			return nil, conflict("only an approved enrolment can be withdrawn")
		}
		if reason == "" {
			return nil, bad("give the reason; the student sees it")
		}
	default:
		return nil, bad("unknown decision")
	}
	now := s.now().UTC()
	by := v.UserID
	e.Status, e.Reason, e.DecidedBy, e.DecidedAt, e.UpdatedAt = to, reason, &by, &now, now
	if err := s.repo.SaveProEnrolment(ctx, e); err != nil {
		return nil, err
	}
	view, err := s.proView(ctx, e)
	if err != nil {
		return nil, err
	}
	if s.notify != nil {
		to2 := []repository.Recipient{}
		if st, err := s.repo.Recipient(ctx, e.SchoolID, e.StudentID); err == nil && st != nil {
			to2 = append(to2, *st)
		}
		if ps, err := s.repo.ParentsOf(ctx, e.SchoolID, e.StudentID); err == nil {
			to2 = append(to2, ps...)
		}
		word := map[string]string{model.ProApproved: "approved: the course is open now",
			model.ProRejected: "not approved", model.ProRevoked: "withdrawn"}[to]
		body := fmt.Sprintf("The Premium Pro enrolment of %s in \"%s\" was %s.", view.StudentName, view.CourseTitle, word)
		if reason != "" {
			body += "\n\nReason: " + reason
		}
		// In the app only: an email would sit in the school's outbox, which
		// the principal reads.
		_, _ = s.notify.People(ctx, e.SchoolID, to2, familynotify.Notice{Kind: NotifyProDecided,
			Title: "Premium Pro: " + view.CourseTitle, Body: body, LinkType: "LEARNING_COURSE", LinkID: e.CourseID, InAppOnly: true})
	}
	return view, nil
}

func (s *Service) proView(ctx context.Context, e *model.ProEnrolment) (*ProEnrolmentView, error) {
	rows, err := s.proViews(ctx, []model.ProEnrolment{*e}, false)
	if err != nil {
		return nil, err
	}
	return &rows[0], nil
}

func (s *Service) proViews(ctx context.Context, rows []model.ProEnrolment, withSchool bool) ([]ProEnrolmentView, error) {
	users := []string{}
	courses := map[string]*model.LearningCourse{}
	schools := map[string]string{}
	for _, e := range rows {
		users = append(users, e.StudentID)
		if e.DecidedBy != nil {
			users = append(users, *e.DecidedBy)
		}
		if _, ok := courses[e.CourseID]; !ok {
			c, err := s.repo.Course(ctx, e.CourseID)
			if err != nil {
				return nil, err
			}
			courses[e.CourseID] = c
		}
		if _, ok := schools[e.SchoolID]; withSchool && !ok {
			n, err := s.repo.SchoolName(ctx, e.SchoolID)
			if err != nil {
				return nil, err
			}
			schools[e.SchoolID] = n
		}
	}
	names, err := s.repo.Names(ctx, users)
	if err != nil {
		return nil, err
	}
	out := make([]ProEnrolmentView, 0, len(rows))
	for _, e := range rows {
		c := courses[e.CourseID]
		view := ProEnrolmentView{ProEnrolment: e, StudentName: names[e.StudentID], CourseTitle: c.Title,
			Amount: Rupees(e.AmountPaise), SchoolName: schools[e.SchoolID]}
		if c.GradeLevel != nil {
			view.GradeName = GradeName(*c.GradeLevel)
		}
		if e.DecidedBy != nil {
			view.DecidedByName = names[*e.DecidedBy]
		}
		if e.Status == model.ProAwaitingPayment {
			view.Payment = s.proPayment(e.AmountPaise, "Vidhya course: "+c.Title)
		}
		out = append(out, view)
	}
	return out, nil
}
