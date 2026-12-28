package web

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

var revInputRe = regexp.MustCompile(`name="rev" value="([^"]+)"`)

func extractRev(t *testing.T, body string) string {
	t.Helper()
	m := revInputRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("missing hidden rev input in page:\n%s", snippet(body))
	}
	return m[1]
}

// TestTradingWorkflows_ListingDiscoveryToTrade verifies that offer and request
// listings link with matching trade directions, pre-fill counterparty/direction/
// price on /trades/new without leaking invalid or cross-network listings,
// display available credit capacity upfront, and offer clear recovery guidance
// when a proposal exceeds available credit.
func TestTradingWorkflows_ListingDiscoveryToTrade(t *testing.T) {
	w := newWorld(t)
	base := w.base()

	offerPrice := int64(2500)
	reqPrice := int64(1500)
	bobOffer := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.bob, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Bike tune-up", Description: "Brakes and gears", Price: &offerPrice, IdempotencyKey: w.env.Key(),
	}))
	bobReq := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.bob, w.net.ID, service.ListingInput{
		Type: domain.ListingRequest, Title: "Need piano lessons", Description: "Weekly beginner lessons", Price: &reqPrice, IdempotencyKey: w.env.Key(),
	}))
	bobPaused := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.bob, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Secret paused offer", Description: "Hidden", Price: &offerPrice, IdempotencyKey: w.env.Key(),
	}))
	paused := domain.ListingPaused
	testutil.Must(w.env.Svc.UpdateListing(w.env.Ctx, w.bob, w.net.ID, service.ListingUpdate{ListingID: bobPaused.ID, Status: &paused}))

	// Another network's listing must never leak into this network's propose form.
	otherAdmin := w.env.Person("otheradmin@example.org")
	otherNet, _ := w.env.Network(otherAdmin, "other", nil)
	otherListing := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, otherAdmin, otherNet.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Cross-network secret", Price: &offerPrice, IdempotencyKey: w.env.Key(),
	}))

	alice := w.browser(t)
	alice.login("alice@example.org")

	// 1. Listings page links both offer (direction=pay) and request (direction=request)
	// and links titles to the read-only listing detail view.
	listPg := alice.get(base + "/listings")
	if listPg.Status != http.StatusOK {
		t.Fatalf("GET listings status %d", listPg.Status)
	}
	alice.mustContain(listPg,
		`href="`+base+`/listings/`+bobOffer.ID+`">Bike tune-up</a>`,
		`href="`+base+`/listings/`+bobReq.ID+`">Need piano lessons</a>`,
		`href="`+base+`/trades/new?to=`+w.bobM.ID+`&listing=`+bobOffer.ID+`&direction=pay"`,
		`href="`+base+`/trades/new?to=`+w.bobM.ID+`&listing=`+bobReq.ID+`&direction=request"`,
	)

	// 2. Propose form for a REQUEST listing auto-fills counterparty, direction=request,
	// amount=15.00, shows listing context and Alice's Available Credit card, and completes end-to-end.
	reqForm := alice.get(base + "/trades/new?listing=" + bobReq.ID)
	if reqForm.Status != http.StatusOK {
		t.Fatalf("GET propose for request listing status %d", reqForm.Status)
	}
	alice.mustContain(reqForm,
		"Your available credit",
		"100.00 credits",
		"Proposing about this listing",
		"Need piano lessons",
		`value="`+w.bobM.ID+`" selected`,
		`value="request" checked`,
		`name="amount"`, `value="15.00"`,
	)
	reviewPg := alice.post(base+"/trades/new", reqForm, url.Values{
		"step":            {"review"},
		"counterparty_id": {w.bobM.ID},
		"direction":       {"request"},
		"amount":          {"15.00"},
		"listing_id":      {bobReq.ID},
		"note":            {"First lesson"},
	})
	if reviewPg.Status != http.StatusOK {
		t.Fatalf("review request listing trade status %d", reviewPg.Status)
	}
	alice.mustContain(reviewPg, "Related listing", "Need piano lessons", "pays you 15.00 credits")

	sentPg := alice.post(base+"/trades/new", reviewPg, url.Values{
		"step":            {"confirm"},
		"counterparty_id": {w.bobM.ID},
		"direction":       {"request"},
		"amount":          {"15.00"},
		"listing_id":      {bobReq.ID},
		"note":            {"First lesson"},
	})
	if sentPg.Status != http.StatusOK || !strings.HasPrefix(sentPg.URL, base+"/trades/") {
		t.Fatalf("confirm request listing trade failed: status %d url %s", sentPg.Status, sentPg.URL)
	}
	alice.mustContain(sentPg, "Related listing", "Need piano lessons", `href="`+base+`/listings/`+bobReq.ID+`"`)

	// 3. Offer listing auto-fills direction=pay and amount=25.00.
	offerForm := alice.get(base + "/trades/new?listing=" + bobOffer.ID)
	alice.mustContain(offerForm, "Bike tune-up", `value="pay" checked`, `value="25.00"`)

	// 4. Unknown, paused, and cross-network listing IDs never leak title or owner.
	for _, badID := range []string{"not-a-uuid", bobPaused.ID, otherListing.ID} {
		pg := alice.get(base + "/trades/new?listing=" + badID)
		if pg.Status != http.StatusOK {
			t.Fatalf("GET propose with bad listing %s status %d", badID, pg.Status)
		}
		for _, secret := range []string{"Secret paused offer", "Cross-network secret", "Proposing about this listing"} {
			if strings.Contains(html.UnescapeString(pg.Body), secret) {
				t.Errorf("bad listing %s leaked %q", badID, secret)
			}
		}
	}

	// 5. TooMuch review notice gives exact available credit and recovery options without disabling submit.
	tooMuch := alice.post(base+"/trades/new", offerForm, url.Values{
		"step":            {"review"},
		"counterparty_id": {w.bobM.ID},
		"direction":       {"pay"},
		"amount":          {"150.00"},
		"listing_id":      {bobOffer.ID},
	})
	if tooMuch.Status != http.StatusOK {
		t.Fatalf("tooMuch review status %d", tooMuch.Status)
	}
	alice.mustContain(tooMuch,
		"This is more than your available to spend (100.00).",
		"cancel a pending outgoing proposal",
		`href="`+base+`/trades"`,
		`name="step" value="confirm"`,
	)
	if probs := ux027CheckDisabledControls(tooMuch.Body); len(probs) > 0 {
		t.Errorf("TooMuch review rendered unexplained disabled controls: %v", probs)
	}
}

