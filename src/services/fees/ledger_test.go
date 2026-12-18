package fees_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"vidhya-service/src/model"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/fees"
	"vidhya-service/src/testutil"
)

// ledger is a school s1 with class c1 (students st1, st2), a 2026-27
// academic year y1 and a Tuition fee item; s2 is another school with st9.
type ledger struct {
	t       *testing.T
	db      *gorm.DB
	svc     *fees.Service
	ctx     context.Context
	tuition string
	clock   time.Time
}

func newLedger(t *testing.T) *ledger {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Schools(t, db, "s1", "s2")
	testutil.Classes(t, db, "s1", "c1")
	testutil.Classes(t, db, "s2", "c9")
	testutil.Students(t, db, "s1", "c1", "st1", "st2")
	testutil.Students(t, db, "s2", "c9", "st9")
	testutil.Users(t, db, "s1", model.RoleAccountant, "acc1")
	testutil.Users(t, db, "s1", model.RolePrincipal, "pr1")
	require.NoError(t, db.Create(&model.AcademicYear{ID: "y1", SchoolID: "s1", Name: "2026-27",
		StartDate: day("2026-04-01"), EndDate: day("2027-03-31"), IsCurrent: true}).Error)
	l := &ledger{t: t, db: db, ctx: context.Background(), clock: day("2026-05-01")}
	l.svc = fees.NewService(repository.NewPilotRepository(db), repository.NewFeeRepository(db))
	l.svc.SetClock(func() time.Time { return l.clock })
	item, err := l.svc.CreateFeeItem(l.ctx, "s1", fees.CreateFeeItemRequest{Name: "Tuition", Amount: 3000})
	require.NoError(t, err)
	l.tuition = item.ID
	return l
}

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

// quarterly charges ₹3,000 a quarter to c1 and generates the instalments.
func (l *ledger) quarterly() *model.FeePlan {
	l.t.Helper()
	p, err := l.svc.CreatePlan(l.ctx, "s1", "pr1", fees.CreatePlanRequest{AcademicYearID: "y1", FeeItemID: l.tuition,
		Amount: 3000, Frequency: "QUARTERLY", ClassIDs: []string{"c1"}})
	require.NoError(l.t, err)
	_, err = l.svc.GeneratePlan(l.ctx, "s1", p.ID)
	require.NoError(l.t, err)
	return p
}

func (l *ledger) policy(mut func(*fees.PolicyRequest)) {
	l.t.Helper()
	req := fees.PolicyRequest{DueDay: 10, LateFeeType: "NONE", PartialPaymentAllowed: true,
		PaymentModes: []string{"CASH", "UPI", "CHEQUE"}, ReceiptPrefix: "RCPT-"}
	if mut != nil {
		mut(&req)
	}
	_, err := l.svc.SavePolicy(l.ctx, "s1", "y1", "pr1", req)
	require.NoError(l.t, err)
}

func (l *ledger) fees(student string) []model.StudentFee {
	l.t.Helper()
	rows, err := l.svc.ListStudentFees(l.ctx, "s1", student)
	require.NoError(l.t, err)
	return rows
}

func (l *ledger) pay(student string, amount float64) (*model.FeePayment, error) {
	return l.svc.Collect(l.ctx, "s1", student, "acc1", fees.CollectRequest{Amount: amount, Mode: "CASH"})
}

func TestPolicyDefaultAndSave(t *testing.T) {
	l := newLedger(t)
	p, err := l.svc.GetPolicy(l.ctx, "s1", "y1")
	require.NoError(t, err)
	require.Equal(t, 10, p.DueDay)
	require.True(t, p.PartialPaymentAllowed)
	require.Equal(t, "RCPT-", p.ReceiptPrefix)
	require.NotContains(t, p.PaymentModes, "ONLINE")

	l.policy(func(r *fees.PolicyRequest) { r.DueDay = 5; r.ReceiptPrefix = "S1/" })
	l.policy(func(r *fees.PolicyRequest) { r.DueDay = 7; r.ReceiptPrefix = "S1/" })
	p, err = l.svc.GetPolicy(l.ctx, "s1", "y1")
	require.NoError(t, err)
	require.Equal(t, 7, p.DueDay, "saving again replaces the policy")
	var n int64
	require.NoError(t, l.db.Model(&model.FeePolicy{}).Count(&n).Error)
	require.Equal(t, int64(1), n)

	other, err := l.svc.GetPolicy(l.ctx, "s2", "y1")
	require.NoError(t, err)
	require.Equal(t, 10, other.DueDay, "another school's policy is its own")
}

