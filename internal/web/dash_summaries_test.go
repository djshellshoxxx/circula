package web

import (
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// E10: the administrator report queue opens with dispute counts by real
// status, reversals and overdue cases; members are refused; an empty network
// gets an explained empty state with a link to the dispute list.
func TestAdminDisputeOverviewOnReportQueue(t *testing.T) {
	w := newWorld(t)
	admin, alice, bob := w.browser(t), w.browser(t), w.browser(t)
	admin.login("admin@example.org")
	alice.login("alice@example.org")
	bob.login("bob@example.org")
	b := w.base()

	empty := admin.get(b + "/admin/reports")
	admin.mustContain(empty, "Dispute overview", "No disputes have been opened in this network yet.", `href="`+b+`/disputes">Open the dispute list`)
	if strings.Contains(empty.Body, "<dl class=\"kv\">") {
		t.Fatal("empty network showed a count list")
	}

	open := func(amount int64) *domain.Dispute {
		tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, amount)
		d, err := w.env.Svc.OpenDispute(w.env.Ctx, w.alice, w.net.ID, service.OpenDisputeInput{TxID: tx.ID,
			Category: "not_delivered", Statement: "private statement text", IdempotencyKey: w.env.Key()})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	open(100)
	open(110)
	upheld := open(120)
	if _, err := w.env.Svc.ResolveDispute(w.env.Ctx, w.admin, w.net.ID, service.ResolveInput{DisputeID: upheld.ID,
		Outcome: domain.OutcomeUpheld, Rationale: "private rationale", WaiveResponse: true, WaiveReason: "clear", IdempotencyKey: w.env.Key()}); err != nil {
		t.Fatal(err)
	}

	p := admin.get(b + "/admin/reports")
	admin.mustContain(p, `<h2 id="dsp-h">Dispute overview</h2>`,
		"<dt>Open</dt><dd>2</dd>", "<dt>Under review</dt><dd>0</dd>", "<dt>Decided</dt><dd>1</dd>", "<dt>Withdrawn</dt><dd>0</dd>",
		"<dt>Decisions that ordered a reversal</dt><dd>1</dd>",
		"<dt>Past the response deadline with no response</dt><dd>0</dd>", "<dt>Past the decision target</dt><dd>0</dd>")
	for _, leak := range []string{"alice@example.org", "bob@example.org", "private statement text", "private rationale"} {
		if strings.Contains(strings.SplitN(p.Body, "dsp-h", 3)[1], leak) {
			t.Errorf("dispute overview exposed %q", leak)
		}
	}

	for _, m := range []*browser{alice, bob} {
		if r := m.get(b + "/admin/reports"); r.Status != 403 {
			t.Errorf("member status = %d", r.Status)
		}
	}

	// Silence decides nothing; it only ages the two open cases past their targets.
	w.env.Clock.Advance(120 * 24 * time.Hour)
	late := w.browser(t)
	late.login("admin@example.org")
	late.mustContain(late.get(b+"/admin/reports"), "<dt>Open</dt><dd>2</dd>",
		"<dt>Past the response deadline with no response</dt><dd>2</dd>", "<dt>Past the decision target</dt><dd>2</dd>")
}

// E20: a member of several networks sees, per network, their own role and
// balance in the picker; a single-network member goes straight to their
// network; nobody else's data appears.
func TestNetworkPickerShowsOwnRoleAndBalance(t *testing.T) {
	w := newWorld(t)
	harbor, _ := w.env.Network(w.alice, "harbor", nil)
	w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 1250)

	alice := w.browser(t)
	alice.login("alice@example.org")
	p := alice.get("/")
	alice.mustContain(p, `href="/n/town">`, `href="/n/`+harbor.Slug+`">`,
		"Your role: member", "Your role: administrator", "Your balance: −12.50", "Your balance: 0.00")
	for _, other := range []string{"bob@example.org", "admin@example.org"} {
		if strings.Contains(p.Body, other) {
			t.Errorf("picker exposed %q", other)
		}
	}

	bob := w.browser(t)
	bob.login("bob@example.org")
	if r := bob.get("/"); strings.TrimRight(r.URL, "/") != "/n/town" || strings.Contains(r.Body, "Your networks") {
		t.Fatalf("single-network member landed at %q", r.URL)
	}
}