// TestTradingWorkflows_ListingDetailLifecycleAndConcurrency verifies the
// read-only listing detail view, quick POST pause/reactivate/archive actions,
// archived read-only enforcement, My Listings filter & empty states,
// listing_edit optimistic concurrency (409 on stale rev), and onboarding scan.
func TestTradingWorkflows_ListingDetailLifecycleAndConcurrency(t *testing.T) {
	w := newWorld(t)
	base := w.base()

	alice := w.browser(t)
	alice.login("alice@example.org")
	bob := w.browser(t)
	bob.login("bob@example.org")

	// Empty "My listings" shows distinct own-listings empty state while public listings keeps PER-021 wording.
	myEmpty := alice.get(base + "/listings?mine=1")
	alice.mustContain(myEmpty, "You have not published any listings yet.", `href="`+base+`/listings/new"`)
	allEmpty := alice.get(base + "/listings")
	alice.mustContain(allEmpty, "No listings to show. Offers and requests that members publish appear here.")

	price := int64(3200)
	l1 := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Sourdough bread", Description: "Fresh baked loaf", Price: &price, IdempotencyKey: w.env.Key(),
	}))
	l2 := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingInput{
		Type: domain.ListingRequest, Title: "Need ladder", Description: "", IdempotencyKey: w.env.Key(),
	}))

	// Bob sees Alice's active listing detail with Propose (direction=pay for offer, request for request) and Report.
	bobDetail := bob.get(base + "/listings/" + l1.ID)
	if bobDetail.Status != http.StatusOK {
		t.Fatalf("bob GET listing detail status %d", bobDetail.Status)
	}
	bob.mustContain(bobDetail,
		"Sourdough bread",
		"Fresh baked loaf",
		"32.00 credits",
		memberRef(w.aliceM.ID),
		`href="`+base+`/trades/new?to=`+w.aliceM.ID+`&listing=`+l1.ID+`&direction=pay"`,
		`href="`+base+`/report?type=listing&id=`+l1.ID+`"`,
	)
	if strings.Contains(bobDetail.Body, "/status") || strings.Contains(bobDetail.Body, "/edit") {
		t.Error("non-owner saw owner edit/status controls on listing detail")
	}

	bobReqDetail := bob.get(base + "/listings/" + l2.ID)
	bob.mustContain(bobReqDetail,
		"Need ladder",
		"Negotiable / no price listed",
		`href="`+base+`/trades/new?to=`+w.aliceM.ID+`&listing=`+l2.ID+`&direction=request"`,
	)

	// Alice sees owner controls and can Pause -> Reactivate -> Archive via quick status POST.
	ownerDetail := alice.get(base + "/listings/" + l1.ID)
	alice.mustContain(ownerDetail,
		`href="`+base+`/listings/`+l1.ID+`/edit"`,
		`action="`+base+`/listings/`+l1.ID+`/status"`,
		"Pause listing",
		"Archive listing",
	)
	rev1 := extractRev(t, ownerDetail.Body)

	// Pause via quick POST.
	pausedPg := alice.post(base+"/listings/"+l1.ID+"/status", ownerDetail, url.Values{"status": {"paused"}, "rev": {rev1}})
	if pausedPg.Status != http.StatusOK {
		t.Fatalf("pause listing status %d", pausedPg.Status)
	}
	alice.mustContain(pausedPg, "Listing paused.", "Reactivate listing", "Archive listing")

	// Bob can no longer view the paused listing (404).
	if hidden := bob.get(base + "/listings/" + l1.ID); hidden.Status != http.StatusNotFound {
		t.Fatalf("bob GET paused listing status = %d, want 404", hidden.Status)
	}

	// Stale revision on quick status POST returns 409 Conflict and changes nothing.
	staleStatus := alice.post(base+"/listings/"+l1.ID+"/status", ownerDetail, url.Values{"status": {"active"}, "rev": {rev1}})
	if staleStatus.Status != http.StatusConflict {
		t.Fatalf("stale rev status POST got %d, want 409", staleStatus.Status)
	}
	alice.mustContain(staleStatus, "changed in another tab or session")
	if got := testutil.Must(w.env.Svc.GetListing(w.env.Ctx, w.alice, w.net.ID, l1.ID)); got.Status != domain.ListingPaused {
		t.Fatalf("stale rev mutated listing status to %s", got.Status)
	}

	// My Listings filter bar filters by status and search cleanly.
	pausedMine := alice.get(base + "/listings?mine=1&status=paused")
	alice.mustContain(pausedMine, "Sourdough bread")
	if strings.Contains(html.UnescapeString(pausedMine.Body), "Need ladder") {
		t.Error("status=paused filter included active listing")
	}
	archivedEmpty := alice.get(base + "/listings?mine=1&status=archived")
	alice.mustContain(archivedEmpty, "No listings match this filter.", `href="`+base+`/listings?mine=1"`)

	// Concurrent edit on listing_edit returns 409 Conflict when hidden rev is stale.
	editTab1 := alice.get(base + "/listings/" + l1.ID + "/edit")
	editRev1 := extractRev(t, editTab1.Body)
	// Intervening edit via service (or second tab).
	newTitle := "Sourdough bread (updated)"
	testutil.Must(w.env.Svc.UpdateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingUpdate{ListingID: l1.ID, Title: &newTitle}))
	conflictEdit := alice.post(base+"/listings/"+l1.ID+"/edit", editTab1, url.Values{
		"title": {"Tab 1 overwrite"}, "description": {"Tab 1"}, "status": {"paused"}, "rev": {editRev1},
	})
	if conflictEdit.Status != http.StatusConflict {
		t.Fatalf("concurrent listing edit status = %d, want 409", conflictEdit.Status)
	}
	alice.mustContain(conflictEdit, "changed in another tab or session")
	if got := testutil.Must(w.env.Svc.GetListing(w.env.Ctx, w.alice, w.net.ID, l1.ID)); got.Title != newTitle {
		t.Fatalf("concurrent edit overwrote title: got %q, want %q", got.Title, newTitle)
	}

	// Reactivate then Archive via quick POST.
	freshDetail := alice.get(base + "/listings/" + l1.ID)
	rev2 := extractRev(t, freshDetail.Body)
	reactPg := alice.post(base+"/listings/"+l1.ID+"/status", freshDetail, url.Values{"status": {"active"}, "rev": {rev2}})
	alice.mustContain(reactPg, "Listing reactivated.")

	freshDetail2 := alice.get(base + "/listings/" + l1.ID)
	rev3 := extractRev(t, freshDetail2.Body)
	archPg := alice.post(base+"/listings/"+l1.ID+"/status", freshDetail2, url.Values{"status": {"archived"}, "rev": {rev3}})
	alice.mustContain(archPg, "Listing archived.", "This listing is archived and cannot be edited.")
	if strings.Contains(archPg.Body, `/listings/`+l1.ID+`/edit`) || strings.Contains(archPg.Body, `/listings/`+l1.ID+`/status`) {
		t.Error("archived listing detail still rendered edit or status action controls")
	}

	// Archived listing has no Edit link in My Listings, and /edit shows read-only archived notice.
	minePg := alice.get(base + "/listings?mine=1")
	if strings.Contains(minePg.Body, `/listings/`+l1.ID+`/edit`) {
		t.Error("My Listings rendered Edit link on an archived listing")
	}
	alice.mustContain(minePg, `/listings/`+l2.ID+`/edit`)
	archEdit := alice.get(base + "/listings/" + l1.ID + "/edit")
	if archEdit.Status != http.StatusOK {
		t.Fatalf("GET archived edit page status %d", archEdit.Status)
	}
	alice.mustContain(archEdit, "This listing is archived and cannot be edited.", `href="`+base+`/listings?mine=1"`)
	if strings.Contains(archEdit.Body, `<button type="submit">Save</button>`) {
		t.Error("archived listing edit page still rendered Save form")
	}
}

