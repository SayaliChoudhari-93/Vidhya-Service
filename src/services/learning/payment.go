package learning

// Premium course fees. After the class teacher or the principal approves
// an enrolment, the course plays only once its fee (fixed at approval) is
// paid. The school office records a payment (the principal or the
// accountant, with the mode and a reference), or the family pays online
// when a payment gateway is configured. Until a real gateway is set up,
// LEARNING_PAYMENT_GATEWAY is empty and families pay at the office; "demo"
// completes a test payment that moves no money (local and test only).

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/familynotify"
)

// Payment gateways.
const (
	GatewayNone = ""
	GatewayDemo = "demo"
)

// MaxPricePaise caps a course fee (₹1,00,000).
const MaxPricePaise = 10_000_000

// SetPaymentGateway chooses how families pay online ("" for none).
func (s *Service) SetPaymentGateway(g string) { s.gateway = g }

// PaysOnline reports whether families can pay online.
func (s *Service) PaysOnline() bool { return s.gateway != GatewayNone }

// Rupees formats paise for people: 1000 -> "Rs. 10", 1050 -> "Rs. 10.50".
func Rupees(p int) string {
	if p%100 == 0 {
		return fmt.Sprintf("Rs. %d", p/100)
	}
	return fmt.Sprintf("Rs. %d.%02d", p/100, p%100)
}

// RecordPaymentRequest records a fee paid at the school office.
type RecordPaymentRequest struct {
	Mode      string `json:"mode"`
	Reference string `json:"reference,omitempty"`
}

// officeModes are how the office takes a fee.
var officeModes = []string{"CASH", "UPI", "CARD", "CHEQUE", "BANK_TRANSFER"}

// receiptNo is "LC-YYYYMMDD-XXXXXX" (random, unique per school).
func (s *Service) receiptNo() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return "LC-" + s.now().In(ist).Format("20060102") + "-" + string(b)
}

func (s *Service) dueEnrolment(ctx context.Context, schoolID, id string) (*model.LearningEnrolment, error) {
	e, err := s.repo.Enrolment(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound("enrolment")
	}
	if err != nil {
		return nil, err
	}
	if e.Status != model.EnrolmentApproved {
		return nil, conflict("the fee is paid after the enrolment is approved")
	}
	if e.Paid() {
		return nil, conflict("this fee is already paid")
	}
	return e, nil
}

// RecordPayment records a fee paid at the school office: by the principal
// or the accountant. The student and their parents are told.
func (s *Service) RecordPayment(ctx context.Context, schoolID, id string, v Viewer, req RecordPaymentRequest) (*Enrolment, error) {
	if v.Role != model.RolePrincipal && v.Role != model.RoleAccountant {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "the principal or the accountant records a payment")
	}
	mode := strings.ToUpper(strings.TrimSpace(req.Mode))
	if !contains3(officeModes, mode) {
		return nil, bad("mode must be CASH, UPI, CARD, CHEQUE or BANK_TRANSFER")
	}
	ref, err := text(req.Reference, "reference", 0, 100)
	if err != nil {
		return nil, err
	}
	if mode != "CASH" && ref == "" {
		return nil, bad("give the reference (UPI or transaction number, cheque number) for a payment that is not cash")
	}
	e, err := s.dueEnrolment(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	return s.markPaid(ctx, schoolID, e, mode, ref, v.UserID)
}

// PayOnline pays a fee online, by the student or a parent of the student.
// With no gateway configured it says to pay at the school office.
func (s *Service) PayOnline(ctx context.Context, schoolID, id string, v Viewer) (*Enrolment, error) {
	e, err := s.repo.Enrolment(ctx, schoolID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound("enrolment")
	}
	if err != nil {
		return nil, err
	}
	switch v.Role {
	case model.RoleStudent:
		if e.StudentID != v.UserID {
			return nil, notFound("enrolment")
		}
	case model.RoleParent:
		kids, err := s.repo.ChildrenOf(ctx, schoolID, v.UserID)
		if err != nil {
			return nil, err
		}
		mine := false
		for _, k := range kids {
			mine = mine || k.UserID == e.StudentID
		}
		if !mine {
			return nil, notFound("enrolment")
		}
	default:
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "the student or a parent pays online")
	}
	if e, err = s.dueEnrolment(ctx, schoolID, id); err != nil {
		return nil, err
	}
	switch s.gateway {
	case GatewayDemo:
		return s.markPaid(ctx, schoolID, e, "DEMO", "DEMO-"+strings.TrimPrefix(s.receiptNo(), "LC-"), v.UserID)
	default:
		return nil, apperrors.New(409, "PAY_AT_OFFICE",
			fmt.Sprintf("Online payment is not set up yet. Pay %s at the school office; the course opens as soon as the payment is recorded.", Rupees(e.AmountPaise)))
	}
}

func (s *Service) markPaid(ctx context.Context, schoolID string, e *model.LearningEnrolment, mode, ref, by string) (*Enrolment, error) {
	now := s.now().UTC()
	receipt := s.receiptNo()
	e.PaidAt, e.PaymentMode, e.ReceiptNo, e.PaidRecordedBy, e.UpdatedAt = &now, &mode, &receipt, &by, now
	e.PaymentRef = nil
	if ref != "" {
		e.PaymentRef = &ref
	}
	if err := s.repo.SaveEnrolment(ctx, e); err != nil {
		return nil, err
	}
	view, err := s.enrolmentView(ctx, schoolID, e)
	if err != nil {
		return nil, err
	}
	if s.notify != nil {
		to := []repository.Recipient{}
		if st, err := s.repo.Recipient(ctx, schoolID, e.StudentID); err == nil && st != nil {
			to = append(to, *st)
		}
		if ps, err := s.repo.ParentsOf(ctx, schoolID, e.StudentID); err == nil {
			to = append(to, ps...)
		}
		body := fmt.Sprintf("Payment received: %s for the course \"%s\" (%s). Receipt %s. The course is open now.",
			Rupees(e.AmountPaise), view.CourseTitle, view.StudentName, receipt)
		if mode == "DEMO" {
			body += "\n\nThis was a test payment: no money was taken."
		}
		_, _ = s.notify.People(ctx, schoolID, to, familynotify.Notice{Kind: model.NotifyEnrolmentDecided,
			Title: "Course fee paid: " + view.CourseTitle, Body: body, LinkType: "LEARNING_COURSE", LinkID: e.CourseID, InAppOnly: true})
	}
	return view, nil
}