func TestGeneratePlanIsIdempotentAndAppliesConcessions(t *testing.T) {
	l := newLedger(t)
	l.policy(func(r *fees.PolicyRequest) { r.DueDay = 15 })
	sib, err := l.svc.CreateConcessionType(l.ctx, "s1", fees.ConcessionTypeRequest{Code: "SIBLING", Name: "Sibling", Percent: 10})
	require.NoError(t, err)
	_, err = l.svc.CreateConcessionType(l.ctx, "s1", fees.ConcessionTypeRequest{Code: "SIBLING", Name: "Again", Percent: 5})
	require.Equal(t, "CONFLICT", code(err))
	_, err = l.svc.CreateConcessionType(l.ctx, "s1", fees.ConcessionTypeRequest{Code: "bad code", Name: "x", Percent: 5})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = l.svc.CreateConcessionType(l.ctx, "s1", fees.ConcessionTypeRequest{Code: "TOO_MUCH", Name: "x", Percent: 120})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = l.svc.GrantConcession(l.ctx, "s1", "st1", "pr1", fees.GrantConcessionRequest{ConcessionTypeID: sib.ID, Reason: "brother in 8B"})
	require.NoError(t, err)
	_, err = l.svc.GrantConcession(l.ctx, "s1", "st1", "pr1", fees.GrantConcessionRequest{ConcessionTypeID: sib.ID})
	require.Equal(t, "CONFLICT", code(err))

	p, err := l.svc.CreatePlan(l.ctx, "s1", "pr1", fees.CreatePlanRequest{AcademicYearID: "y1", FeeItemID: l.tuition,
		Amount: 3000, Frequency: "QUARTERLY", ClassIDs: []string{"c1", "c1"}})
	require.NoError(t, err)
	require.Equal(t, []string{"c1"}, p.ClassIDs)
	res, err := l.svc.GeneratePlan(l.ctx, "s1", p.ID)
	require.NoError(t, err)
	require.Equal(t, 2, res.Students)
	require.Equal(t, 8, res.InstalmentsCreated)
	require.Len(t, res.Schedule, 4)

	rows := l.fees("st1")
	require.Len(t, rows, 4)
	require.Equal(t, "Q1", rows[0].Period)
	require.Equal(t, "2026-04-15", rows[0].DueDate.Format("2006-01-02"), "due day from the policy")
	require.Equal(t, 300.0, rows[0].ConcessionAmount)
	require.Equal(t, 2700.0, rows[0].Outstanding)
	require.Equal(t, 3000.0, l.fees("st2")[0].Outstanding, "no concession")

	again, err := l.svc.GeneratePlan(l.ctx, "s1", p.ID)
	require.NoError(t, err)
	require.Equal(t, 0, again.InstalmentsCreated)
	require.Equal(t, 8, again.AlreadyExisted)

	testutil.Students(t, l.db, "s1", "c1", "st3")
	late, err := l.svc.GeneratePlan(l.ctx, "s1", p.ID)
	require.NoError(t, err)
	require.Equal(t, 4, late.InstalmentsCreated, "a student admitted later gets the plan")

	_, err = l.svc.CreatePlan(l.ctx, "s1", "pr1", fees.CreatePlanRequest{AcademicYearID: "y1", FeeItemID: l.tuition,
		Amount: 100, Frequency: "MONTHLY", ClassIDs: []string{"c1"}})
	require.Equal(t, "CONFLICT", code(err), "the class already pays this item this year")
	for name, req := range map[string]fees.CreatePlanRequest{
		"frequency": {AcademicYearID: "y1", FeeItemID: l.tuition, Amount: 1, Frequency: "WEEKLY", ClassIDs: []string{"c1"}},
		"amount":    {AcademicYearID: "y1", FeeItemID: l.tuition, Amount: 0, Frequency: "ANNUAL", ClassIDs: []string{"c1"}},
		"classes":   {AcademicYearID: "y1", FeeItemID: l.tuition, Amount: 1, Frequency: "ANNUAL"},
	} {
		_, err = l.svc.CreatePlan(l.ctx, "s1", "pr1", req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}

	require.Equal(t, "CONFLICT", code(l.svc.DeletePlan(l.ctx, "s1", p.ID)), "instalments exist")
	require.Equal(t, "CONFLICT", code(l.svc.DeleteConcessionType(l.ctx, "s1", sib.ID)), "a student has it")
	require.Equal(t, "NOT_FOUND", code(l.svc.DeletePlan(l.ctx, "s2", p.ID)), "another school")
	_, err = l.svc.GeneratePlan(l.ctx, "s2", p.ID)
	require.Equal(t, "NOT_FOUND", code(err))

	cs, err := l.svc.StudentConcessions(l.ctx, "s1", "st1")
	require.NoError(t, err)
	require.Len(t, cs, 1)
	require.Equal(t, "NOT_FOUND", code(l.svc.RevokeConcession(l.ctx, "s1", "st2", cs[0].ID)), "not this student's")
	require.NoError(t, l.svc.RevokeConcession(l.ctx, "s1", "st1", cs[0].ID))
	require.NoError(t, l.svc.DeleteConcessionType(l.ctx, "s1", sib.ID))
}

func TestCollectSettlesOldestFirstAndNumbersReceipts(t *testing.T) {
	l := newLedger(t)
	l.policy(nil)
	l.quarterly()

	p1, err := l.pay("st2", 4500)
	require.NoError(t, err)
	require.Equal(t, "RCPT-000001", p1.ReceiptNo)
	require.Equal(t, "2026-05-01", p1.PaidOn.Format("2006-01-02"))
	require.Len(t, p1.Allocations, 2)
	rows := l.fees("st2")
	require.Equal(t, model.FeePaid, rows[0].Status)
	require.Equal(t, model.FeePartial, rows[1].Status)
	require.Equal(t, 1500.0, rows[1].Outstanding)
	require.Equal(t, model.FeeDue, rows[2].Status)

	_, err = l.pay("st2", 7500.01)
	require.Equal(t, "INVALID_PAYLOAD", code(err), "more than the ₹7,500 due")

	p2, err := l.svc.Collect(l.ctx, "s1", "st2", "acc1", fees.CollectRequest{Amount: 3000, Mode: "upi", Reference: "UPI-1",
		StudentFeeIDs: []string{rows[3].ID}})
	require.NoError(t, err)
	require.Equal(t, "RCPT-000002", p2.ReceiptNo)
	require.Equal(t, "UPI", p2.Mode)
	require.Equal(t, rows[3].ID, p2.Allocations[0].StudentFeeID, "the chosen instalment, not the oldest")

	p3, err := l.pay("st1", 100)
	require.NoError(t, err)
	require.Equal(t, "RCPT-000003", p3.ReceiptNo, "one sequence per school")

	for name, req := range map[string]fees.CollectRequest{
		"zero":         {Amount: 0},
		"negative":     {Amount: -5},
		"3 decimals":   {Amount: 10.005},
		"no reference": {Amount: 10, Mode: "UPI"},
		"unknown mode": {Amount: 10, Mode: "BARTER"},
		"online":       {Amount: 10, Mode: "ONLINE", Reference: "x"},
		"not accepted": {Amount: 10, Mode: "CARD", Reference: "x"},
		"future":       {Amount: 10, PaidOn: "2026-05-02"},
		"bad date":     {Amount: 10, PaidOn: "01/05/2026"},
		"other's fee":  {Amount: 10, StudentFeeIDs: []string{l.fees("st1")[0].ID}},
	} {
		_, err := l.svc.Collect(l.ctx, "s1", "st2", "acc1", req)
		require.Equal(t, "INVALID_PAYLOAD", code(err), name)
	}
	_, err = l.svc.Collect(l.ctx, "s1", "st2", "acc1", fees.CollectRequest{Amount: 10, PaidOn: "2026-04-20"})
	require.NoError(t, err, "a back-dated payment")

	_, err = l.svc.Collect(l.ctx, "s2", "st9", "acc1", fees.CollectRequest{Amount: 10})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "nothing due")

	list, err := l.svc.StudentPayments(l.ctx, "s1", "st2")
	require.NoError(t, err)
	require.Len(t, list, 3)
	other, err := l.svc.StudentPayments(l.ctx, "s2", "st2")
	require.NoError(t, err)
	require.Empty(t, other)
}