// TestTradingWorkflows_OnboardingScansPast50PausedListings ensures that having
// more than 50 paused/archived listings never hides an older active listing from
// the E03 onboarding checklist.
func TestTradingWorkflows_OnboardingScansPast50PausedListings(t *testing.T) {
	w := newWorld(t)
	// Create 1 active listing first (oldest).
	testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Oldest active offer", IdempotencyKey: w.env.Key(),
	}))
	paused := domain.ListingPaused
	for i := 0; i < 55; i++ {
		w.env.Clock.Advance(time.Millisecond)
		l := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingInput{
			Type: domain.ListingOffer, Title: fmt.Sprintf("Paused item %02d", i), IdempotencyKey: w.env.Key(),
		}))
		testutil.Must(w.env.Svc.UpdateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingUpdate{ListingID: l.ID, Status: &paused}))
	}

	alice := w.browser(t)
	alice.login("alice@example.org")
	dash := alice.get(w.base())
	if dash.Status != http.StatusOK {
		t.Fatalf("dashboard status %d", dash.Status)
	}
	// Only 2 steps should remain "To do:" (trade + recovery codes), NOT 3.
	if got := strings.Count(html.UnescapeString(dash.Body), "To do:"); got != 2 {
		t.Fatalf("onboarding open steps = %d, want 2 (active listing behind 55 paused ones was missed)", got)
	}
}

