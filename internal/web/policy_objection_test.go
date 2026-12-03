package web

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-006 through the pages: the member objects on the rules page, the
// administrator sees the count and the text, the decision method is stated, and
// the change still takes effect.
func TestPolicyObjectionPages(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	pol := w.net.Policy
	pol.DefaultCreditLimit = 1
	testutil.Must(w.env.Svc.UpdatePolicy(w.env.Ctx, w.admin, w.net.ID, service.PolicyChange{Policy: pol, Reason: "tighten", IdempotencyKey: w.env.Key()}))

	adm := w.browser(t)
	adm.login("admin@example.org")
	ap := adm.get(b + "/admin/policy")
	adm.mustContain(ap, "How rules are decided", "There is no member vote", "Objections to this change", "0 objections", "No member has objected yet")
	if strings.Contains(ap.Body, "/policy/objection") {
		t.Error("the administrator page offers the member form")
	}

	al := w.browser(t)
	al.login("alice@example.org")
	rules := al.get(b + "/policy")
	al.mustContain(rules, "Object to this change", `action="/n/town/policy/objection"`, `name="version"`, "does not stop the change")

	// Empty reason: refused with the summary, nothing stored.
	bad := al.post(b+"/policy/objection", rules, url.Values{"version": {"2"}, "reason": {"  "}})
	al.mustContain(bad, `id="error-summary"`, `href="#f-reason"`)
	if bad.Status != 422 {
		t.Errorf("status %d", bad.Status)
	}

	done := al.post(b+"/policy/objection", rules, url.Values{"version": {"2"}, "reason": {"Too soon <b>for</b> me"}})
	al.mustContain(done, "Your objection was sent", "You objected to this change", "Too soon &lt;b&gt;for&lt;/b&gt; me")
	if strings.Contains(done.Body, "Object to this change") {
		t.Error("the form is offered again after objecting")
	}
	if strings.Contains(adm.get(b+"/admin/policy").Body, "&lt;time") {
		t.Error("the time is shown as escaped markup")
	}
	// A second try (a stale form) is refused without a second row.
	again := al.post(b+"/policy/objection", rules, url.Values{"version": {"2"}, "reason": {"twice"}})
	al.mustContain(again, "Your objection was sent") // a double submit is the recorded one, not a refusal

	// Another member sees no trace of it; the administrator sees count and text.
	bo := w.browser(t)
	bo.login("bob@example.org")
	bo.mustNotContain(bo.get(b+"/policy"), "Too soon")
	ap = adm.get(b + "/admin/policy")
	adm.mustContain(ap, "1 objection", w.aliceM.DisplayName, "Too soon &lt;b&gt;for&lt;/b&gt; me")
	adm.mustContain(adm.get(b+"/inbox"), "A member objected to a rule change")

	// The change still takes effect on schedule; objecting is then closed.
	w.env.Clock.Advance(15 * 24 * time.Hour)
	if n := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.admin, w.net.ID)); n.Policy.DefaultCreditLimit != 1 {
		t.Fatalf("limit = %d, the objection blocked the change", n.Policy.DefaultCreditLimit)
	}
	bp := bo.get(b + "/policy")
	bo.mustNotContain(bp, "Object to this change")
	late := bo.post(b+"/policy/objection", bp, url.Values{"version": {"2"}, "reason": {"late"}})
	bo.mustContain(late, "Nothing was sent")
}

// GOV-006: the administrator's count is the true total even when the page lists fewer.
func TestPolicyObjectionCountBeyondPage(t *testing.T) {
	old := objectionPageSize
	objectionPageSize = 1
	t.Cleanup(func() { objectionPageSize = old })
	w := newWorld(t)
	b := w.base()
	pol := w.net.Policy
	pol.DefaultCreditLimit = 1
	testutil.Must(w.env.Svc.UpdatePolicy(w.env.Ctx, w.admin, w.net.ID, service.PolicyChange{Policy: pol, Reason: "tighten", IdempotencyKey: w.env.Key()}))
	for _, a := range []domain.Actor{w.alice, w.bob} {
		testutil.Must(w.env.Svc.ObjectToPolicyChange(w.env.Ctx, a, w.net.ID, service.ObjectionInput{Version: 2, Reason: "no"}))
	}
	adm := w.browser(t)
	adm.login("admin@example.org")
	p := adm.get(b + "/admin/policy")
	adm.mustContain(p, "2 objections", "Showing the first 1 objections")
	if strings.Contains(p.Body, "&lt;time") {
		t.Error("the time is shown as escaped markup")
	}
}
