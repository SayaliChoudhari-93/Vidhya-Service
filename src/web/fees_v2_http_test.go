package web

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

func (e *testEnv) yearOf(w *world) string {
	e.t.Helper()
	var ys []struct {
		ID string `json:"id"`
	}
	e.must(200, "GET", "/v1/schools/"+w.SchoolID+"/academic-years", w.PrincipalTok, nil).json(&ys)
	require.NotEmpty(e.t, ys)
	return ys[0].ID
}

func TestAccountantCollectsAndReceiptVisibility(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("FEE")
	base := "/v1/schools/" + w.SchoolID

	// The seeded Student1 owes ₹12,000 Tuition.
	var pay model.FeePayment
	e.must(201, "POST", base+"/students/"+w.Student1+"/payments", w.AccountantTok,
		map[string]interface{}{"amount": 5000, "mode": "UPI", "reference": "UPI-77"}).json(&pay)
	require.Equal(t, "RCPT-000001", pay.ReceiptNo)
	require.Equal(t, w.Accountant, *pay.CollectedBy)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ? AND entity_id = ?", "FEE_PAYMENT_COLLECTED", pay.ID))

	r := e.req("POST", base+"/students/"+w.Student1+"/payments", w.AccountantTok, map[string]interface{}{"amount": 7000.01})
	require.Equal(t, http.StatusBadRequest, r.Code, "overpayment: %s", r.Body.String())

	var fees []model.StudentFee
	e.must(200, "GET", base+"/students/"+w.Student1+"/fees", w.Parent1Tok, nil).json(&fees)
	require.Len(t, fees, 1)
	require.Equal(t, model.FeePartial, fees[0].Status)
	require.Equal(t, 7000.0, fees[0].Outstanding)

	receipt := base + "/payments/" + pay.ID + "/receipt"
	for _, tok := range []string{w.Student1Tok, w.Parent1Tok, w.AccountantTok, w.PrincipalTok, e.admin} {
		m := e.must(200, "GET", receipt, tok, nil).m()
		require.Equal(t, "Rupees Five Thousand Only", m["amountInWords"])
	}
	require.Equal(t, http.StatusNotFound, e.req("GET", receipt, w.Student2Tok, nil).Code, "another student's receipt")

	var mine []model.FeePayment
	e.must(200, "GET", base+"/students/"+w.Student1+"/payments", w.Student1Tok, nil).json(&mine)
	require.Len(t, mine, 1)
	require.Equal(t, http.StatusForbidden, e.req("GET", base+"/students/"+w.Student1+"/payments", w.Student2Tok, nil).Code)

	// Accountants handle money only.
	for _, path := range []string{"/students/" + w.Student1 + "/marksheet", "/students/" + w.Student1 + "/attendance",
		"/exams/" + w.Exam1 + "/results", "/audit-logs", "/teachers"} {
		require.Equal(t, http.StatusForbidden, e.req("GET", base+path, w.AccountantTok, nil).Code, path)
	}
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/payments/"+pay.ID+"/reverse", w.AccountantTok,
		map[string]string{"reason": "mistake"}).Code, "only the principal reverses")
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/student-fees/"+w.StudentFee+"/waive", w.AccountantTok,
		map[string]string{"reason": "kindness"}).Code)
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/students/"+w.Student1+"/payments", w.Teacher1Tok,
		map[string]interface{}{"amount": 1}).Code, "teachers do not collect")
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/students/"+w.Student1+"/payments", w.Parent1Tok,
		map[string]interface{}{"amount": 1}).Code)

	book := e.must(200, "GET", base+"/payments", w.AccountantTok, nil).m()
	require.EqualValues(t, 5000, book["total"])

	rev := e.must(200, "POST", base+"/payments/"+pay.ID+"/reverse", w.PrincipalTok, map[string]string{"reason": "UPI failed"}).m()
	require.Equal(t, "REVERSED", rev["status"])
	require.Equal(t, http.StatusConflict, e.req("POST", base+"/payments/"+pay.ID+"/reverse", w.PrincipalTok,
		map[string]string{"reason": "UPI failed"}).Code)
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ?", "FEE_PAYMENT_REVERSED"))

	sf := e.must(200, "POST", base+"/student-fees/"+w.StudentFee+"/waive", w.PrincipalTok, map[string]string{"reason": "RTE seat"}).m()
	require.Equal(t, "WAIVED", sf["status"])
}

