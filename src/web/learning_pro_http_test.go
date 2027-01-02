package web

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// Premium Pro: the company's paid courses. A student enrols; the student
// or a parent pays the company's UPI ID and gives the reference; only the
// platform admin approves; then the videos play. The school's staff see
// none of it: not the course, the enrolments, the certificates, the audit
// entries or the notices.
func TestLearning_PremiumPro(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedLearning("LPR")
	other := e.seedLearning("LPR2")
	base := "/v1/schools/" + w.SchoolID
	const title = "AI robotics"

	pro, vid := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "gradeLevel": 10, "title": title, "pricePaise": 10000})
	pro2, _ := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "title": "Coding for everyone", "pricePaise": 5000})
	hidden := e.must(201, "POST", "/v1/learning/courses", e.admin, map[string]interface{}{"kind": "PREMIUM_PRO", "title": "Not published", "pricePaise": 5000}).m()["id"].(string)

	// Who sees it: the student of that standard and their parent; never the
	// school's staff; not another standard.
	list := func(tok string) []string { return ids(e.must(200, "GET", base+"/learning/courses", tok, nil).list()) }
	require.Contains(t, list(w.Student1Tok), pro)
	require.Contains(t, list(w.Parent1Tok), pro)
	require.NotContains(t, list(w.Student7Tok), pro, "another standard")
	require.Contains(t, list(w.Student7Tok), pro2, "a course of every standard")
	require.NotContains(t, list(w.Student1Tok), hidden)
	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.Teacher2Tok} {
		require.NotContains(t, list(tok), pro)
		require.NotContains(t, list(tok), pro2)
		e.must(404, "GET", base+"/learning/courses/"+pro, tok, nil)
		require.Equal(t, 404, e.req("POST", base+"/learning/videos/"+vid+"/play", tok, map[string]string{}).Code)
	}
	cv := e.must(200, "GET", base+"/learning/courses/"+pro, w.Student1Tok, nil).m()
	require.Equal(t, "ENROL", cv["access"])
	require.EqualValues(t, 10000, cv["pricePaise"])
	require.Equal(t, false, cv["lessons"].([]interface{})[0].(map[string]interface{})["canPlay"])
	require.Equal(t, "VIEW", e.must(200, "GET", base+"/learning/courses/"+pro, w.Parent1Tok, nil).m()["access"])

	// Not playable before approval, and never through the school's route.
	proPlay := func(tok string) resp {
		return e.req("POST", "/v1/learning/pro/videos/"+vid+"/play", tok, map[string]string{})
	}
	require.Equal(t, 404, e.req("POST", base+"/learning/videos/"+vid+"/play", w.Student1Tok, map[string]string{}).Code)
	require.Equal(t, 403, proPlay(w.Student1Tok).Code)
	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.Parent1Tok, e.admin} {
		require.True(t, forbiddenByRole(proPlay(tok)))
	}

	// Enrol: the student only, in a course they can see.
	enrolURL := "/v1/learning/pro/courses/" + pro + "/enrolments"
	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.Parent1Tok, w.AccountantTok, e.admin} {
		require.True(t, forbiddenByRole(e.req("POST", enrolURL, tok, map[string]string{})))
	}
	e.must(404, "POST", enrolURL, w.Student7Tok, map[string]string{})
	e.must(404, "POST", "/v1/learning/pro/courses/"+hidden+"/enrolments", w.Student1Tok, map[string]string{})
	var en struct {
		ID          string `json:"id"`
		Status      string `json:"status"`
		AmountPaise int    `json:"amountPaise"`
		Payment     *struct {
			Ready bool   `json:"ready"`
			Link  string `json:"link"`
			UPIID string `json:"upiId"`
		} `json:"payment"`
	}
	e.must(201, "POST", enrolURL, w.Student1Tok, map[string]string{"note": "I love robots"}).json(&en)
	require.Equal(t, model.ProAwaitingPayment, en.Status)
	require.Equal(t, 10000, en.AmountPaise)
	require.NotNil(t, en.Payment)
	require.False(t, en.Payment.Ready, "no UPI ID set up yet")
	e.must(409, "POST", enrolURL, w.Student1Tok, map[string]string{})
	require.Equal(t, model.ProAwaitingPayment, e.must(200, "GET", base+"/learning/courses/"+pro, w.Student1Tok, nil).m()["access"])

	// The fee is fixed at enrolment: a later price change does not touch it.
	e.must(200, "PUT", "/v1/learning/courses/"+pro, e.admin, map[string]interface{}{"pricePaise": 20000})
	require.EqualValues(t, 10000, e.must(200, "GET", base+"/learning/courses/"+pro, w.Student1Tok, nil).m()["enrolment"].(map[string]interface{})["amountPaise"])
	e.must(400, "PUT", "/v1/learning/courses/"+pro, e.admin, map[string]interface{}{"pricePaise": 10})

	// Paying: not set up yet, then to the company's UPI ID.
	payURL := "/v1/learning/pro/enrolments/" + en.ID + "/payment"
	ref := map[string]string{"reference": "4123 5678 9012"}
	require.Equal(t, 409, e.req("POST", payURL, w.Student1Tok, ref).Code)
	e.a.LearningService.SetProPayee("vidhyalearning@okhdfc", "Vidhya Learning")
	pay := e.must(200, "GET", "/v1/learning/pro/my-enrolments", w.Student1Tok, nil).list()[0]["payment"].(map[string]interface{})
	require.Equal(t, true, pay["ready"])
	require.Equal(t, "vidhyalearning@okhdfc", pay["upiId"])
	require.True(t, strings.HasPrefix(pay["link"].(string), "upi://pay?"))
	require.Contains(t, pay["link"], "am=100.00")
	// Not another student, another school's parent, a teacher or the admin.
	require.Equal(t, 404, e.req("POST", payURL, w.Student2Tok, ref).Code)
	require.Equal(t, 404, e.req("POST", payURL, other.Parent1Tok, ref).Code)
	require.Equal(t, 404, e.req("POST", payURL, other.Student1Tok, ref).Code)
	require.True(t, forbiddenByRole(e.req("POST", payURL, w.Teacher1Tok, ref)))
	require.True(t, forbiddenByRole(e.req("POST", payURL, w.PrincipalTok, ref)))
	require.True(t, forbiddenByRole(e.req("POST", payURL, e.admin, ref)))
	// A reference is required and checked.
	e.must(400, "POST", payURL, w.Parent1Tok, map[string]string{})
	e.must(400, "POST", payURL, w.Parent1Tok, map[string]string{"reference": "ab1"})
	e.must(400, "POST", payURL, w.Parent1Tok, map[string]string{"reference": "<script>x</script>"})
	// Their own parent pays.
	paid := e.must(200, "POST", payURL, w.Parent1Tok, ref).m()
	require.Equal(t, model.ProPaymentSubmitted, paid["status"])
	require.Equal(t, "412356789012", paid["paymentRef"])
	require.Equal(t, "UPI", paid["paymentMode"])
	e.must(409, "POST", payURL, w.Student1Tok, map[string]string{"reference": "999999999999"})
	require.Equal(t, 403, proPlay(w.Student1Tok).Code, "paid is not approved")
	// The same reference cannot pay a second enrolment.
	en2 := e.must(201, "POST", enrolURL, w.Student2Tok, map[string]string{}).m()["id"].(string)
	e.must(409, "POST", "/v1/learning/pro/enrolments/"+en2+"/payment", w.Student2Tok, ref)
	e.must(200, "POST", "/v1/learning/pro/enrolments/"+en2+"/payment", w.Student2Tok, map[string]string{"reference": "555566667777"})

	// The parent sees their child's enrolment; nobody else's.
	require.ElementsMatch(t, []string{en.ID}, ids(e.must(200, "GET", "/v1/learning/pro/my-enrolments", w.Parent1Tok, nil).list()))
	require.ElementsMatch(t, []string{en2}, ids(e.must(200, "GET", "/v1/learning/pro/my-enrolments", w.Student2Tok, nil).list()))
	require.Empty(t, e.must(200, "GET", "/v1/learning/pro/my-enrolments", other.Parent1Tok, nil).list())
	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.AccountantTok} {
		require.True(t, forbiddenByRole(e.req("GET", "/v1/learning/pro/my-enrolments", tok, nil)))
		require.True(t, forbiddenByRole(e.req("GET", "/v1/learning/pro-enrolments", tok, nil)))
	}

	// The platform admin decides; never the principal.
	adm := e.must(200, "GET", "/v1/learning/pro-enrolments?status=PAYMENT_SUBMITTED", e.admin, nil).list()
	require.ElementsMatch(t, []string{en.ID, en2}, ids(adm))
	require.Equal(t, "School LPR", adm[0]["schoolName"])
	require.NotEmpty(t, adm[0]["studentName"])
	require.Equal(t, title, adm[0]["courseTitle"])
	e.must(400, "GET", "/v1/learning/pro-enrolments?status=PAID", e.admin, nil)
	approve := "/v1/learning/pro-enrolments/" + en.ID + "/approve"
	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.Student1Tok, w.Parent1Tok, w.AccountantTok} {
		require.True(t, forbiddenByRole(e.req("POST", approve, tok, map[string]string{})))
	}
	e.must(404, "POST", "/v1/learning/pro-enrolments/no-such-id/approve", e.admin, map[string]string{})
	e.must(200, "POST", approve, e.admin, map[string]string{})
	e.must(409, "POST", approve, e.admin, map[string]string{})
	e.must(400, "POST", "/v1/learning/pro-enrolments/"+en2+"/reject", e.admin, map[string]string{})
	e.must(200, "POST", "/v1/learning/pro-enrolments/"+en2+"/reject", e.admin, map[string]string{"reason": "Payment not received."})
	require.Contains(t, e.inboxKinds(base, w.Student1Tok), "PRO_ENROLMENT_DECIDED")
	require.Contains(t, e.inboxKinds(base, w.Parent1Tok), "PRO_ENROLMENT_DECIDED")
	require.NotContains(t, e.inboxKinds(base, w.PrincipalTok), "PRO_ENROLMENT_DECIDED")
	require.NotContains(t, e.inboxKinds(base, w.Teacher1Tok), "PRO_ENROLMENT_DECIDED")
	r2 := e.must(200, "GET", base+"/learning/courses/"+pro, w.Student2Tok, nil).m()
	require.Equal(t, model.ProRejected, r2["access"])
	require.Equal(t, "Payment not received.", r2["enrolment"].(map[string]interface{})["reason"])

	// Approved: it plays, for that student only (the parent sees, not plays).
	require.Equal(t, model.ProApproved, e.must(200, "GET", base+"/learning/courses/"+pro, w.Student1Tok, nil).m()["access"])
	ok := proPlay(w.Student1Tok)
	require.Equal(t, 200, ok.Code, ok.Body.String())
	link, ck := playURL(ok), playCookie(t, ok)
	require.Equal(t, 200, e.req("GET", link, "", nil, "Cookie", ck).Code)
	require.Equal(t, 403, proPlay(w.Student2Tok).Code)
	require.Equal(t, 404, e.req("POST", base+"/learning/videos/"+vid+"/play", w.Student1Tok, map[string]string{}).Code, "still not on the school's route")
	require.Equal(t, 403, e.req("POST", "/v1/learning/pro/videos/"+vid+"/play", other.Student1Tok, map[string]string{}).Code, "another school's student, not enrolled")

	// Progress through its own route; a certificate on completion.
	e.must(404, "POST", base+"/learning/videos/"+vid+"/progress", w.Student1Tok, map[string]int{"positionSeconds": 98})
	e.must(403, "POST", "/v1/learning/pro/videos/"+vid+"/progress", w.Student2Tok, map[string]int{"positionSeconds": 98})
	e.must(200, "POST", "/v1/learning/pro/videos/"+vid+"/progress", w.Student1Tok, map[string]int{"positionSeconds": 98})
	certs := func(tok string) []map[string]interface{} {
		return e.must(200, "GET", base+"/students/"+w.Student1+"/certificates", tok, nil).list()
	}
	require.Len(t, certs(w.Student1Tok), 1)
	require.Len(t, certs(w.Parent1Tok), 1)
	require.Len(t, certs(e.admin), 1)
	require.Empty(t, certs(w.PrincipalTok), "the school does not see Premium Pro certificates")
	require.Empty(t, certs(w.Teacher1Tok))
	pdf := base + "/learning/certificates/" + certs(w.Student1Tok)[0]["id"].(string) + "/pdf"
	require.Equal(t, 200, e.req("GET", pdf, w.Parent1Tok, nil).Code)
	require.Equal(t, 200, e.req("GET", pdf, e.admin, nil).Code)
	require.Equal(t, 404, e.req("GET", pdf, w.PrincipalTok, nil).Code)
	require.Equal(t, 404, e.req("GET", pdf, w.Teacher1Tok, nil).Code)

	// A student's learning: their parent sees the course; the school not.
	courseIDs := func(tok string) []string {
		return ids(e.must(200, "GET", base+"/students/"+w.Student1+"/learning", tok, nil).list())
	}
	require.Contains(t, courseIDs(w.Parent1Tok), pro)
	require.NotContains(t, courseIDs(w.PrincipalTok), pro)
	require.NotContains(t, courseIDs(w.Teacher1Tok), pro)

	// Withdrawn: playback stops at once; enrolling again starts over.
	e.must(400, "POST", "/v1/learning/pro-enrolments/"+en.ID+"/revoke", e.admin, map[string]string{})
	e.must(200, "POST", "/v1/learning/pro-enrolments/"+en.ID+"/revoke", e.admin, map[string]string{"reason": "Refunded."})
	require.Equal(t, 404, e.req("GET", link, "", nil, "Cookie", ck).Code)
	require.Equal(t, 403, proPlay(w.Student1Tok).Code)
	again := e.must(201, "POST", enrolURL, w.Student1Tok, map[string]string{}).m()
	require.Equal(t, model.ProAwaitingPayment, again["status"])
	require.Nil(t, again["paymentRef"])
	require.EqualValues(t, 20000, again["amountPaise"], "the price of today")

	// The demo gateway: a test payment with no reference; the admin still approves.
	e.a.LearningService.SetPaymentGateway("demo")
	en3 := e.must(201, "POST", "/v1/learning/pro/courses/"+pro2+"/enrolments", w.Student7Tok, map[string]string{}).m()["id"].(string)
	demo := e.must(200, "POST", "/v1/learning/pro/enrolments/"+en3+"/payment", w.Student7Tok, map[string]string{}).m()
	require.Equal(t, "DEMO", demo["paymentMode"])
	require.True(t, strings.HasPrefix(demo["paymentRef"].(string), "DEMO-"))
	require.Equal(t, model.ProPaymentSubmitted, demo["status"])
	// Another school's student enrols in the same platform course.
	en4 := e.must(201, "POST", "/v1/learning/pro/courses/"+pro2+"/enrolments", other.Student1Tok, map[string]string{}).m()["id"].(string)
	require.Equal(t, 404, e.req("POST", "/v1/learning/pro/enrolments/"+en4+"/payment", w.Student1Tok, map[string]string{}).Code)
	require.Equal(t, 404, e.req("POST", "/v1/learning/pro/enrolments/"+en3+"/payment", other.Parent1Tok, map[string]string{}).Code)

	// Nothing of it in the school's audit trail, outbox or notices: the
	// platform's trail has it.
	require.Zero(t, e.count(&model.AuditLog{}, "school_id IN ? AND (route LIKE ? OR route LIKE ? OR action LIKE ?)",
		[]string{w.SchoolID, other.SchoolID}, "%/learning/pro%", "%pro-enrolments%", "PRO_%"))
	require.Zero(t, e.count(&model.AuditLog{}, "school_id IN ? AND (details LIKE ? OR after_json LIKE ? OR entity_id = ?)",
		[]string{w.SchoolID, other.SchoolID}, "%"+en.ID+"%", "%"+en.ID+"%", en.ID))
	require.GreaterOrEqual(t, e.count(&model.AuditLog{}, "school_id IS NULL AND action = ?", ActionProEnrolled), int64(3))
	require.EqualValues(t, 1, e.count(&model.AuditLog{}, "school_id IS NULL AND action = ? AND entity_id = ?", ActionProEnrolmentApproved, en.ID))
	require.GreaterOrEqual(t, e.count(&model.AuditLog{}, "school_id IS NULL AND route LIKE ?", "%/learning/pro/%"), int64(5))
	for _, path := range []string{"/audit-logs", "/audit-logs?limit=200", "/notifications"} {
		body := e.must(200, "GET", base+path, w.PrincipalTok, nil).Body.String()
		require.NotContains(t, body, en.ID, path)
		require.NotContains(t, body, title, path)
		require.NotContains(t, body, "412356789012", path)
		require.NotContains(t, body, "PRO_", path)
	}
	// The former school enrolments list has none of it.
	require.Empty(t, e.must(200, "GET", base+"/learning/enrolments", w.PrincipalTok, nil).list())
}
