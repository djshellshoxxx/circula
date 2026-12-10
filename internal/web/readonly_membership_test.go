package web

import (
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// PER-001, PER-021, FR-021: suspended and departed members keep read access to
// dashboard, trades, history, disputes and rules, while action-only proposal and
// listing creation affordances are hidden and GET/POST routes fail closed with 403.
func TestReadOnlyMembershipBlocksProposalsAndListingCreation(t *testing.T) {
	w := newWorld(t)
	b := w.base()

	// Seed one existing trade so trades/history/detail render real content for
	// suspended and departed states, and verify active member actions work first.
	tx, err := w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         250,
		IdempotencyKey: w.env.Key(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.env.Svc.AcceptTransaction(w.env.Ctx, w.bob, w.net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: w.env.Key()}); err != nil {
		t.Fatal(err)
	}

	al := w.browser(t)
	al.login("alice@example.org")
	activeHome := al.get(b)
	if activeHome.Status != 200 || !strings.Contains(activeHome.Body, `href="`+b+`/trades/new"`) {
		t.Fatalf("active dashboard missing propose link: status=%d", activeHome.Status)
	}

	checkReadOnly := func(t *testing.T, label string) {
		t.Helper()
		home := al.get(b)
		if home.Status != 200 {
			t.Fatalf("%s home status = %d", label, home.Status)
		}
		if strings.Contains(home.Body, b+"/trades/new") {
			t.Errorf("%s dashboard exposed propose link", label)
		}
		al.mustContain(home, `href="`+b+`/history"`)

		for _, readPath := range []string{b + "/trades", b + "/trades/" + tx.ID, b + "/history", b + "/disputes", b + "/policy"} {
			pg := al.get(readPath)
			if pg.Status != 200 {
				t.Errorf("%s GET %s status = %d, want 200", label, readPath, pg.Status)
			}
		}
		trades := al.get(b + "/trades")
		if strings.Contains(trades.Body, b+"/trades/new") {
			t.Errorf("%s trades page exposed propose link", label)
		}

		before := testutil.Snapshot(t, w.env.Store.DB())

		// Direct GET to proposal and listing creation routes must refuse 403 without rendering forms.
		for _, blockedPath := range []string{b + "/trades/new", b + "/trades/new?to=" + w.bobM.ID, b + "/listings/new"} {
			pg := al.get(blockedPath)
			if pg.Status != 403 {
				t.Errorf("%s GET %s status = %d, want 403", label, blockedPath, pg.Status)
			}
			for _, formMarker := range []string{`id="f-amount"`, `id="f-counterparty_id"`, `id="f-title"`, `id="f-price"`} {
				if strings.Contains(pg.Body, formMarker) {
					t.Errorf("%s GET %s leaked form control %s", label, blockedPath, formMarker)
				}
			}
		}

		// Direct POST (including malformed amount/price that would otherwise return 422)
		// must fail closed with 403 and mutate zero state.
		for _, post := range []struct {
			path string
			vals url.Values
		}{
			{b + "/trades/new", url.Values{"step": {"review"}, "counterparty_id": {w.bobM.ID}, "direction": {"pay"}, "amount": {"not-a-number"}}},
			{b + "/trades/new", url.Values{"step": {"confirm"}, "counterparty_id": {w.bobM.ID}, "direction": {"pay"}, "amount": {"1.00"}}},
			{b + "/listings/new", url.Values{"type": {"offer"}, "title": {"Test"}, "price": {"not-a-price"}}},
			{b + "/listings/new", url.Values{"type": {"offer"}, "title": {"Valid item"}, "description": {"desc"}, "price": {"2.00"}}},
		} {
			res := al.post(post.path, home, post.vals)
			if res.Status != 403 {
				t.Errorf("%s POST %s (%v) status = %d, want 403", label, post.path, post.vals, res.Status)
			}
		}

		after := testutil.Snapshot(t, w.env.Store.DB())
		if changed := before.Changed(after); len(changed) > 0 {
			t.Fatalf("%s refused GET/POST modified database: %v", label, changed)
		}
	}

	if err := w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "paused for review"); err != nil {
		t.Fatal(err)
	}
	t.Run("suspended member", func(t *testing.T) {
		checkReadOnly(t, "suspended")
	})

	if err := w.env.Svc.RestoreMember(w.env.Ctx, w.admin, w.net.ID, w.aliceM.ID, "restored"); err != nil {
		t.Fatal(err)
	}
	t.Run("restored member regains creation", func(t *testing.T) {
		home := al.get(b)
		if home.Status != 200 || !strings.Contains(home.Body, b+"/trades/new") {
			t.Fatalf("restored dashboard missing propose link: status=%d", home.Status)
		}
		if p := al.get(b + "/trades/new"); p.Status != 200 {
			t.Fatalf("restored GET /trades/new status = %d", p.Status)
		}
		if p := al.get(b + "/listings/new"); p.Status != 200 {
			t.Fatalf("restored GET /listings/new status = %d", p.Status)
		}
	})

	if _, err := w.env.Svc.DepartMember(w.env.Ctx, w.alice, w.net.ID, service.DepartInput{MemberID: w.aliceM.ID, Reason: "leaving"}); err != nil {
		t.Fatal(err)
	}
	t.Run("departed member", func(t *testing.T) {
		checkReadOnly(t, "departed")
	})
}
