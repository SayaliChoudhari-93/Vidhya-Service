package fees

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

func TestScheduleFrequencies(t *testing.T) {
	start, end := day("2026-04-01"), day("2027-03-31")
	periods := func(in []Instalment) (out []string) {
		for _, i := range in {
			out = append(out, i.Period+"@"+i.DueDate.Format("2006-01-02"))
		}
		return out
	}
	m := Schedule("MONTHLY", start, end, 10)
	require.Len(t, m, 12)
	require.Equal(t, "2026-04@2026-04-10", periods(m)[0])
	require.Equal(t, "2027-03@2027-03-10", periods(m)[11])
	require.Equal(t, []string{"2026-04@2026-04-10", "2026-06@2026-06-10", "2026-08@2026-08-10",
		"2026-10@2026-10-10", "2026-12@2026-12-10", "2027-02@2027-02-10"}, periods(Schedule("BI_MONTHLY", start, end, 10)))
	require.Equal(t, []string{"Q1@2026-04-10", "Q2@2026-07-10", "Q3@2026-10-10", "Q4@2027-01-10"}, periods(Schedule("QUARTERLY", start, end, 10)))
	require.Equal(t, []string{"H1@2026-04-15", "H2@2026-10-15"}, periods(Schedule("HALF_YEARLY", start, end, 15)))
	require.Equal(t, []string{"ANNUAL@2026-04-10"}, periods(Schedule("ANNUAL", start, end, 10)))
	require.Equal(t, []string{"ONE_TIME@2026-04-10"}, periods(Schedule("ONE_TIME", start, end, 10)))

	// A year starting mid-month: the first instalment is not due before it.
	q := Schedule("QUARTERLY", day("2026-04-20"), end, 10)
	require.Equal(t, "2026-04-20", q[0].DueDate.Format("2006-01-02"))
	require.Equal(t, "2026-07-10", q[1].DueDate.Format("2006-01-02"))
}

func TestLateFee(t *testing.T) {
	due := day("2026-04-10")
	sf := &model.StudentFee{AmountDue: 3000, DueDate: &due}
	flat := &model.FeePolicy{LateFeeType: "FLAT", LateFeeAmount: 100, LateFeeGraceDays: 5}
	require.Zero(t, lateFee(flat, sf, day("2026-04-10")), "on the due day")
	require.Zero(t, lateFee(flat, sf, day("2026-04-15")), "within grace")
	require.Equal(t, int64(10000), lateFee(flat, sf, day("2026-04-16")))
	require.Equal(t, int64(10000), lateFee(flat, sf, day("2026-09-01")), "flat does not grow")

	perDay := &model.FeePolicy{LateFeeType: "PER_DAY", LateFeeAmount: 10, LateFeeGraceDays: 5, LateFeeMax: 200}
	require.Equal(t, int64(1000), lateFee(perDay, sf, day("2026-04-16")), "1 day after grace")
	require.Equal(t, int64(5000), lateFee(perDay, sf, day("2026-04-20")), "5 days after grace")
	require.Equal(t, int64(20000), lateFee(perDay, sf, day("2026-06-30")), "capped")

	require.Zero(t, lateFee(&model.FeePolicy{LateFeeType: "NONE"}, sf, day("2027-01-01")))
	require.Zero(t, lateFee(nil, sf, day("2027-01-01")))
	waived := *sf
	waived.LateFeeWaived = true
	require.Zero(t, lateFee(flat, &waived, day("2027-01-01")))
	require.Zero(t, lateFee(flat, &model.StudentFee{AmountDue: 1}, day("2027-01-01")), "no due date")
}

func TestSettle(t *testing.T) {
	for _, c := range []struct {
		due, conc, late, paid float64
		status                string
		out                   float64
	}{
		{1000, 0, 0, 0, model.FeeDue, 1000},
		{1000, 0, 0, 400, model.FeePartial, 600},
		{1000, 0, 0, 1000, model.FeePaid, 0},
		{1000, 0, 50, 1000, model.FeePartial, 50},
		{1000, 1000, 0, 0, model.FeeWaived, 0},
		{1000, 250, 0, 750, model.FeePaid, 0},
		{0.1, 0, 0.2, 0.3, model.FeePaid, 0},
	} {
		sf := &model.StudentFee{AmountDue: c.due, ConcessionAmount: c.conc, LateFeeAmount: c.late, AmountPaid: c.paid}
		settle(sf)
		require.Equal(t, c.status, sf.Status, "%+v", c)
		require.Equal(t, c.out, sf.Outstanding, "%+v", c)
	}
}

func TestConcessionFor(t *testing.T) {
	tuition := "tuition"
	bus := "bus"
	types := []model.FeeConcessionType{{Percent: 10}, {Percent: 25, FeeItemID: &tuition}, {Percent: 50, FeeItemID: &bus}}
	require.Equal(t, int64(105000), concessionFor(types, tuition, 300000), "10% + 25% of ₹3,000")
	require.Equal(t, int64(30000), concessionFor(types, "other", 300000), "only the general 10%")
	require.Equal(t, int64(300000), concessionFor([]model.FeeConcessionType{{Percent: 80}, {Percent: 60}}, tuition, 300000), "at most 100%")
	require.Zero(t, concessionFor(nil, tuition, 300000))
}