func TestPartialPaymentsCanBeRefused(t *testing.T) {
	l := newLedger(t)
	l.policy(func(r *fees.PolicyRequest) { r.PartialPaymentAllowed = false })
	l.quarterly()
	_, err := l.pay("st1", 4500)
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	require.Contains(t, err.Error(), "₹3000.00 or ₹6000.00")
	_, err = l.pay("st1", 6000)
	require.NoError(t, err)
	require.Equal(t, model.FeePaid, l.fees("st1")[1].Status)
}

func TestLateFees(t *testing.T) {
	// On 1 May, Q1 (due 10 April) is 21 days late: ₹100 flat after 5 days' grace.
	l := newLedger(t)
	l.policy(func(r *fees.PolicyRequest) { r.LateFeeType = "FLAT"; r.LateFeeAmount = 100; r.LateFeeGraceDays = 5 })
	l.quarterly()

	_, err := l.pay("st1", 12100.01)
	require.Equal(t, "INVALID_PAYLOAD", code(err), "₹12,000 + ₹100 late fee is all that is due")
	p, err := l.svc.Collect(l.ctx, "s1", "st1", "acc1", fees.CollectRequest{Amount: 3100, StudentFeeIDs: []string{l.fees("st1")[0].ID}})
	require.NoError(t, err)
	require.Equal(t, 3100.0, p.Amount)
	q1 := l.fees("st1")[0]
	require.Equal(t, model.FeePaid, q1.Status)
	require.Equal(t, 100.0, q1.LateFeeAmount)

	_, err = l.svc.Collect(l.ctx, "s1", "st2", "acc1", fees.CollectRequest{Amount: 3000, StudentFeeIDs: []string{l.fees("st2")[0].ID}})
	require.NoError(t, err)
	q1 = l.fees("st2")[0]
	require.Equal(t, model.FeePartial, q1.Status, "the late fee is still due")
	require.Equal(t, 100.0, q1.Outstanding)

	// On 1 August, Q2 (due 10 July) is late for both students.
	res, err := l.svc.ApplyLateFees(l.ctx, "s1", day("2026-08-01"))
	require.NoError(t, err)
	require.Equal(t, 2, res.RowsChanged)
	require.Equal(t, 300.0, res.TotalLateFee, "st2's Q1 + both Q2s")
	again, err := l.svc.ApplyLateFees(l.ctx, "s1", day("2026-08-01"))
	require.NoError(t, err)
	require.Zero(t, again.RowsChanged, "running twice changes nothing")

	// Waiving only the late fee clears it for good.
	w, err := l.svc.Waive(l.ctx, "s1", q1.ID, "pr1", fees.WaiveRequest{Reason: "hospitalised", LateFeeOnly: true})
	require.NoError(t, err)
	require.Equal(t, model.FeePaid, w.Status)
	_, err = l.svc.ApplyLateFees(l.ctx, "s1", day("2026-09-01"))
	require.NoError(t, err)
	q1 = l.fees("st2")[0]
	require.Zero(t, q1.LateFeeAmount)
	require.True(t, q1.LateFeeWaived)
	require.Equal(t, "hospitalised", q1.WaivedReason)
}