// TestTradingWorkflows_ProfileListingActions verifies own-profile status tags,
// Edit link omission on archived listings, Publish CTA, and per-listing View +
// direction-aware Propose links on another member's profile.
func TestTradingWorkflows_ProfileListingActions(t *testing.T) {
	w := newWorld(t)
	base := w.base()

	offer := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.bob, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Carpentry help", IdempotencyKey: w.env.Key(),
	}))
	req := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.bob, w.net.ID, service.ListingInput{
		Type: domain.ListingRequest, Title: "Looking for tutoring", IdempotencyKey: w.env.Key(),
	}))
	arch := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.bob, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Old archived offer", IdempotencyKey: w.env.Key(),
	}))
	archived := domain.ListingArchived
	testutil.Must(w.env.Svc.UpdateListing(w.env.Ctx, w.bob, w.net.ID, service.ListingUpdate{ListingID: arch.ID, Status: &archived}))

	// Bob views own profile: sees status tags, Edit on active, NO Edit on archived, Publish CTA.
	bob := w.browser(t)
	bob.login("bob@example.org")
	selfPg := bob.get(base + "/members/" + w.bobM.ID)
	if selfPg.Status != http.StatusOK {
		t.Fatalf("self profile status %d", selfPg.Status)
	}
	bob.mustContain(selfPg,
		`href="`+base+`/listings/new"`,
		`class="tag">active</span>`,
		`class="tag">archived</span>`,
		`href="`+base+`/listings/`+offer.ID+`"`,
		`href="`+base+`/listings/`+offer.ID+`/edit"`,
	)
	if strings.Contains(selfPg.Body, `/listings/`+arch.ID+`/edit`) {
		t.Error("own profile rendered Edit link for an archived listing")
	}

	// Alice views Bob's profile: sees View and direction-matched Propose links for active offer and request.
	alice := w.browser(t)
	alice.login("alice@example.org")
	otherPg := alice.get(base + "/members/" + w.bobM.ID)
	if otherPg.Status != http.StatusOK {
		t.Fatalf("other profile status %d", otherPg.Status)
	}
	alice.mustContain(otherPg,
		`href="`+base+`/listings/`+offer.ID+`"`,
		`href="`+base+`/trades/new?to=`+w.bobM.ID+`&listing=`+offer.ID+`&direction=pay"`,
		`href="`+base+`/listings/`+req.ID+`"`,
		`href="`+base+`/trades/new?to=`+w.bobM.ID+`&listing=`+req.ID+`&direction=request"`,
	)
	if strings.Contains(html.UnescapeString(otherPg.Body), "Old archived offer") {
		t.Error("other member saw archived listing on profile")
	}
}

