package web

import (
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func postRawForm(t *testing.T, b *browser, path, body, contentType, headerCSRF string) *pg {
	t.Helper()
	r, err := http.NewRequest(http.MethodPost, b.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", contentType)
	if headerCSRF != "" {
		r.Header.Set("X-CSRF-Token", headerCSRF)
	}
	return b.do(r)
}

// FR-060, UX-020/021: decoding a malformed amount must not turn it into an
// intentional blank field and remove a member's existing credit override.
func TestMalformedFormPreservesCreditLimitHTTP(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("admin@example.org")
	path := w.base() + "/admin/members/" + w.aliceM.ID + "/limit"
	form := b.get(path)
	limit := int64(2500)
	testutil.Must(0, w.env.Svc.SetCreditLimit(w.env.Ctx, w.admin, w.net.ID,
		service.SetLimitInput{MemberID: w.aliceM.ID, Limit: &limit, Reason: "Existing override"}))
	before := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID))
	counts := networkSideEffectCounts(t, w)
	const formType = "application/x-www-form-urlencoded"
	validFields := url.Values{"csrf": {form.csrf()}, "reason": {"Requested limit change"}}.Encode()
	for _, tc := range []struct {
		name, suffix, body, headerCSRF string
		status                         int
	}{
		{name: "invalid percent", body: validFields + "&amount=%zz", status: 400},
		{name: "invalid semicolon", body: validFields + "&amount=10;0", status: 400},
		{name: "invalid query", suffix: "?amount=%zz", body: validFields + "&amount=42.00", status: 400},
		{name: "oversize header token", body: "reason=Requested+limit+change&amount=42.00&padding=" + strings.Repeat("x", maxFormBodyBytes), headerCSRF: form.csrf(), status: 413},
		{name: "numeric field validation", body: validFields + "&amount=not-a-number", status: 422},
		{name: "invalid csrf", body: "csrf=incorrect&reason=Requested+limit+change&amount=42.00", status: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := postRawForm(t, b, path+tc.suffix, tc.body, formType, tc.headerCSRF)
			if got.Status != tc.status {
				t.Fatalf("status %d, want %d: %s", got.Status, tc.status, snippet(got.Body))
			}
			after := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID))
			if !reflect.DeepEqual(before, after) || networkSideEffectCounts(t, w) != counts {
				t.Fatal("refused form changed credit limit, its revision, audit, notifications or ledger")
			}
		})
	}
	// A valid multipart form with a body token still sets the requested limit.
	ct, body := multipartFormBody(t, [][2]string{{"csrf", form.csrf()}, {"reason", "Requested limit change"}, {"amount", "42.00"}})
	got := postRawForm(t, b, path, body, ct, "")
	if got.Status != http.StatusOK || testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID)).CreditLimit != 4200 {
		t.Fatalf("valid multipart limit form failed: %d %s", got.Status, snippet(got.Body))
	}
	// Blank input remains an intentional override removal, with header CSRF.
	got = postRawForm(t, b, path, "reason=Remove+override&amount=", formType, form.csrf())
	after := testutil.Must(w.env.Svc.GetBalance(w.env.Ctx, w.alice, w.net.ID))
	if got.Status != http.StatusOK || after.CreditLimit != w.net.Policy.DefaultCreditLimit {
		t.Fatalf("intentional blank override removal failed: %d %s", got.Status, snippet(got.Body))
	}
}

// FR-068, GOV-025: malformed raw notice input must not become the documented
// empty-field default and schedule a network closure.
func TestMalformedFormPreservesNetworkClosureHTTP(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("admin@example.org")
	base := w.base() + "/admin/network"
	form := b.get(base)
	before := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID))
	counts := networkSideEffectCounts(t, w)
	validFields := url.Values{"csrf": {form.csrf()}, "reason": {"Planned closure"}, "confirm": {w.net.Slug}}.Encode()
	for _, tc := range []struct{ name, suffix, notice string }{
		{"invalid percent", "", "%zz"},
		{"invalid semicolon", "", "4;5"},
		{"invalid query", "?notice_days=%zz", "45"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := postRawForm(t, b, base+"/close"+tc.suffix, validFields+"&notice_days="+tc.notice,
				"application/x-www-form-urlencoded", "")
			if got.Status != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %s", got.Status, snippet(got.Body))
			}
			after := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID))
			if !reflect.DeepEqual(before, after) || networkSideEffectCounts(t, w) != counts {
				t.Fatal("malformed form changed closure, audit, notifications or ledger")
			}
		})
	}
	got := postRawForm(t, b, base+"/close", validFields+"&notice_days=45", "application/x-www-form-urlencoded", "")
	after := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID))
	if got.Status != http.StatusOK || after.Closure == nil || after.Closure.NoticeDays != 45 {
		t.Fatalf("corrected form did not schedule requested closure: %d %s", got.Status, snippet(got.Body))
	}
}