func TestAmountInWords(t *testing.T) {
	for p, want := range map[int64]string{
		0:            "Rupees Zero Only",
		100:          "Rupees One Only",
		1250050:      "Rupees Twelve Thousand Five Hundred and Fifty Paise Only",
		1500000:      "Rupees Fifteen Thousand Only",
		10000000:     "Rupees One Lakh Only",
		123456789:    "Rupees Twelve Lakh Thirty Four Thousand Five Hundred Sixty Seven and Eighty Nine Paise Only",
		20000000000:  "Rupees Twenty Crore Only",
		10100001100:  "Rupees Ten Crore Ten Lakh Eleven Only",
		999999999999: "Rupees Nine Hundred Ninety Nine Crore Ninety Nine Lakh Ninety Nine Thousand Nine Hundred Ninety Nine and Ninety Nine Paise Only",
	} {
		require.Equal(t, want, AmountInWords(p), "%d paise", p)
	}
}

func TestPolicyValidation(t *testing.T) {
	ok := PolicyRequest{DueDay: 10, LateFeeType: "PER_DAY", LateFeeAmount: 10, LateFeeMax: 500, PartialPaymentAllowed: true,
		PaymentModes: []string{"cash", "UPI", "UPI"}, ReceiptPrefix: "DPS/26-27/"}
	modes, err := ok.validate()
	require.NoError(t, err)
	require.Equal(t, []string{"CASH", "UPI"}, modes)
	ok.PaymentModes = []string{"ONLINE"}
	_, err = ok.validate()
	require.NoError(t, err, "ONLINE may be listed ahead of a payment gateway; counter collection still refuses it")
	ok.PaymentModes = []string{"CASH", "UPI"}
	for name, mut := range map[string]func(*PolicyRequest){
		"due day 0":       func(r *PolicyRequest) { r.DueDay = 0 },
		"due day 29":      func(r *PolicyRequest) { r.DueDay = 29 },
		"late type":       func(r *PolicyRequest) { r.LateFeeType = "WEEKLY" },
		"negative fee":    func(r *PolicyRequest) { r.LateFeeAmount = -1 },
		"no fee amount":   func(r *PolicyRequest) { r.LateFeeAmount = 0 },
		"negative grace":  func(r *PolicyRequest) { r.LateFeeGraceDays = -1 },
		"no modes":        func(r *PolicyRequest) { r.PaymentModes = nil },
		"unknown mode":    func(r *PolicyRequest) { r.PaymentModes = []string{"BITCOIN"} },
		"bad prefix":      func(r *PolicyRequest) { r.ReceiptPrefix = "R <script>" },
		"empty prefix":    func(r *PolicyRequest) { r.ReceiptPrefix = "" },
		"negative cap":    func(r *PolicyRequest) { r.LateFeeMax = -5 },
		"grace too large": func(r *PolicyRequest) { r.LateFeeGraceDays = 400 },
	} {
		r := ok
		mut(&r)
		_, err := r.validate()
		require.Error(t, err, name)
	}
}

func TestMoney(t *testing.T) {
	for v, want := range map[float64]string{0: "0.00", 5: "5.00", 999.5: "999.50", 1000: "1,000.00", 12345.67: "12,345.67",
		123456: "1,23,456.00", 1234567.5: "12,34,567.50", 123456789: "12,34,56,789.00", -1500: "-1,500.00"} {
		require.Equal(t, want, Money(v), "%v", v)
	}
}

func TestReceiptPDF(t *testing.T) {
	rc := &Receipt{ReceiptNo: "RCPT-000042", Status: "SUCCESS", SchoolName: "Green Valley (Senior) School", SchoolAddress: "Dwarka, New Delhi",
		PaidOn: "2026-05-01", Lines: []ReceiptLine{{FeeItem: "Tuition", Period: "Q1", Amount: 3000}, {FeeItem: "Transport", Period: "2026-04", Amount: 1500.5}},
		Total: 4500.5, AmountInWords: AmountInWords(450050), Mode: "UPI", Reference: "UPI-123", CollectedBy: "Ravi Kumar"}
	rc.Student.FirstName, rc.Student.LastName, rc.Student.AdmissionNumber, rc.Student.ClassName = "Asha", "Verma", "ADM-1", "10-A"
	b := string(ReceiptPDF(rc))
	require.True(t, strings.HasPrefix(b, "%PDF-1.4"))
	for _, want := range []string{"(Green Valley \\(Senior\\) School)", "(No. RCPT-000042)", "(Asha Verma)", "(3,000.00)", "(1,500.50)",
		"(4,500.50)", "Four Thousand Five Hundred and Fifty Paise Only", "(Paid by: UPI  \\(ref. UPI-123\\))", "(Received by: Ravi Kumar)"} {
		require.Contains(t, b, want)
	}
	require.NotContains(t, b, "REVERSED")
	rc.Status, rc.ReversalReason = "REVERSED", "cheque bounced"
	require.Contains(t, string(ReceiptPDF(rc)), "REVERSED - THIS RECEIPT IS NOT VALID")
}