// TestTradingWorkflows_TradesAndHistoryPaginationAndPending ensures that open
// proposals are never buried behind 50+ completed trades on /trades, and exact
// multiples of 50 do not produce dead Next links on /trades or /history.
func TestTradingWorkflows_TradesAndHistoryPaginationAndPending(t *testing.T) {
	w := newWorld(t)
	base := w.base()

	// Create 1 oldest incoming pending proposal (Bob -> Alice) and 1 oldest outgoing (Alice -> Bob).
	incoming := testutil.Must(w.env.Svc.ProposeTransaction(w.env.Ctx, w.bob, w.net.ID, service.ProposeInput{
		CounterpartyID: w.aliceM.ID, Direction: service.ProposerPays, Amount: 100, Note: "Oldest incoming", IdempotencyKey: w.env.Key(),
	}))
	w.env.Clock.Advance(time.Millisecond)
	outgoing := testutil.Must(w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bobM.ID, Direction: service.ProposerPays, Amount: 100, Note: "Oldest outgoing", IdempotencyKey: w.env.Key(),
	}))

	// Create 48 completed trades (total 50 transactions: 2 pending + 48 completed).
	for i := 0; i < 48; i++ {
		w.env.Clock.Advance(time.Millisecond)
		w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 10)
	}

	alice := w.browser(t)
	alice.login("alice@example.org")

	// With exactly 50 total transactions, neither /trades nor /history may render a dead Next link.
	trades50 := alice.get(base + "/trades")
	if nextLinkRe.MatchString(trades50.Body) {
		t.Error("/trades rendered a dead Next link on an exact page of 50")
	}
	hist50 := alice.get(base + "/history")
	if nextLinkRe.MatchString(hist50.Body) {
		t.Error("/history rendered a dead Next link on an exact page of 50")
	}

	// Add 5 more completed trades so there are 55 total transactions (53 completed, pushing old proposals past page 1 of ListTransactions).
	for i := 0; i < 5; i++ {
		w.env.Clock.Advance(time.Millisecond)
		w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 10)
	}

	trades55 := alice.get(base + "/trades")
	alice.mustContain(trades55,
		`href="`+base+`/trades/`+incoming.ID+`"`,
		`href="`+base+`/trades/`+outgoing.ID+`"`,
	)
	if !nextLinkRe.MatchString(trades55.Body) {
		t.Error("/trades omitted Next link when 55 transactions exist")
	}
	// Even when filtering past trades by status=completed, open proposals remain visible.
	tradesFiltered := alice.get(base + "/trades?status=completed")
	alice.mustContain(tradesFiltered,
		`href="`+base+`/trades/`+incoming.ID+`"`,
		`href="`+base+`/trades/`+outgoing.ID+`"`,
	)
	hist55 := alice.get(base + "/history")
	if !nextLinkRe.MatchString(hist55.Body) {
		t.Error("/history omitted Next link when 55 transactions exist")
	}
}