func TestWaive(t *testing.T) {
	l := newLedger(t)
	l.policy(nil)
	l.quarterly()
	rows := l.fees("st1")
	_, err := l.svc.Waive(l.ctx, "s1", rows[0].ID, "pr1", fees.WaiveRequest{Reason: "ok"})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "a reason of at least 3 characters")
	w, err := l.svc.Waive(l.ctx, "s1", rows[0].ID, "pr1", fees.WaiveRequest{Reason: "RTE admission"})
	require.NoError(t, err)
	require.Equal(t, model.FeeWaived, w.Status)
	require.Equal(t, "pr1", *w.WaivedBy)
	_, err = l.svc.Waive(l.ctx, "s1", rows[0].ID, "pr1", fees.WaiveRequest{Reason: "again"})
	require.Equal(t, "CONFLICT", code(err))

	_, err = l.pay("st1", 1000)
	require.NoError(t, err)
	w, err = l.svc.Waive(l.ctx, "s1", rows[1].ID, "pr1", fees.WaiveRequest{Reason: "hardship"})
	require.NoError(t, err)
	require.Equal(t, model.FeePaid, w.Status, "part paid, the rest forgiven")
	require.Equal(t, 1000.0, w.AmountPaid)

	_, err = l.svc.Waive(l.ctx, "s2", rows[2].ID, "pr1", fees.WaiveRequest{Reason: "other school"})
	require.Equal(t, "NOT_FOUND", code(err))
}

