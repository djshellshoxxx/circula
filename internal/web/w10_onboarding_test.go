package web

import (
	"html"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// E03: the dashboard shows a "Get started" checklist only while a step is open,
// each step read from existing service state, and hides it once all are done.
func TestE03OnboardingChecklist(t *testing.T) {
	w := newWorld(t)
	a := w.browser(t)
	a.login("alice@example.org")
	dash := func() string {
		t.Helper()
		pg := a.get(w.base())
		if pg.Status != 200 {
			t.Fatalf("dashboard status %d", pg.Status)
		}
		return html.UnescapeString(pg.Body)
	}
	toDo := func(body string) int { return strings.Count(body, "To do:") }

	fresh := dash()
	if !strings.Contains(fresh, "Get started") || toDo(fresh) != 3 {
		t.Fatalf("fresh member: checklist missing or wrong open steps (%d)", toDo(fresh))
	}
	for _, href := range []string{`href="/n/` + w.net.Slug + `/listings/new"`, `href="/n/` + w.net.Slug + `/listings"`, `href="/account/recovery-codes"`} {
		if !strings.Contains(fresh, href) {
			t.Errorf("checklist lacks link %s", href)
		}
	}

	testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Onboarding offer", IdempotencyKey: w.env.Key()}))
	if got := dash(); toDo(got) != 2 {
		t.Errorf("after a listing: %d open steps, want 2", toDo(got))
	}

	w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 500)
	if got := dash(); toDo(got) != 1 || !strings.Contains(got, "Get started") {
		t.Errorf("after a trade: %d open steps, want 1 with the block still shown", toDo(got))
	}

	rc := a.get("/account/recovery-codes")
	a.mustContain(a.post("/account/recovery-codes", rc, url.Values{"password": {testPW}}), "recovery")
	if got := dash(); strings.Contains(got, "Get started") {
		t.Error("checklist still shown after every step is done")
	}
}

// E09: the policy page lists recent policy versions and compares the latest change's
// old and new values, all from the stored policy log (GET only).
func TestE09PolicyRecentChanges(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	adm := w.browser(t)
	adm.login("admin@example.org")
	first := adm.get(b + "/admin/policy")
	adm.mustContain(first, "Recent changes", "Version 1")
	if strings.Contains(first.Body, "Latest change") {
		t.Error("comparison table shown before any change")
	}

	w.env.Clock.Advance(time.Hour) // version 1 must take effect before version 2, as in real use
	pf := adm.get(b + "/admin/policy")
	np := url.Values{"currency_name": {"credit"}, "default_credit_limit": {"150.00"}, "max_tx_amount": {"1000.00"}, "signup_grant": {"0.00"},
		"proposal_expiry_days": {"7"}, "dispute_window_days": {"30"}, "limit_warning_days": {"0"}, "response_period_days": {"7"}, "re_review_window_days": {"14"}, "limit_warning_percent": {"80"}, "join_mode": {"invite"}, "departure_rule": {"retain"}}
	np.Set("reason", "community vote")
	adm.mustContain(adm.post(b+"/admin/policy", pf, np), "Policy saved as a new version")

	got := adm.get(b + "/admin/policy")
	adm.mustContain(got, "Latest change: version 2", "<td>100.00</td><td>150.00</td>", "Version 2", "community vote")

	mem := w.browser(t)
	mem.login("alice@example.org")
	if pg := mem.get(b + "/admin/policy"); pg.Status == 200 && strings.Contains(pg.Body, "Recent changes") {
		t.Error("member reaches the admin policy history")
	}
}
