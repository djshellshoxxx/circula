package web

import (
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// PER-001, PER-021, FR-021: suspended and departed members keep read access to
// dashboard, trades, history, disputes and rules, while action-only proposal,
// listing, accept and dispute-creation affordances fail closed with 403.
func TestReadOnlyMembershipBlocksProposalsAndListingCreation(t *testing.T) {
	w := newWorld(t)
	b := w.base()

	// Seed one completed trade, one active listing owned by alice, and one
	// open incoming trade proposal so read-only checks cover all routes.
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
	listing, err := w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingInput{
		Type:           domain.ListingOffer,
		Title:          "Alice tools",
		Description:    "Hand tools",
		IdempotencyKey: w.env.Key(),
	})
	if err != nil {
		t.Fatal(err)
	}
	bobListing, err := w.env.Svc.CreateListing(w.env.Ctx, w.bob, w.net.ID, service.ListingInput{
		Type:           domain.ListingOffer,
		Title:          "Bob bike",
		Description:    "City bike",
		IdempotencyKey: w.env.Key(),
	})
	if err != nil {
		t.Fatal(err)
	}
	pend, err := w.env.Svc.ProposeTransaction(w.env.Ctx, w.bob, w.net.ID, service.ProposeInput{
		CounterpartyID: w.aliceM.ID,
		Direction:      service.ProposerPays,
		Amount:         100,
		IdempotencyKey: w.env.Key(),
	})
	if err != nil {
		t.Fatal(err)
	}

	al := w.browser(t)
	al.login("alice@example.org")
	activeHome := al.get(b)
	if activeHome.Status != 200 || !strings.Contains(activeHome.Body, `href="`+b+`/trades/new"`) {
		t.Fatalf("active dashboard missing propose link: status=%d", activeHome.Status)
	}
	if activeListings := al.get(b + "/listings"); activeListings.Status != 200 {
		t.Fatalf("active listings status = %d", activeListings.Status)
	} else {
		al.mustContain(activeListings, b+"/listings/"+listing.ID+"/edit", b+"/listings/new", "/report?type=listing&amp;id="+bobListing.ID)
	}
	if activeDir := al.get(b + "/directory"); activeDir.Status != 200 {
		t.Fatalf("active directory status = %d", activeDir.Status)
	} else {
		al.mustContain(activeDir, b+"/trades/new?to="+w.bobM.ID)
	}

	checkReadOnly := func(t *testing.T, label, pendID string) {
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
		for _, pagePath := range []string{b + "/listings", b + "/listings?mine=1", b + "/directory"} {
			pg := al.get(pagePath)
			switch pg.Status {
			case 200:
				for _, hidden := range []string{b + "/trades/new", b + "/listings/new", b + "/listings/" + listing.ID + "/edit", "/report?type=listing"} {
					if strings.Contains(pg.Body, hidden) {
						t.Errorf("%s GET %s exposed action link %q", label, pagePath, hidden)
					}
				}
			case 403:
			default:
				t.Errorf("%s GET %s status = %d, want 200 or 403", label, pagePath, pg.Status)
			}
		}

		before := testutil.Snapshot(t, w.env.Store.DB())

		// Direct GET to action-only routes must refuse 403 without rendering forms.
		blockedGets := []string{
			b + "/trades/new",
			b + "/trades/new?to=" + w.bobM.ID,
			b + "/listings/new",
			b + "/listings/" + listing.ID + "/edit",
			b + "/trades/" + tx.ID + "/dispute",
		}
		if pendID != "" {
			blockedGets = append(blockedGets, b+"/trades/"+pendID+"/accept")
		}
		for _, blockedPath := range blockedGets {
			pg := al.get(blockedPath)
			if pg.Status != 403 {
				t.Errorf("%s GET %s status = %d, want 403", label, blockedPath, pg.Status)
			}
			for _, formMarker := range []string{`id="f-amount"`, `id="f-counterparty_id"`, `id="f-title"`, `id="f-price"`, `id="f-statement"`} {
				if strings.Contains(pg.Body, formMarker) {
					t.Errorf("%s GET %s leaked form control %s", label, blockedPath, formMarker)
				}
			}
		}

		// Direct POST (including malformed amount/price or review step)
		// must fail closed with 403 and mutate zero state.
		posts := []struct {
			path string
			vals url.Values
		}{
			{b + "/trades/new", url.Values{"step": {"review"}, "counterparty_id": {w.bobM.ID}, "direction": {"pay"}, "amount": {"not-a-number"}}},
			{b + "/trades/new", url.Values{"step": {"confirm"}, "counterparty_id": {w.bobM.ID}, "direction": {"pay"}, "amount": {"1.00"}}},
			{b + "/listings/new", url.Values{"type": {"offer"}, "title": {"Test"}, "price": {"not-a-price"}}},
			{b + "/listings/new", url.Values{"type": {"offer"}, "title": {"Valid item"}, "description": {"desc"}, "price": {"2.00"}}},
			{b + "/listings/" + listing.ID + "/edit", url.Values{"title": {"Blocked edit"}, "status": {"active"}}},
			{b + "/trades/" + tx.ID + "/dispute", url.Values{"step": {"review"}, "category": {"not_delivered"}, "statement": {"not delivered"}}},
			{b + "/trades/" + tx.ID + "/dispute", url.Values{"step": {"confirm"}, "category": {"not_delivered"}, "statement": {"not delivered"}}},
		}
		if pendID != "" {
			posts = append(posts, struct {
				path string
				vals url.Values
			}{b + "/trades/" + pendID + "/accept", url.Values{}})
		}
		for _, post := range posts {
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
		checkReadOnly(t, "suspended", pend.ID)
		if dec := al.get(b + "/trades/" + pend.ID + "/decline"); dec.Status != 200 {
			t.Fatalf("suspended GET /trades/%s/decline status = %d, want 200", pend.ID, dec.Status)
		}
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

	if _, err := w.env.Svc.DeclineTransaction(w.env.Ctx, w.alice, w.net.ID, service.TxRef{TxID: pend.ID, IdempotencyKey: w.env.Key()}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.env.Svc.DepartMember(w.env.Ctx, w.alice, w.net.ID, service.DepartInput{MemberID: w.aliceM.ID, Reason: "leaving"}); err != nil {
		t.Fatal(err)
	}
	t.Run("departed member", func(t *testing.T) {
		checkReadOnly(t, "departed", "")
	})
}
