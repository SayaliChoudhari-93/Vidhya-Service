package fees

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"vidhya-service/src/model"
	"vidhya-service/src/repository"
)

// DayBook is the payments of a period with totals: the cash register.
type DayBook struct {
	From          string             `json:"from"`
	To            string             `json:"to"`
	Payments      []model.FeePayment `json:"payments"`
	Count         int                `json:"count"`
	Total         float64            `json:"total"`
	ByMode        map[string]float64 `json:"byMode"`
	ReversedCount int                `json:"reversedCount"`
	ReversedTotal float64            `json:"reversedTotal"`
}

// DayBookFilter narrows DayBook. From and To are inclusive.
type DayBookFilter struct {
	From, To    time.Time
	Mode        string
	CollectedBy string
}

// DayBook lists payments received between two dates with totals by mode.
// Reversed payments are listed but not counted in Total.
func (s *Service) DayBook(ctx context.Context, schoolID string, f DayBookFilter) (*DayBook, error) {
	if f.To.Before(f.From) {
		return nil, invalid("to must not be before from")
	}
	if f.To.Sub(f.From) > 366*24*time.Hour {
		return nil, invalid("the period can be at most one year")
	}
	rows, err := s.fees.ListPayments(ctx, schoolID, repository.PaymentFilter{
		From: &f.From, To: &f.To, Mode: strings.ToUpper(f.Mode), CollectedBy: f.CollectedBy})
	if err != nil {
		return nil, fmt.Errorf("fees.DayBook: %w", err)
	}
	b := &DayBook{From: f.From.Format("2006-01-02"), To: f.To.Format("2006-01-02"), Payments: rows, ByMode: map[string]float64{}}
	var total, reversed int64
	byMode := map[string]int64{}
	for _, p := range rows {
		if p.Status == model.PaymentReversed {
			b.ReversedCount++
			reversed += paise(p.Amount)
			continue
		}
		b.Count++
		total += paise(p.Amount)
		byMode[p.Mode] += paise(p.Amount)
	}
	for m, v := range byMode {
		b.ByMode[m] = rupees(v)
	}
	b.Total, b.ReversedTotal = rupees(total), rupees(reversed)
	if b.Payments == nil {
		b.Payments = []model.FeePayment{}
	}
	return b, nil
}

// StudentDues is one student's line in the outstanding (defaulters) report.
type StudentDues struct {
	repository.StudentInfo
	Outstanding   float64 `json:"outstanding"`
	Overdue       float64 `json:"overdue"`
	OldestDueDate string  `json:"oldestDueDate,omitempty"`
	// Overdue amounts by days past due.
	Days0To30  float64 `json:"days0To30"`
	Days31To60 float64 `json:"days31To60"`
	Days61To90 float64 `json:"days61To90"`
	Over90Days float64 `json:"over90Days"`
	// Parents are filled in by the web layer so the accountant can send
	// reminders: contact details of parents of students with dues only.
	Parents []repository.ParentContact `json:"parents"`
}

// OutstandingReport lists students with money due, most overdue first.
type OutstandingReport struct {
	AsOf             string        `json:"asOf"`
	Students         []StudentDues `json:"students"`
	TotalOutstanding float64       `json:"totalOutstanding"`
	TotalOverdue     float64       `json:"totalOverdue"`
}