func TestCollectIsIdempotent(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("IDEM")
	path := "/v1/schools/" + w.SchoolID + "/students/" + w.Student1 + "/payments"
	body := map[string]interface{}{"amount": 1000}
	a := e.req("POST", path, w.AccountantTok, body, "Idempotency-Key", "counter-1-0001")
	require.Equal(t, http.StatusCreated, a.Code, a.Body.String())
	b := e.req("POST", path, w.AccountantTok, body, "Idempotency-Key", "counter-1-0001")
	require.Equal(t, a.Body.String(), b.Body.String(), "the retry gets the first answer")
	require.EqualValues(t, 1, e.count(&model.FeePayment{}, "student_user_id = ?", w.Student1))
}

func TestFeesCrossSchool(t *testing.T) {
	e := newTestEnv(t, nil)
	a := e.seedSchool("FA")
	b := e.seedSchool("FB")
	baseA, baseB := "/v1/schools/"+a.SchoolID, "/v1/schools/"+b.SchoolID

	var pay model.FeePayment
	e.must(201, "POST", baseA+"/students/"+a.Student1+"/payments", a.AccountantTok, map[string]interface{}{"amount": 100}).json(&pay)

	// Another school's accountant or principal cannot reach school A.
	require.Equal(t, http.StatusForbidden, e.req("POST", baseA+"/students/"+a.Student1+"/payments", b.AccountantTok,
		map[string]interface{}{"amount": 1}).Code)
	require.Equal(t, http.StatusForbidden, e.req("GET", baseA+"/payments", b.AccountantTok, nil).Code)
	// School A's IDs under school B's path are not found.
	require.Equal(t, http.StatusNotFound, e.req("POST", baseB+"/students/"+a.Student1+"/payments", b.AccountantTok,
		map[string]interface{}{"amount": 1}).Code)
	require.Equal(t, http.StatusNotFound, e.req("GET", baseB+"/payments/"+pay.ID+"/receipt", b.PrincipalTok, nil).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", baseB+"/payments/"+pay.ID+"/reverse", b.PrincipalTok,
		map[string]string{"reason": "not mine"}).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", baseB+"/student-fees/"+a.StudentFee+"/waive", b.PrincipalTok,
		map[string]string{"reason": "not mine"}).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", baseB+"/student-fees/"+a.StudentFee+"/payments", b.AccountantTok,
		map[string]interface{}{"amount": 1}).Code)
	require.Equal(t, http.StatusNotFound, e.req("GET", baseB+"/fee-policy?academicYearId="+e.yearOf(a), b.PrincipalTok, nil).Code)
	require.Equal(t, http.StatusNotFound, e.req("POST", baseB+"/fee-plans", b.PrincipalTok, map[string]interface{}{
		"academicYearId": e.yearOf(b), "feeItemId": b.FeeItem, "amount": 100, "frequency": "ANNUAL", "classIds": []string{a.Class1},
	}).Code, "a class of another school")
	require.Equal(t, http.StatusNotFound, e.req("GET", baseB+"/fees/outstanding?classId="+a.Class1, b.PrincipalTok, nil).Code)

	// School B's day book does not show school A's payment.
	book := e.must(200, "GET", baseB+"/payments", b.PrincipalTok, nil).m()
	require.EqualValues(t, 0, book["count"])
}

