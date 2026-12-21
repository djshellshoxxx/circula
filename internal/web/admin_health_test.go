package web

import (
	"strings"
	"testing"
	"time"
)

// E11, E16, E19: administrators get one read-only page of credit exposure,
// capacity bands and circulation. It shows exact amounts and counts, never a
// member, is linked from the admin overview, and is refused to members.
func TestAdminHealthPageAggregates(t *testing.T) {
	w := newWorld(t)
	admin, alice, bob := w.browser(t), w.browser(t), w.browser(t)
	admin.login("admin@example.org")
	alice.login("alice@example.org")
	bob.login("bob@example.org")
	b := w.base()

	empty := admin.get(b + "/admin/health")
	admin.mustContain(empty, "Network health", `<h2 id="hx-h">Credit exposure</h2>`,
		"<dt>Total of balances in credit</dt><dd>0.00 ", "The two totals offset exactly.",
		"<dt>Active members at their credit limit</dt><dd>0</dd>",
		"<dt>Under 50% in use</dt><dd>3</dd>",
		"No trade has completed in the last 30 days.", `href="`+b+`/listings">Open the listings`)
	if strings.Contains(empty.Body, "Members who traded in the last") {
		t.Fatal("empty circulation showed a member count")
	}

	w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 2500)
	w.env.Clock.Advance(10 * 24 * time.Hour)
	w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 7500) // alice now at 100.00 of 100.00

	p := admin.get(b + "/admin/health")
	admin.mustContain(p, "<dt>Total of balances in credit</dt><dd>100.00 ", "<dt>Total of balances in debt</dt><dd>−100.00 ",
		"<dt>Difference</dt><dd>0.00 ", "The two totals offset exactly.",
		"<dt>Active members within 10% of their credit limit (90% or more in use)</dt><dd>1</dd>",
		"<dt>Active members at their credit limit</dt><dd>1</dd>",
		"<dt>Under 50% in use</dt><dd>2</dd>", "<dt>50% to under 90% in use</dt><dd>0</dd>", "<dt>90% or more in use</dt><dd>1</dd>",
		"<dt>Last 7 days</dt><dd>1 trade totalling 75.00 ", "<dt>Last 30 days</dt><dd>2 trades totalling 100.00 ",
		"<dt>Members who traded in the last 30 days</dt><dd>2</dd>")
	for _, leak := range []string{"alice@example.org", "bob@example.org"} {
		if strings.Contains(p.Body, leak) {
			t.Errorf("health page exposed %q", leak)
		}
	}
	admin.mustContain(admin.get(b+"/admin"), `href="`+b+`/admin/health"`)

	for _, m := range []*browser{alice, bob} {
		if r := m.get(b + "/admin/health"); r.Status != 403 {
			t.Errorf("member status = %d", r.Status)
		}
	}
}
