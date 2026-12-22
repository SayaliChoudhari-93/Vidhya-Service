package requestid

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMiddlewareAssignsOneIDAndAHolderPerRequest(t *testing.T) {
	var ids []string
	var infos []*Info
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids = append(ids, FromContext(r.Context()))
		infos = append(infos, InfoFrom(r.Context()))
	}))
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		if rec.Header().Get(Header) != ids[i] || ids[i] == "" {
			t.Fatalf("header %q, ctx %q", rec.Header().Get(Header), ids[i])
		}
	}
	if ids[0] == ids[1] || infos[0] == infos[1] || infos[0] == nil {
		t.Fatal("each request gets its own ID and caller holder")
	}
	infos[0].Set("u", "ADMIN", "s")
	if u, r, s := infos[0].Get(); u != "u" || r != "ADMIN" || s != "s" {
		t.Fatal(u, r, s)
	}
	if u, _, _ := infos[1].Get(); u != "" {
		t.Fatal("callers never leak between requests")
	}
}

func TestNestedMiddlewareKeepsTheOuterID(t *testing.T) {
	var inner string
	h := Middleware(Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { inner = FromContext(r.Context()) })))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if inner != rec.Header().Get(Header) {
		t.Fatal("the not-found chain must not assign a second ID")
	}
}

func TestIsSafe(t *testing.T) {
	for _, ok := range []string{"abc", "web-1.2_3", strings.Repeat("a", 64)} {
		if !IsSafe(ok) {
			t.Fatal(ok)
		}
	}
	for _, bad := range []string{"", strings.Repeat("a", 65), "a b", "a\nb", "<x>", "é"} {
		if IsSafe(bad) {
			t.Fatal(bad)
		}
	}
}

func TestForJobAndNilSafety(t *testing.T) {
	a, b := FromContext(ForJob(context.Background(), "mail")), FromContext(ForJob(context.Background(), "mail"))
	if !strings.HasPrefix(a, "job-mail-") || a == b || !IsSafe(a) {
		t.Fatal(a, b)
	}
	var nilInfo *Info
	nilInfo.Set("x", "y", "z")                                                                                // no panic outside a request
	if u, _, _ := nilInfo.Get(); u != "" || InfoFrom(context.Background()) != nil || FromContext(nil) != "" { //nolint:staticcheck
		t.Fatal("outside a request everything is empty")
	}
}