// TestTradingWorkflows_TradeDetailContextAndDisputeErrors verifies related
// listing display, dispute deadline display & expiry gating on trade_detail,
// and accurate refusal copy when disputing an already-disputed trade vs an
// expired dispute window.
func TestTradingWorkflows_TradeDetailContextAndDisputeErrors(t *testing.T) {
	w := newWorld(t)
	base := w.base()

	price := int64(400)
	listing := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.bob, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Knife sharpening", Price: &price, IdempotencyKey: w.env.Key(),
	}))
	prop := testutil.Must(w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bobM.ID, Direction: service.ProposerPays, Amount: price, ListingID: listing.ID, IdempotencyKey: w.env.Key(),
	}))
	done := testutil.Must(w.env.Svc.AcceptTransaction(w.env.Ctx, w.bob, w.net.ID, service.TxRef{TxID: prop.ID, IdempotencyKey: w.env.Key()}))

	alice := w.browser(t)
	alice.login("alice@example.org")

	// 1. Completed trade within dispute window shows related listing, dispute deadline, and Raise a dispute link.
	detail := alice.get(base + "/trades/" + done.ID)
	if detail.Status != http.StatusOK {
		t.Fatalf("GET trade detail status %d", detail.Status)
	}
	alice.mustContain(detail,
		"Related listing",
		`href="`+base+`/listings/`+listing.ID+`">Knife sharpening</a>`,
		"Dispute window closes",
		`href="`+base+`/trades/`+done.ID+`/dispute">Raise a dispute</a>`,
	)

	// 2. Duplicate dispute attempt BEFORE deadline must NOT falsely blame the future dispute deadline.
	disputeForm := alice.get(base + "/trades/" + done.ID + "/dispute")
	testutil.Must(w.env.Svc.OpenDispute(w.env.Ctx, w.bob, w.net.ID, service.OpenDisputeInput{
		TxID: done.ID, Category: "quality", Statement: "Bob disputed first", IdempotencyKey: w.env.Key(),
	}))
	dupPost := alice.post(base+"/trades/"+done.ID+"/dispute", disputeForm, url.Values{
		"step":      {"confirm"},
		"category":  {"quality"},
		"statement": {"Alice second dispute"},
	})
	if dupPost.Status != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate dispute POST status = %d, want 422", dupPost.Status)
	}
	if strings.Contains(html.UnescapeString(dupPost.Body), "on or before its dispute deadline") {
		t.Errorf("duplicate dispute falsely blamed a future dispute deadline:\n%s", snippet(dupPost.Body))
	}
	alice.mustContain(dupPost, "A dispute is open.")

	// 3. Second completed trade after dispute window passes: hides Raise a dispute, shows WhyNot,
	// and direct POST to /dispute reports the expired dispute deadline.
	done2 := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 300)
	w.env.Clock.Advance(time.Duration(w.net.Policy.DisputeWindowDays+1) * 24 * time.Hour)
	alice.login("alice@example.org")
	form2 := alice.get(base + "/trades/" + done2.ID + "/dispute")

	expiredDetail := alice.get(base + "/trades/" + done2.ID)
	if expiredDetail.Status != http.StatusOK {
		t.Fatalf("GET expired trade detail status %d", expiredDetail.Status)
	}
	if strings.Contains(expiredDetail.Body, `/trades/`+done2.ID+`/dispute`) {
		t.Error("trade detail still showed Raise a dispute link after dispute window closed")
	}
	alice.mustContain(expiredDetail, "Dispute window closes", "The dispute window for this trade has closed")

	expiredPost := alice.post(base+"/trades/"+done2.ID+"/dispute", form2, url.Values{
		"step":      {"confirm"},
		"category":  {"quality"},
		"statement": {"Too late"},
	})
	if expiredPost.Status != http.StatusUnprocessableEntity {
		t.Fatalf("expired dispute POST status = %d, want 422", expiredPost.Status)
	}
	alice.mustContain(expiredPost, "on or before its dispute deadline")
}
