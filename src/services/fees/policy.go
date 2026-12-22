package fees

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
)

// Money is handled in paise (int64) so that sums never drift; it is stored
// as NUMERIC(12,2) rupees.
func paise(rupees float64) int64 { return int64(math.Round(rupees * 100)) }
func rupees(p int64) float64     { return float64(p) / 100 }

// outstanding is what is still to be paid on a fee row, in paise.
func outstanding(sf *model.StudentFee) int64 {
	return paise(sf.AmountDue) - paise(sf.ConcessionAmount) + paise(sf.LateFeeAmount) - paise(sf.AmountPaid)
}

// settle sets Status from the amounts and fills Outstanding.
func settle(sf *model.StudentFee) {
	o := outstanding(sf)
	switch {
	case o <= 0 && paise(sf.AmountPaid) == 0:
		sf.Status = model.FeeWaived
	case o <= 0:
		sf.Status = model.FeePaid
	case paise(sf.AmountPaid) > 0:
		sf.Status = model.FeePartial
	default:
		sf.Status = model.FeeDue
	}
	if o < 0 {
		o = 0
	}
	sf.Outstanding = rupees(o)
}

// counterModes are the modes a person can record at the fee counter.
var counterModes = []string{"CASH", "UPI", "CARD", "CHEQUE", "NETBANKING", "DD"}

// DefaultPolicy is used until a school saves its own policy for a year.
func DefaultPolicy(schoolID, yearID string) *model.FeePolicy {
	return &model.FeePolicy{
		SchoolID: schoolID, AcademicYearID: yearID, DueDay: 10, LateFeeType: "NONE",
		PartialPaymentAllowed: true, PaymentModes: append(model.StringList(nil), counterModes...),
		ReceiptPrefix: "RCPT-",
	}
}

// PolicyRequest is the whole fee policy for one academic year.
type PolicyRequest struct {
	DueDay                int      `json:"dueDay"`
	LateFeeType           string   `json:"lateFeeType"`
	LateFeeAmount         float64  `json:"lateFeeAmount"`
	LateFeeGraceDays      int      `json:"lateFeeGraceDays"`
	LateFeeMax            float64  `json:"lateFeeMax"`
	PartialPaymentAllowed bool     `json:"partialPaymentAllowed"`
	PaymentModes          []string `json:"paymentModes"`
	ReceiptPrefix         string   `json:"receiptPrefix"`
}

var receiptPrefixRe = regexp.MustCompile(`^[A-Za-z0-9/_-]{1,20}$`)

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func invalid(msg string) error { return apperrors.WithMessage(apperrors.ErrInvalidPayload, msg) }

// validate checks a policy and returns a cleaned copy of its modes.
func (req PolicyRequest) validate() ([]string, error) {
	if req.DueDay < 1 || req.DueDay > 28 {
		return nil, invalid("dueDay must be between 1 and 28")
	}
	if !contains([]string{"NONE", "FLAT", "PER_DAY"}, req.LateFeeType) {
		return nil, invalid("lateFeeType must be NONE, FLAT or PER_DAY")
	}
	if req.LateFeeAmount < 0 || req.LateFeeMax < 0 || req.LateFeeGraceDays < 0 || req.LateFeeGraceDays > 365 {
		return nil, invalid("late fee amounts and grace days must not be negative")
	}
	if req.LateFeeType != "NONE" && req.LateFeeAmount <= 0 {
		return nil, invalid("lateFeeAmount must be greater than 0 when a late fee applies")
	}
	if !receiptPrefixRe.MatchString(req.ReceiptPrefix) {
		return nil, invalid("receiptPrefix must be 1-20 letters, digits, '/', '-' or '_'")
	}
	var modes []string
	for _, m := range req.PaymentModes {
		m = strings.ToUpper(strings.TrimSpace(m))
		if !contains(model.PaymentModes, m) {
			return nil, invalid("unknown payment mode " + m + "; use " + strings.Join(model.PaymentModes, ", "))
		}
		if !contains(modes, m) {
			modes = append(modes, m)
		}
	}
	if len(modes) == 0 {
		return nil, invalid("paymentModes must list at least one mode")
	}
	return modes, nil
}

// GetPolicy returns the school's policy for a year, or the default policy.
func (s *Service) GetPolicy(ctx context.Context, schoolID, yearID string) (*model.FeePolicy, error) {
	p, err := s.fees.GetPolicy(ctx, schoolID, yearID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return DefaultPolicy(schoolID, yearID), nil
	}
	if err != nil {
		return nil, fmt.Errorf("fees.GetPolicy: %w", err)
	}
	return p, nil
}