func TestFeePlanPolicyAndConcessionsOverHTTP(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("PLAN")
	base := "/v1/schools/" + w.SchoolID
	year := e.yearOf(w)

	require.Equal(t, http.StatusBadRequest, e.req("GET", base+"/fee-policy", w.PrincipalTok, nil).Code, "academicYearId is required")
	pol := map[string]interface{}{"dueDay": 5, "lateFeeType": "PER_DAY", "lateFeeAmount": 10, "lateFeeMax": 300,
		"partialPaymentAllowed": true, "paymentModes": []string{"CASH", "UPI"}, "receiptPrefix": "PLAN/"}
	require.Equal(t, http.StatusForbidden, e.req("PUT", base+"/fee-policy?academicYearId="+year, w.AccountantTok, pol).Code)
	e.must(200, "PUT", base+"/fee-policy?academicYearId="+year, w.PrincipalTok, pol)
	got := e.must(200, "GET", base+"/fee-policy?academicYearId="+year, w.AccountantTok, nil).m()
	require.Equal(t, "PLAN/", got["receiptPrefix"])
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "action = ?", "FEE_POLICY_SAVED"))

	var ct model.FeeConcessionType
	e.must(201, "POST", base+"/concession-types", w.PrincipalTok, map[string]interface{}{"code": "STAFF_WARD", "name": "Staff ward", "percent": 50}).json(&ct)
	e.must(201, "POST", base+"/students/"+w.Student2+"/concessions", w.PrincipalTok, map[string]string{"concessionTypeId": ct.ID, "reason": "teacher's child"})
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/students/"+w.Student2+"/concessions", w.AccountantTok,
		map[string]string{"concessionTypeId": ct.ID}).Code)

	var plan model.FeePlan
	e.must(201, "POST", base+"/fee-plans", w.PrincipalTok, map[string]interface{}{
		"academicYearId": year, "feeItemId": w.FeeItem, "amount": 1500, "frequency": "MONTHLY", "classIds": []string{w.Class1, w.Class2},
	}).json(&plan)
	res := e.must(200, "POST", base+"/fee-plans/"+plan.ID+"/generate", w.PrincipalTok, nil).m()
	require.EqualValues(t, 2, res["students"])
	require.EqualValues(t, 24, res["instalmentsCreated"])
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/fee-plans/"+plan.ID+"/generate", w.AccountantTok, nil).Code)

	var s2 []model.StudentFee
	e.must(200, "GET", base+"/students/"+w.Student2+"/fees", w.AccountantTok, nil).json(&s2)
	require.Len(t, s2, 12)
	require.Equal(t, 750.0, s2[0].ConcessionAmount)
	require.Equal(t, "2026-04-05", s2[0].DueDate.Format("2006-01-02"))

	var pay model.FeePayment
	e.must(201, "POST", base+"/students/"+w.Student2+"/payments", w.AccountantTok, map[string]interface{}{"amount": 750}).json(&pay)
	require.Equal(t, "PLAN/000001", pay.ReceiptNo)

	out := e.must(200, "GET", base+"/fees/outstanding?asOf=2026-06-01", w.AccountantTok, nil).m()
	require.NotEmpty(t, out["students"])
	late := e.must(200, "POST", base+"/fees/late-fees/apply?asOf=2026-06-01", w.PrincipalTok, nil).m()
	require.NotZero(t, late["rowsChanged"])

	require.Equal(t, http.StatusConflict, e.req("DELETE", base+"/fee-plans/"+plan.ID, w.PrincipalTok, nil).Code)
	require.Equal(t, http.StatusConflict, e.req("DELETE", base+"/concession-types/"+ct.ID, w.PrincipalTok, nil).Code)
}

func TestCreateAccountant(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedSchool("ACCT")
	base := "/v1/schools/" + w.SchoolID
	body := map[string]string{"firstName": "Ravi", "lastName": "Kumar", "email": "ravi@acct.test", "phone": nextPhone()}
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/accountants", w.Teacher1Tok, body).Code)
	require.Equal(t, http.StatusForbidden, e.req("POST", base+"/accountants", w.AccountantTok, body).Code, "accountants cannot add accountants")
	u := e.must(201, "POST", base+"/accountants", w.PrincipalTok, body).m()
	require.Equal(t, "ACCOUNTANT", u["role"])
	require.NotContains(t, u, "passwordHash")
	require.Equal(t, http.StatusForbidden, e.req("POST", "/v1/schools/"+e.seedSchool("OTHER").SchoolID+"/accountants", w.PrincipalTok, body).Code)

	me := e.must(200, "GET", "/v1/auth/me", w.AccountantTok, nil).m()
	require.Equal(t, "ACCOUNTANT", me["role"])
}