// Outstanding builds the dues report as of a day, optionally for one class.
// Late fees are counted as of that day.
func (s *Service) Outstanding(ctx context.Context, schoolID, classID string, asOf time.Time) (*OutstandingReport, error) {
	rows, err := s.fees.OpenFees(ctx, schoolID, classID)
	if err != nil {
		return nil, fmt.Errorf("fees.Outstanding: %w", err)
	}
	if err := s.refreshLateFees(ctx, schoolID, rows, asOf); err != nil {
		return nil, fmt.Errorf("fees.Outstanding: %w", err)
	}
	type acc struct {
		out, overdue, b30, b60, b90, b90p int64
		oldest                            *time.Time
	}
	by := map[string]*acc{}
	var order []string
	day := dateOf(asOf)
	for i := range rows {
		sf := &rows[i]
		o := outstanding(sf)
		if o <= 0 {
			continue
		}
		a := by[sf.StudentUserID]
		if a == nil {
			a = &acc{}
			by[sf.StudentUserID] = a
			order = append(order, sf.StudentUserID)
		}
		a.out += o
		if sf.DueDate == nil || !dateOf(*sf.DueDate).Before(day) {
			continue
		}
		a.overdue += o
		if a.oldest == nil || sf.DueDate.Before(*a.oldest) {
			d := *sf.DueDate
			a.oldest = &d
		}
		switch days := int(day.Sub(dateOf(*sf.DueDate)).Hours() / 24); {
		case days <= 30:
			a.b30 += o
		case days <= 60:
			a.b60 += o
		case days <= 90:
			a.b90 += o
		default:
			a.b90p += o
		}
	}
	info, err := s.fees.StudentsInfo(ctx, schoolID, order)
	if err != nil {
		return nil, err
	}
	rep := &OutstandingReport{AsOf: day.Format("2006-01-02"), Students: []StudentDues{}}
	var tot, totOver int64
	for _, id := range order {
		a := by[id]
		si := info[id]
		si.UserID = id
		d := StudentDues{StudentInfo: si, Outstanding: rupees(a.out), Overdue: rupees(a.overdue),
			Days0To30: rupees(a.b30), Days31To60: rupees(a.b60), Days61To90: rupees(a.b90), Over90Days: rupees(a.b90p)}
		if a.oldest != nil {
			d.OldestDueDate = a.oldest.Format("2006-01-02")
		}
		rep.Students = append(rep.Students, d)
		tot += a.out
		totOver += a.overdue
	}
	sort.SliceStable(rep.Students, func(i, j int) bool {
		if rep.Students[i].Overdue != rep.Students[j].Overdue {
			return rep.Students[i].Overdue > rep.Students[j].Overdue
		}
		return rep.Students[i].Outstanding > rep.Students[j].Outstanding
	})
	rep.TotalOutstanding, rep.TotalOverdue = rupees(tot), rupees(totOver)
	return rep, nil
}

// ReceiptLine is one fee paid by a receipt.
type ReceiptLine struct {
	FeeItem string  `json:"feeItem"`
	Period  string  `json:"period,omitempty"`
	Amount  float64 `json:"amount"`
}

// Receipt is everything printed on a fee receipt.
type Receipt struct {
	ReceiptNo      string                 `json:"receiptNo"`
	Status         string                 `json:"status"`
	SchoolName     string                 `json:"schoolName"`
	SchoolAddress  string                 `json:"schoolAddress,omitempty"`
	PaidOn         string                 `json:"paidOn"`
	Student        repository.StudentInfo `json:"student"`
	Lines          []ReceiptLine          `json:"lines"`
	Total          float64                `json:"total"`
	AmountInWords  string                 `json:"amountInWords"`
	Mode           string                 `json:"mode"`
	Reference      string                 `json:"reference,omitempty"`
	CollectedBy    string                 `json:"collectedBy,omitempty"`
	ReversalReason string                 `json:"reversalReason,omitempty"`
	PaymentID      string                 `json:"paymentId"`
}