// SavePolicy creates or replaces the school's policy for a year. It changes
// how instalments generated afterwards are dated and how late fees and
// payments are handled; amounts already charged are not changed.
func (s *Service) SavePolicy(ctx context.Context, schoolID, yearID, actorID string, req PolicyRequest) (*model.FeePolicy, error) {
	modes, err := req.validate()
	if err != nil {
		return nil, err
	}
	if err := s.checkUnlocked(ctx, schoolID, yearID); err != nil {
		return nil, err
	}
	p, err := s.fees.GetPolicy(ctx, schoolID, yearID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		p = &model.FeePolicy{ID: uuid.NewString(), SchoolID: schoolID, AcademicYearID: yearID, CreatedAt: s.now()}
	} else if err != nil {
		return nil, fmt.Errorf("fees.SavePolicy: %w", err)
	}
	p.DueDay, p.LateFeeType = req.DueDay, req.LateFeeType
	p.LateFeeAmount, p.LateFeeGraceDays, p.LateFeeMax = rupees(paise(req.LateFeeAmount)), req.LateFeeGraceDays, rupees(paise(req.LateFeeMax))
	p.PartialPaymentAllowed, p.PaymentModes, p.ReceiptPrefix = req.PartialPaymentAllowed, modes, req.ReceiptPrefix
	p.UpdatedBy, p.UpdatedAt = &actorID, s.now()
	if err := s.fees.Save(ctx, p); err != nil {
		return nil, fmt.Errorf("fees.SavePolicy: %w", err)
	}
	return p, nil
}

// policyOn returns the policy of the academic year containing day (the
// default policy if there is no such year or no saved policy).
func (s *Service) policyOn(ctx context.Context, schoolID string, day time.Time) (*model.FeePolicy, error) {
	y, err := s.fees.YearOn(ctx, schoolID, day)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return DefaultPolicy(schoolID, ""), nil
	}
	if err != nil {
		return nil, err
	}
	return s.GetPolicy(ctx, schoolID, y.ID)
}

// lateFee is the late fee for a row on day asOf, in paise.
func lateFee(p *model.FeePolicy, sf *model.StudentFee, asOf time.Time) int64 {
	if p == nil || p.LateFeeType == "NONE" || sf.LateFeeWaived || sf.DueDate == nil {
		return 0
	}
	days := int(dateOf(asOf).Sub(dateOf(*sf.DueDate)).Hours() / 24)
	if days <= p.LateFeeGraceDays {
		return 0
	}
	fee := paise(p.LateFeeAmount)
	if p.LateFeeType == "PER_DAY" {
		fee *= int64(days - p.LateFeeGraceDays)
	}
	if max := paise(p.LateFeeMax); max > 0 && fee > max {
		fee = max
	}
	return fee
}

func dateOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Instalment is one billing period of a plan.
type Instalment struct {
	Period  string    `json:"period"`
	DueDate time.Time `json:"dueDate"`
}

var frequencyMonths = map[string]int{"MONTHLY": 1, "BI_MONTHLY": 2, "QUARTERLY": 3, "HALF_YEARLY": 6, "ANNUAL": 12, "ONE_TIME": 0}

// Schedule lists the instalments of a frequency over an academic year. Each
// is due on dueDay of its first month (not before the year starts).
func Schedule(frequency string, yearStart, yearEnd time.Time, dueDay int) []Instalment {
	start := dateOf(yearStart)
	due := func(y int, m time.Month) time.Time {
		d := time.Date(y, m, dueDay, 0, 0, 0, 0, time.UTC)
		if d.Before(start) {
			return start
		}
		return d
	}
	step := frequencyMonths[frequency]
	if step == 0 {
		return []Instalment{{Period: "ONE_TIME", DueDate: due(start.Year(), start.Month())}}
	}
	end := dateOf(yearEnd)
	var out []Instalment
	for i, m := 0, time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(end); i, m = i+1, m.AddDate(0, step, 0) {
		var label string
		switch frequency {
		case "MONTHLY", "BI_MONTHLY":
			label = m.Format("2006-01")
		case "QUARTERLY":
			label = fmt.Sprintf("Q%d", i+1)
		case "HALF_YEARLY":
			label = fmt.Sprintf("H%d", i+1)
		default:
			label = "ANNUAL"
		}
		out = append(out, Instalment{Period: label, DueDate: due(m.Year(), m.Month())})
		if frequency == "ANNUAL" {
			break
		}
	}
	return out
}
