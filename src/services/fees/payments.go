package fees

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// CollectRequest records money received for a student at the fee counter.
// Without studentFeeIds the amount settles the oldest dues first.
type CollectRequest struct {
	Amount        float64  `json:"amount"`
	Mode          string   `json:"mode"`
	Reference     string   `json:"reference,omitempty"`
	PaidOn        string   `json:"paidOn,omitempty"` // YYYY-MM-DD, default today
	Note          string   `json:"note,omitempty"`
	StudentFeeIDs []string `json:"studentFeeIds,omitempty"`
}

// Collect records a payment, issues its receipt number and applies it to
// the student's open fees, all in one transaction. It refuses an amount
// larger than what is due (no overpayment), and partial instalment payments
// when the school's policy does not allow them.
func (s *Service) Collect(ctx context.Context, schoolID, studentID, actorID string, req CollectRequest) (*model.FeePayment, error) {
	amount := paise(req.Amount)
	if amount <= 0 {
		return nil, invalid("amount must be greater than 0")
	}
	if math.Abs(req.Amount*100-math.Round(req.Amount*100)) > 1e-6 {
		return nil, invalid("amount can have at most 2 decimal places")
	}
	mode := strings.ToUpper(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "CASH"
	}
	if !contains(counterModes, mode) {
		return nil, invalid("mode must be one of " + strings.Join(counterModes, ", "))
	}
	ref := strings.TrimSpace(req.Reference)
	if mode != "CASH" && ref == "" {
		return nil, invalid("reference (UPI/transaction/cheque number) is required for " + mode)
	}
	if len(ref) > 100 || len(req.Note) > 500 {
		return nil, invalid("reference must be at most 100 and note at most 500 characters")
	}
	today := dateOf(s.now())
	paidOn := today
	if req.PaidOn != "" {
		d, err := time.Parse("2006-01-02", req.PaidOn)
		if err != nil {
			return nil, invalid("paidOn must be YYYY-MM-DD")
		}
		if d.After(today) {
			return nil, invalid("paidOn cannot be in the future")
		}
		paidOn = d
	}
	policy, err := s.policyOn(ctx, schoolID, paidOn)
	if err != nil {
		return nil, fmt.Errorf("fees.Collect: %w", err)
	}
	if !contains(policy.PaymentModes, mode) {
		return nil, invalid("the school does not accept " + mode + " (allowed: " + strings.Join(policy.PaymentModes, ", ") + ")")
	}

	pay := &model.FeePayment{
		ID: uuid.NewString(), SchoolID: schoolID, StudentUserID: studentID, Amount: rupees(amount), Mode: mode,
		Reference: ref, PaidOn: paidOn, Note: strings.TrimSpace(req.Note), CollectedBy: &actorID,
		Status: model.PaymentSuccess, CreatedAt: s.now(),
	}
	err = s.fees.InTx(ctx, func(tx *feeRepo) error {
		rows, err := tx.StudentFees(ctx, schoolID, studentID, req.StudentFeeIDs, true)
		if err != nil {
			return err
		}
		if len(req.StudentFeeIDs) > 0 && len(rows) != len(unique(req.StudentFeeIDs)) {
			return invalid("some studentFeeIds are not open fees of this student")
		}
		if len(rows) == 0 {
			return invalid("the student has nothing due")
		}
		if err := s.in(tx).refreshLateFees(ctx, schoolID, rows, paidOn); err != nil {
			return err
		}
		var due int64
		for i := range rows {
			due += outstanding(&rows[i])
		}
		if amount > due {
			return invalid(fmt.Sprintf("amount ₹%.2f is more than the ₹%.2f due", rupees(amount), rupees(due)))
		}
		left := amount
		for i := range rows {
			sf := &rows[i]
			o := outstanding(sf)
			if left == 0 || o <= 0 {
				continue
			}
			part := o
			if left < o {
				if !policy.PartialPaymentAllowed {
					return invalid(fmt.Sprintf("the school does not accept part payment of an instalment; pay ₹%.2f or ₹%.2f", rupees(amount-left), rupees(amount-left+o)))
				}
				part = left
			}
			left -= part
			sf.AmountPaid = rupees(paise(sf.AmountPaid) + part)
			sf.UpdatedAt = s.now()
			settle(sf)
			if err := tx.Save(ctx, sf); err != nil {
				return err
			}
			pay.Allocations = append(pay.Allocations, model.PaymentAllocation{
				ID: uuid.NewString(), PaymentID: pay.ID, StudentFeeID: sf.ID, Amount: rupees(part)})
		}
		no, err := tx.NextReceiptNo(ctx, schoolID, policy.ReceiptPrefix)
		if err != nil {
			return err
		}
		pay.ReceiptNo = fmt.Sprintf("%s%06d", policy.ReceiptPrefix, no)
		if err := tx.Create(ctx, pay); err != nil {
			return err
		}
		for i := range pay.Allocations {
			if err := tx.Create(ctx, &pay.Allocations[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return nil, err
		}
		return nil, fmt.Errorf("fees.Collect: %w", err)
	}
	s.noticePaid(ctx, schoolID, pay)
	return pay, nil
}

func unique(ids []string) []string {
	var out []string
	for _, id := range ids {
		if !contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// refreshLateFees sets each open row's late fee as of day, using the policy
// of the year in which the row fell due.
func (s *Service) refreshLateFees(ctx context.Context, schoolID string, rows []model.StudentFee, day time.Time) error {
	policies := map[string]*model.FeePolicy{}
	for i := range rows {
		sf := &rows[i]
		if sf.Status != model.FeeDue && sf.Status != model.FeePartial {
			continue
		}
		var p *model.FeePolicy
		if sf.DueDate != nil {
			key := sf.DueDate.Format("2006-01-02")
			if p = policies[key]; p == nil {
				var err error
				if p, err = s.policyOn(ctx, schoolID, *sf.DueDate); err != nil {
					return err
				}
				policies[key] = p
			}
		}
		sf.LateFeeAmount = rupees(lateFee(p, sf, day))
		settle(sf)
	}
	return nil
}

// LateFeeResult reports ApplyLateFees.
type LateFeeResult struct {
	AsOf         string  `json:"asOf"`
	RowsChanged  int     `json:"rowsChanged"`
	TotalLateFee float64 `json:"totalLateFee"`
}

// ApplyLateFees brings the late fee of every open instalment up to date as
// of asOf. Running it twice for the same day changes nothing.
func (s *Service) ApplyLateFees(ctx context.Context, schoolID string, asOf time.Time) (*LateFeeResult, error) {
	res := &LateFeeResult{AsOf: asOf.Format("2006-01-02")}
	err := s.fees.InTx(ctx, func(tx *feeRepo) error {
		rows, err := tx.OpenFees(ctx, schoolID, "")
		if err != nil {
			return err
		}
		before := make([]int64, len(rows))
		for i := range rows {
			before[i] = paise(rows[i].LateFeeAmount)
		}
		if err := s.in(tx).refreshLateFees(ctx, schoolID, rows, asOf); err != nil {
			return err
		}
		for i := range rows {
			res.TotalLateFee += rows[i].LateFeeAmount
			if paise(rows[i].LateFeeAmount) != before[i] {
				rows[i].UpdatedAt = s.now()
				if err := tx.Save(ctx, &rows[i]); err != nil {
					return err
				}
				res.RowsChanged++
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("fees.ApplyLateFees: %w", err)
	}
	res.TotalLateFee = rupees(paise(res.TotalLateFee))
	return res, nil
}

// ReverseRequest explains why a payment is undone.
type ReverseRequest struct {
	Reason string `json:"reason"`
}

// Reverse undoes a payment (bounced cheque, entered by mistake): the amount
// goes back onto the fees it paid. The payment and its receipt number stay
// in the books, marked REVERSED.
func (s *Service) Reverse(ctx context.Context, schoolID, paymentID, actorID string, req ReverseRequest) (*model.FeePayment, error) {
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 3 || len(reason) > 500 {
		return nil, invalid("reason is required (3-500 characters)")
	}
	var pay model.FeePayment
	err := s.fees.InTx(ctx, func(tx *feeRepo) error {
		if err := tx.GetInSchool(ctx, &pay, paymentID, schoolID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperrors.WithMessage(apperrors.ErrNotFound, "payment not found")
			}
			return err
		}
		if pay.Status != model.PaymentSuccess {
			return apperrors.WithMessage(apperrors.ErrConflict, "the payment is already reversed")
		}
		allocs, err := tx.Allocations(ctx, pay.ID)
		if err != nil {
			return err
		}
		for _, al := range allocs {
			var sf model.StudentFee
			if err := tx.GetInSchool(ctx, &sf, al.StudentFeeID, schoolID); err != nil {
				return err
			}
			sf.AmountPaid = rupees(paise(sf.AmountPaid) - paise(al.Amount))
			sf.UpdatedAt = s.now()
			settle(&sf)
			if err := tx.Save(ctx, &sf); err != nil {
				return err
			}
		}
		now := s.now()
		pay.Status, pay.ReversedBy, pay.ReversedAt, pay.ReversalReason = model.PaymentReversed, &actorID, &now, reason
		pay.Allocations = allocs
		return tx.Save(ctx, &pay)
	})
	if err != nil {
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return nil, err
		}
		return nil, fmt.Errorf("fees.Reverse: %w", err)
	}
	s.noticeReversed(ctx, schoolID, &pay)
	return &pay, nil
}

// WaiveRequest forgives what is left on an instalment, or only its late fee.
type WaiveRequest struct {
	Reason      string `json:"reason"`
	LateFeeOnly bool   `json:"lateFeeOnly,omitempty"`
}

// Waive forgives the rest of an instalment (status WAIVED, or PAID if part
// was paid), or only its late fee. The reason and approver are kept.
func (s *Service) Waive(ctx context.Context, schoolID, studentFeeID, actorID string, req WaiveRequest) (*model.StudentFee, error) {
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 3 || len(reason) > 500 {
		return nil, invalid("reason is required (3-500 characters)")
	}
	var sf model.StudentFee
	if err := s.fees.GetInSchool(ctx, &sf, studentFeeID, schoolID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, "student fee not found")
		}
		return nil, fmt.Errorf("fees.Waive: %w", err)
	}
	if sf.Status != model.FeeDue && sf.Status != model.FeePartial {
		return nil, apperrors.WithMessage(apperrors.ErrConflict, "nothing is due on this fee")
	}
	sf.LateFeeAmount, sf.LateFeeWaived = 0, true
	if !req.LateFeeOnly {
		sf.ConcessionAmount = rupees(paise(sf.AmountDue) - paise(sf.AmountPaid))
	}
	sf.WaivedReason, sf.WaivedBy, sf.UpdatedAt = reason, &actorID, s.now()
	settle(&sf)
	if err := s.fees.Save(ctx, &sf); err != nil {
		return nil, fmt.Errorf("fees.Waive: %w", err)
	}
	return &sf, nil
}

// StudentPayments lists a student's payments, newest first.
func (s *Service) StudentPayments(ctx context.Context, schoolID, studentID string) ([]model.FeePayment, error) {
	return s.fees.ListPayments(ctx, schoolID, repository.PaymentFilter{StudentID: studentID})
}

// Payment loads one payment of the school with its allocations.
func (s *Service) Payment(ctx context.Context, schoolID, paymentID string) (*model.FeePayment, error) {
	var p model.FeePayment
	if err := s.fees.GetInSchool(ctx, &p, paymentID, schoolID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.WithMessage(apperrors.ErrNotFound, "payment not found")
		}
		return nil, fmt.Errorf("fees.Payment: %w", err)
	}
	allocs, err := s.fees.Allocations(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	p.Allocations = allocs
	return &p, nil
}
