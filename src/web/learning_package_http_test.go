package web

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vidhya-service/src/model"
)

// The school buys the Premium package: the platform admin alone sets the
// price list and a school's own prices (a concession); the principal orders
// 1, 2 or 3 years, pays by UPI with the reference; the admin approves; the
// students then watch the premium courses until the last day, and the
// package ends by itself after it.
func TestLearning_PremiumPackageOrder(t *testing.T) {
	e := newTestEnv(t, nil)
	w := e.seedLearning("LPK")
	other := e.seedLearning("LPK2")
	base := "/v1/schools/" + w.SchoolID
	pkgURL := base + "/premium-package"
	ordersURL := pkgURL + "/orders"
	prem, _ := e.course("/v1", e.admin, map[string]interface{}{"kind": "PREMIUM", "title": "Spoken English"})
	list := func(tok string) []string { return ids(e.must(200, "GET", base+"/learning/courses", tok, nil).list()) }
	require.NotContains(t, list(w.Student1Tok), prem)

	// The default price list: Rs. 20,000 / 40,000 / 50,000.
	type plan struct {
		Years      int  `json:"years"`
		PricePaise int  `json:"pricePaise"`
		ListPaise  int  `json:"listPricePaise"`
		Discounted bool `json:"discounted"`
	}
	type pkT struct {
		Active      bool   `json:"active"`
		Until       string `json:"until"`
		Plans       []plan `json:"plans"`
		OwnPrices   bool   `json:"ownPrices"`
		PriceReason string `json:"priceReason"`
		OpenOrder   *struct {
			ID string `json:"id"`
		} `json:"openOrder"`
	}
	var pk pkT
	pk = pkT{}
	e.must(200, "GET", pkgURL, w.PrincipalTok, nil).json(&pk)
	require.Equal(t, []plan{{1, 2000000, 2000000, false}, {2, 4000000, 4000000, false}, {3, 5000000, 5000000, false}}, pk.Plans)
	require.False(t, pk.OwnPrices)

	// Prices: the platform admin only.
	pricesURL := "/v1/learning/premium-package-prices"
	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.AccountantTok, w.Student1Tok, w.Parent1Tok} {
		require.True(t, forbiddenByRole(e.req("GET", pricesURL, tok, nil)))
		require.True(t, forbiddenByRole(e.req("PUT", pricesURL, tok, map[string]int{"price1yPaise": 100, "price2yPaise": 100, "price3yPaise": 100})))
		require.True(t, forbiddenByRole(e.req("PUT", pkgURL+"/prices", tok, map[string]interface{}{"price1yPaise": 100, "reason": "please"})))
	}
	e.must(400, "PUT", pricesURL, e.admin, map[string]int{"price1yPaise": 0, "price2yPaise": 4000000, "price3yPaise": 5000000})
	e.must(200, "PUT", pricesURL, e.admin, map[string]int{"price1yPaise": 2500000, "price2yPaise": 4500000, "price3yPaise": 6000000})
	pk = pkT{}
	e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/premium-package", other.PrincipalTok, nil).json(&pk)
	require.Equal(t, 2500000, pk.Plans[0].PricePaise, "the price list reaches every school")

	// A concession for this school: needs a reason; the principal sees the
	// price and the list price, not the admin's reason; the other school
	// keeps the price list.
	e.must(400, "PUT", pkgURL+"/prices", e.admin, map[string]interface{}{"price1yPaise": 1000000})
	e.must(400, "PUT", pkgURL+"/prices", e.admin, map[string]interface{}{"price1yPaise": 50, "reason": "too low"})
	e.must(200, "PUT", pkgURL+"/prices", e.admin, map[string]interface{}{"price1yPaise": 1000000, "price3yPaise": 3000000, "reason": "Government school"}).json(&pk)
	require.Equal(t, "Government school", pk.PriceReason)
	pk = pkT{}
	e.must(200, "GET", pkgURL, w.PrincipalTok, nil).json(&pk)
	require.True(t, pk.OwnPrices)
	require.Empty(t, pk.PriceReason, "the admin's reason stays with the admin")
	require.Equal(t, []plan{{1, 1000000, 2500000, true}, {2, 4500000, 4500000, false}, {3, 3000000, 6000000, true}}, pk.Plans)
	pk = pkT{}
	e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/premium-package", other.PrincipalTok, nil).json(&pk)
	require.Equal(t, 2500000, pk.Plans[0].PricePaise)
	require.False(t, pk.OwnPrices)
	var all []struct {
		SchoolID    string `json:"schoolId"`
		OwnPrices   bool   `json:"ownPrices"`
		PriceReason string `json:"priceReason"`
	}
	e.must(200, "GET", "/v1/learning/premium-packages", e.admin, nil).json(&all)
	for _, p := range all {
		if p.SchoolID == w.SchoolID {
			require.True(t, p.OwnPrices)
			require.Equal(t, "Government school", p.PriceReason)
		}
	}

	// Ordering: the principal (or the admin); not other roles; not another
	// school's principal.
	for _, tok := range []string{w.Teacher1Tok, w.AccountantTok, w.Student1Tok, w.Parent1Tok} {
		require.True(t, forbiddenByRole(e.req("POST", ordersURL, tok, map[string]int{"years": 1})))
		require.True(t, forbiddenByRole(e.req("GET", ordersURL, tok, nil)))
	}
	require.Contains(t, []int{403, 404}, e.req("POST", ordersURL, other.PrincipalTok, map[string]int{"years": 1}).Code)
	e.must(400, "POST", ordersURL, w.PrincipalTok, map[string]int{"years": 4})
	e.must(400, "POST", ordersURL, w.PrincipalTok, map[string]int{"years": 0})
	type order struct {
		ID          string `json:"id"`
		SchoolID    string `json:"schoolId"`
		Years       int    `json:"years"`
		AmountPaise int    `json:"amountPaise"`
		ListPaise   int    `json:"listPricePaise"`
		Status      string `json:"status"`
		PaymentRef  string `json:"paymentRef"`
		EndsOn      string `json:"endsOn"`
		Payment     *struct {
			Ready bool   `json:"ready"`
			Link  string `json:"link"`
		} `json:"payment"`
	}
	var o order
	o = order{}
	e.must(201, "POST", ordersURL, w.PrincipalTok, map[string]interface{}{"years": 3, "note": "Three years please"}).json(&o)
	require.Equal(t, model.OrderAwaitingPayment, o.Status)
	require.Equal(t, 3000000, o.AmountPaise, "the school's own price")
	require.Equal(t, 6000000, o.ListPaise)
	require.NotNil(t, o.Payment)
	require.False(t, o.Payment.Ready, "no UPI ID set up yet")
	e.must(409, "POST", ordersURL, w.PrincipalTok, map[string]int{"years": 1})
	pk = pkT{}
	e.must(200, "GET", pkgURL, w.PrincipalTok, nil).json(&pk)
	require.NotNil(t, pk.OpenOrder)
	require.Equal(t, o.ID, pk.OpenOrder.ID)

	// A price change now does not change the order placed.
	e.must(200, "PUT", pkgURL+"/prices", e.admin, map[string]interface{}{"price3yPaise": 100, "reason": "Test"})
	require.EqualValues(t, 3000000, e.must(200, "GET", ordersURL, w.PrincipalTok, nil).list()[0]["amountPaise"])

	// Paying: not set up yet; a bad reference; another school's order: 404.
	payURL := ordersURL + "/" + o.ID + "/payment"
	require.Equal(t, 409, e.req("POST", payURL, w.PrincipalTok, map[string]string{"reference": "123456789012"}).Code)
	e.a.LearningService.SetProPayee("vidhyalearning@okhdfc", "Vidhya Learning")
	e.must(400, "POST", payURL, w.PrincipalTok, map[string]string{})
	e.must(400, "POST", payURL, w.PrincipalTok, map[string]string{"reference": "x"})
	require.Contains(t, []int{403, 404}, e.req("POST", payURL, other.PrincipalTok, map[string]string{"reference": "123456789012"}).Code)
	e.must(404, "POST", "/v1/schools/"+other.SchoolID+"/premium-package/orders/"+o.ID+"/payment", other.PrincipalTok, map[string]string{"reference": "123456789012"})
	require.True(t, forbiddenByRole(e.req("POST", payURL, w.Teacher1Tok, map[string]string{"reference": "123456789012"})))

	// Not approvable before payment; only the admin decides.
	approveURL := "/v1/learning/premium-package-orders/" + o.ID + "/approve"
	e.must(409, "POST", approveURL, e.admin, map[string]string{})
	for _, tok := range []string{w.PrincipalTok, w.Teacher1Tok, w.AccountantTok} {
		require.True(t, forbiddenByRole(e.req("POST", approveURL, tok, map[string]string{})))
		require.True(t, forbiddenByRole(e.req("GET", "/v1/learning/premium-package-orders", tok, nil)))
	}
	o = order{}
	e.must(200, "POST", payURL, w.PrincipalTok, map[string]string{"reference": " 1234 5678 9012 "}).json(&o)
	require.Equal(t, model.OrderPaymentSubmitted, o.Status)
	require.Equal(t, "123456789012", o.PaymentRef)
	require.Nil(t, o.Payment)
	e.must(409, "POST", payURL, w.PrincipalTok, map[string]string{"reference": "999999999999"})
	e.must(409, "POST", ordersURL+"/"+o.ID+"/cancel", w.PrincipalTok, nil)

	// The same reference for another payment (another school's order): 409.
	var o2 order
	o2 = order{}
	e.must(201, "POST", "/v1/schools/"+other.SchoolID+"/premium-package/orders", other.PrincipalTok, map[string]int{"years": 1}).json(&o2)
	e.must(409, "POST", "/v1/schools/"+other.SchoolID+"/premium-package/orders/"+o2.ID+"/payment", other.PrincipalTok, map[string]string{"reference": "123456789012"})

	// The admin lists what waits, then approves: the package runs 3 years
	// from today, minus a day; students now watch the premium course.
	waiting := e.must(200, "GET", "/v1/learning/premium-package-orders?status=PAYMENT_SUBMITTED", e.admin, nil).list()
	require.Len(t, waiting, 1)
	require.Equal(t, o.ID, waiting[0]["id"])
	e.must(400, "GET", "/v1/learning/premium-package-orders?status=NOPE", e.admin, nil)
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800))
	o = order{}
	e.must(200, "POST", approveURL, e.admin, map[string]string{}).json(&o)
	require.Equal(t, model.OrderApproved, o.Status)
	wantEnd := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC).AddDate(3, 0, -1).Format("2006-01-02")
	require.Equal(t, wantEnd, o.EndsOn)
	e.must(409, "POST", approveURL, e.admin, map[string]string{})
	pk = pkT{}
	e.must(200, "GET", pkgURL, w.PrincipalTok, nil).json(&pk)
	require.True(t, pk.Active)
	require.Equal(t, wantEnd, pk.Until)
	require.Nil(t, pk.OpenOrder)
	require.Contains(t, list(w.Student1Tok), prem)
	require.NotContains(t, ids(e.must(200, "GET", "/v1/schools/"+other.SchoolID+"/learning/courses", other.Student1Tok, nil).list()), prem)
	// The principal is told in the app.
	require.EqualValues(t, 1, e.count(&model.UserNotification{}, "school_id = ? AND kind = ?", w.SchoolID, "PREMIUM_PACKAGE_DECIDED"))

	// Ordering again while it runs extends after the current end.
	e.must(200, "PUT", pkgURL+"/prices", e.admin, map[string]interface{}{})
	e.must(409, "POST", ordersURL, w.PrincipalTok, map[string]int{"years": 3}) // past 5 years ahead
	var o3 order
	o3 = order{}
	e.must(201, "POST", ordersURL, w.PrincipalTok, map[string]int{"years": 1}).json(&o3)
	require.Equal(t, 2500000, o3.AmountPaise, "own prices removed: the price list again")
	e.must(200, "POST", ordersURL+"/"+o3.ID+"/payment", w.PrincipalTok, map[string]string{"reference": "UTR-000000000003"})
	reject := "/v1/learning/premium-package-orders/" + o3.ID + "/reject"
	e.must(400, "POST", reject, e.admin, map[string]string{})
	e.must(200, "POST", reject, e.admin, map[string]string{"reason": "Payment not received"})
	pk = pkT{}
	e.must(200, "GET", pkgURL, w.PrincipalTok, nil).json(&pk)
	require.Equal(t, wantEnd, pk.Until, "a refusal changes nothing")
	var o4 order
	e.must(201, "POST", ordersURL, w.PrincipalTok, map[string]int{"years": 1}).json(&o4)
	e.must(200, "POST", ordersURL+"/"+o4.ID+"/payment", w.PrincipalTok, map[string]string{"reference": "UTR-000000000004"})
	id4 := o4.ID
	o4 = order{}
	e.must(200, "POST", "/v1/learning/premium-package-orders/"+id4+"/approve", e.admin, map[string]string{}).json(&o4)
	endDay, _ := time.Parse("2006-01-02", wantEnd)
	require.Equal(t, endDay.AddDate(1, 0, 0).Format("2006-01-02"), o4.EndsOn, "starts the day after the current end")

	// Cancel before paying: the principal.
	var o5 order
	o5 = order{}
	e.must(200, "POST", "/v1/schools/"+other.SchoolID+"/premium-package/orders/"+o2.ID+"/cancel", other.PrincipalTok, nil).json(&o5)
	require.Equal(t, model.OrderCancelled, o5.Status)

	// After the last day the package ends by itself.
	e.a.LearningService.SetClock(func() time.Time { return endDay.AddDate(1, 0, 2).Add(12 * time.Hour) })
	pk = pkT{}
	e.must(200, "GET", pkgURL, w.PrincipalTok, nil).json(&pk)
	require.False(t, pk.Active)
	require.NotContains(t, list(w.Student1Tok), prem)
	e.a.LearningService.SetClock(time.Now)

	// The school's trail has every step, the admin's decisions included.
	require.EqualValues(t, 2, e.count(&model.AuditLog{}, "school_id = ? AND action = ?", w.SchoolID, ActionPackageApproved))
	require.EqualValues(t, 3, e.count(&model.AuditLog{}, "school_id = ? AND action = ?", w.SchoolID, ActionPackageOrdered))
	require.EqualValues(t, 0, e.count(&model.AuditLog{}, "school_id = ? AND action LIKE ?", other.SchoolID, "PREMIUM_PACKAGE_ORDER_APPROVED"))
}