func TestReverseRestoresDues(t *testing.T) {
	l := newLedger(t)
	l.policy(nil)
	l.quarterly()
	p, err := l.svc.Collect(l.ctx, "s1", "st1", "acc1", fees.CollectRequest{Amount: 4000, Mode: "CHEQUE", Reference: "CHQ 001234"})
	require.NoError(t, err)

	_, err = l.svc.Reverse(l.ctx, "s1", p.ID, "pr1", fees.ReverseRequest{Reason: ""})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = l.svc.Reverse(l.ctx, "s2", p.ID, "pr1", fees.ReverseRequest{Reason: "bounced"})
	require.Equal(t, "NOT_FOUND", code(err), "another school")

	r, err := l.svc.Reverse(l.ctx, "s1", p.ID, "pr1", fees.ReverseRequest{Reason: "cheque bounced"})
	require.NoError(t, err)
	require.Equal(t, model.PaymentReversed, r.Status)
	require.Equal(t, "pr1", *r.ReversedBy)
	for _, row := range l.fees("st1") {
		require.Equal(t, model.FeeDue, row.Status)
		require.Zero(t, row.AmountPaid)
	}
	_, err = l.svc.Reverse(l.ctx, "s1", p.ID, "pr1", fees.ReverseRequest{Reason: "twice"})
	require.Equal(t, "CONFLICT", code(err))

	// The receipt number is not reused.
	p2, err := l.pay("st1", 10)
	require.NoError(t, err)
	require.Equal(t, "RCPT-000002", p2.ReceiptNo)

	book, err := l.svc.DayBook(l.ctx, "s1", fees.DayBookFilter{From: day("2026-05-01"), To: day("2026-05-01")})
	require.NoError(t, err)
	require.Equal(t, 1, book.Count)
	require.Equal(t, 10.0, book.Total)
	require.Equal(t, 1, book.ReversedCount)
	require.Equal(t, 4000.0, book.ReversedTotal)
	require.Len(t, book.Payments, 2)
}

func TestDayBook(t *testing.T) {
	l := newLedger(t)
	l.policy(nil)
	l.quarterly()
	_, err := l.pay("st1", 1000)
	require.NoError(t, err)
	_, err = l.svc.Collect(l.ctx, "s1", "st2", "acc1", fees.CollectRequest{Amount: 2500.5, Mode: "UPI", Reference: "u1"})
	require.NoError(t, err)
	_, err = l.svc.Collect(l.ctx, "s1", "st2", "pr1", fees.CollectRequest{Amount: 99, PaidOn: "2026-04-30"})
	require.NoError(t, err)

	b, err := l.svc.DayBook(l.ctx, "s1", fees.DayBookFilter{From: day("2026-05-01"), To: day("2026-05-01")})
	require.NoError(t, err)
	require.Equal(t, 2, b.Count)
	require.Equal(t, 3500.5, b.Total)
	require.Equal(t, map[string]float64{"CASH": 1000, "UPI": 2500.5}, b.ByMode)

	b, err = l.svc.DayBook(l.ctx, "s1", fees.DayBookFilter{From: day("2026-04-01"), To: day("2026-05-31"), Mode: "cash"})
	require.NoError(t, err)
	require.Equal(t, 1099.0, b.Total)
	b, err = l.svc.DayBook(l.ctx, "s1", fees.DayBookFilter{From: day("2026-04-01"), To: day("2026-05-31"), CollectedBy: "pr1"})
	require.NoError(t, err)
	require.Equal(t, 99.0, b.Total)

	b, err = l.svc.DayBook(l.ctx, "s2", fees.DayBookFilter{From: day("2026-04-01"), To: day("2026-05-31")})
	require.NoError(t, err)
	require.Zero(t, b.Count, "another school sees none")
	require.NotNil(t, b.Payments)

	_, err = l.svc.DayBook(l.ctx, "s1", fees.DayBookFilter{From: day("2026-05-02"), To: day("2026-05-01")})
	require.Equal(t, "INVALID_PAYLOAD", code(err))
	_, err = l.svc.DayBook(l.ctx, "s1", fees.DayBookFilter{From: day("2025-01-01"), To: day("2026-05-01")})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "more than a year")
}