// Receipt builds the receipt of a payment.
func (s *Service) Receipt(ctx context.Context, schoolID, paymentID string) (*Receipt, error) {
	p, err := s.Payment(ctx, schoolID, paymentID)
	if err != nil {
		return nil, err
	}
	var sch model.School
	if err := s.fees.GetByID(ctx, &sch, schoolID); err != nil {
		return nil, fmt.Errorf("fees.Receipt: %w", err)
	}
	info, err := s.fees.StudentsInfo(ctx, schoolID, []string{p.StudentUserID})
	if err != nil {
		return nil, err
	}
	items, err := s.fees.FeeItemNames(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	rc := &Receipt{ReceiptNo: p.ReceiptNo, Status: p.Status, SchoolName: sch.Name, SchoolAddress: sch.Address,
		PaidOn: p.PaidOn.Format("2006-01-02"), Student: info[p.StudentUserID], Total: p.Amount,
		AmountInWords: AmountInWords(paise(p.Amount)), Mode: p.Mode, Reference: p.Reference,
		ReversalReason: p.ReversalReason, PaymentID: p.ID, Lines: []ReceiptLine{}}
	rc.Student.UserID = p.StudentUserID
	var due []time.Time
	for _, al := range p.Allocations {
		var sf model.StudentFee
		if err := s.fees.GetInSchool(ctx, &sf, al.StudentFeeID, schoolID); err != nil {
			return nil, fmt.Errorf("fees.Receipt: %w", err)
		}
		d := sf.CreatedAt
		if sf.DueDate != nil {
			d = *sf.DueDate
		}
		due = append(due, d)
		rc.Lines = append(rc.Lines, ReceiptLine{FeeItem: items[sf.FeeItemID], Period: sf.Period, Amount: al.Amount})
	}
	idx := make([]int, len(rc.Lines))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return due[idx[a]].Before(due[idx[b]]) })
	sorted := make([]ReceiptLine, len(idx))
	for i, j := range idx {
		sorted[i] = rc.Lines[j]
	}
	rc.Lines = sorted
	if p.CollectedBy != nil {
		names, err := s.fees.UserNames(ctx, []string{*p.CollectedBy})
		if err != nil {
			return nil, err
		}
		rc.CollectedBy = names[*p.CollectedBy]
	}
	return rc, nil
}

var (
	ones = []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven",
		"Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
	tens = []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}
)

func below100(n int64) string {
	if n < 20 {
		return ones[n]
	}
	return strings.TrimSpace(tens[n/10] + " " + ones[n%10])
}

func below1000(n int64) string {
	if n < 100 {
		return below100(n)
	}
	return strings.TrimSpace(ones[n/100] + " Hundred " + below100(n%100))
}

// indianWords spells n with the Indian system (thousand, lakh, crore).
func indianWords(n int64) string {
	if n == 0 {
		return "Zero"
	}
	var parts []string
	if c := n / 10000000; c > 0 {
		parts = append(parts, indianWords(c)+" Crore")
		n %= 10000000
	}
	if l := n / 100000; l > 0 {
		parts = append(parts, below100(l)+" Lakh")
		n %= 100000
	}
	if t := n / 1000; t > 0 {
		parts = append(parts, below100(t)+" Thousand")
		n %= 1000
	}
	if n > 0 {
		parts = append(parts, below1000(n))
	}
	return strings.Join(parts, " ")
}

// AmountInWords spells an amount in paise, e.g. "Rupees Twelve Thousand Five
// Hundred and Fifty Paise Only".
func AmountInWords(p int64) string {
	w := "Rupees " + indianWords(p/100)
	if ps := p % 100; ps > 0 {
		w += " and " + below100(ps) + " Paise"
	}
	return w + " Only"
}

// Dues is what a student owes now and when the next instalment falls due.
type Dues struct {
	Outstanding float64    `json:"outstanding"`
	Overdue     float64    `json:"overdue"`
	NextDueDate *time.Time `json:"nextDueDate,omitempty"`
	NextDue     float64    `json:"nextDue,omitempty"`
}

// StudentDues summarises a student's open fees as of a day (late fees as
// last applied).
func (s *Service) StudentDues(ctx context.Context, schoolID, studentID string, asOf time.Time) (*Dues, error) {
	rows, err := s.fees.StudentFees(ctx, schoolID, studentID, nil, true)
	if err != nil {
		return nil, fmt.Errorf("fees.StudentDues: %w", err)
	}
	var out, over int64
	d := &Dues{}
	day := dateOf(asOf)
	for i := range rows {
		o := outstanding(&rows[i])
		if o <= 0 {
			continue
		}
		out += o
		due := rows[i].DueDate
		if due != nil && dateOf(*due).Before(day) {
			over += o
		} else if due != nil && (d.NextDueDate == nil || due.Before(*d.NextDueDate)) {
			dd := *due
			d.NextDueDate, d.NextDue = &dd, rupees(o)
		}
	}
	d.Outstanding, d.Overdue = rupees(out), rupees(over)
	return d, nil
}