func TestOutstandingAgeing(t *testing.T) {
	l := newLedger(t)
	l.policy(nil)
	l.quarterly()
	_, err := l.pay("st1", 3000) // st1 paid Q1
	require.NoError(t, err)

	// 20 Oct: Q1 is 193 days late, Q2 102, Q3 10; Q4 is not due yet.
	rep, err := l.svc.Outstanding(l.ctx, "s1", "", day("2026-10-20"))
	require.NoError(t, err)
	require.Len(t, rep.Students, 2)
	first := rep.Students[0]
	require.Equal(t, "st2", first.UserID, "most overdue first")
	require.Equal(t, "ADM-st2", first.AdmissionNumber)
	require.Equal(t, 12000.0, first.Outstanding)
	require.Equal(t, 9000.0, first.Overdue)
	require.Equal(t, 3000.0, first.Days0To30)
	require.Equal(t, 6000.0, first.Over90Days)
	require.Equal(t, "2026-04-10", first.OldestDueDate)
	second := rep.Students[1]
	require.Equal(t, 9000.0, second.Outstanding)
	require.Equal(t, 6000.0, second.Overdue)
	require.Equal(t, 21000.0, rep.TotalOutstanding)
	require.Equal(t, 15000.0, rep.TotalOverdue)

	byClass, err := l.svc.Outstanding(l.ctx, "s1", "c1", day("2026-10-20"))
	require.NoError(t, err)
	require.Len(t, byClass.Students, 2)
	none, err := l.svc.Outstanding(l.ctx, "s2", "", day("2026-10-20"))
	require.NoError(t, err)
	require.Empty(t, none.Students)
}

func TestReceipt(t *testing.T) {
	l := newLedger(t)
	l.policy(func(r *fees.PolicyRequest) { r.ReceiptPrefix = "S1/26-27/" })
	l.quarterly()
	p, err := l.pay("st1", 4500.5)
	require.NoError(t, err)
	rc, err := l.svc.Receipt(l.ctx, "s1", p.ID)
	require.NoError(t, err)
	require.Equal(t, "S1/26-27/000001", rc.ReceiptNo)
	require.Equal(t, "s1", rc.SchoolName)
	require.Equal(t, "st1", rc.Student.UserID)
	require.Equal(t, "ADM-st1", rc.Student.AdmissionNumber)
	require.Equal(t, "c1-A", rc.Student.ClassName)
	require.Equal(t, []fees.ReceiptLine{{FeeItem: "Tuition", Period: "Q1", Amount: 3000}, {FeeItem: "Tuition", Period: "Q2", Amount: 1500.5}}, rc.Lines)
	require.Equal(t, "Rupees Four Thousand Five Hundred and Fifty Paise Only", rc.AmountInWords)
	require.Equal(t, "Test acc1", rc.CollectedBy)
	require.Equal(t, "SUCCESS", rc.Status)

	_, err = l.svc.Receipt(l.ctx, "s2", p.ID)
	require.Equal(t, "NOT_FOUND", code(err))
}

func TestRecordPaymentUsesTheLedger(t *testing.T) {
	l := newLedger(t)
	sf, err := l.svc.AssignStudentFee(l.ctx, "s1", fees.AssignStudentFeeRequest{StudentUserID: "st1", FeeItemID: l.tuition})
	require.NoError(t, err)
	_, err = l.svc.RecordPayment(l.ctx, "s1", sf.ID, "acc1", fees.RecordPaymentRequest{Amount: 3500})
	require.Equal(t, "INVALID_PAYLOAD", code(err), "no more overpayment")
	got, err := l.svc.RecordPayment(l.ctx, "s1", sf.ID, "acc1", fees.RecordPaymentRequest{Amount: 1000})
	require.NoError(t, err)
	require.Equal(t, model.FeePartial, got.Status)
	require.Equal(t, 2000.0, got.Outstanding)
	pays, err := l.svc.StudentPayments(l.ctx, "s1", "st1")
	require.NoError(t, err)
	require.Len(t, pays, 1)
	require.Equal(t, "RCPT-000001", pays[0].ReceiptNo, "the default policy without a saved one")
	_, err = l.svc.RecordPayment(l.ctx, "s2", sf.ID, "acc1", fees.RecordPaymentRequest{Amount: 1})
	require.Equal(t, "NOT_FOUND", code(err))
}
