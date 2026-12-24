package api_test

import (
	"fmt"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

type listingPageResp struct {
	Data []struct {
		ID         string  `json:"id"`
		Title      string  `json:"title"`
		PriceMinor *string `json:"price_minor"`
	} `json:"data"`
	NextCursor *string `json:"next_cursor"`
}

func seedPricedListing(w *world, actor domain.Actor, kind domain.ListingType, title string, price *int64) *domain.Listing {
	w.t.Helper()
	return testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, actor, w.net.ID, service.ListingInput{
		Type: kind, Title: title, Price: price, IdempotencyKey: w.key(),
	}))
}

// E13 / SEC-004: GET /api/v1/listings supports inclusive min_price_minor and
// max_price_minor filters, rejects malformed or inverted bounds with 400
// invalid-query, binds cursors to the filter, and mutates zero DB state.
func TestListingPriceFilterAPI(t *testing.T) {
	w := newWorld(t)
	p := func(v int64) *int64 { return &v }
	seedPricedListing(w, w.bob, domain.ListingOffer, "Cheap item", p(500))
	seedPricedListing(w, w.bob, domain.ListingOffer, "Middle item", p(1500))
	seedPricedListing(w, w.bob, domain.ListingRequest, "Dear request", p(5000))
	seedPricedListing(w, w.bob, domain.ListingOffer, "Unpriced item", nil)

	snapBefore := testutil.Snapshot(t, w.env.Store.DB())

	for _, tc := range []struct {
		name  string
		query string
		want  []string
	}{
		{"no bounds", "", []string{"Unpriced item", "Dear request", "Middle item", "Cheap item"}},
		{"range inclusive", "min_price_minor=500&max_price_minor=1500", []string{"Middle item", "Cheap item"}},
		{"min only excludes unpriced", "min_price_minor=1500", []string{"Dear request", "Middle item"}},
		{"max only excludes unpriced", "max_price_minor=500", []string{"Cheap item"}},
		{"zero upper bound matches none", "max_price_minor=0", nil},
		{"zero lower bound excludes unpriced", "min_price_minor=0", []string{"Dear request", "Middle item", "Cheap item"}},
		{"combined with kind", "kind=request&min_price_minor=1000&max_price_minor=6000", []string{"Dear request"}},
		{"combined with member_id and q", "member_id=" + w.bobM.ID + "&q=Middle&min_price_minor=1500&max_price_minor=1500", []string{"Middle item"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := "/listings"
			if tc.query != "" {
				path += "?" + tc.query
			}
			rec := w.get(w.aliceT, path)
			wantStatus(t, rec, 200)
			got := decode[listingPageResp](t, rec)
			if len(got.Data) != len(tc.want) {
				t.Fatalf("GET %s returned %d items (%+v), want %d (%v)", path, len(got.Data), got.Data, len(tc.want), tc.want)
			}
			for i, wantTitle := range tc.want {
				if got.Data[i].Title != wantTitle {
					t.Errorf("item[%d] = %q, want %q", i, got.Data[i].Title, wantTitle)
				}
			}
		})
	}

	// Malformed, negative, non-canonical, empty, repeated, and inverted bounds return 400 invalid-query.
	for _, bad := range []string{
		"min_price_minor=-1",
		"max_price_minor=-500",
		"min_price_minor=abc",
		"max_price_minor=12.50",
		"min_price_minor=01",
		"max_price_minor=00",
		"min_price_minor=",
		"max_price_minor=",
		"min_price_minor=100&min_price_minor=200",
		"max_price_minor=100&max_price_minor=200",
		"min_price_minor=99999999999999999999",
		"min_price_minor=2000&max_price_minor=1000",
	} {
		t.Run("invalid/"+bad, func(t *testing.T) {
			wantProblem(t, w.get(w.aliceT, "/listings?"+bad), 400, "invalid-query")
		})
	}

	// SEC-004: read-only filter requests never mutate ledger, audit, or listing state.
	snapAfter := testutil.Snapshot(t, w.env.Store.DB())
	if !reflect.DeepEqual(snapBefore, snapAfter) {
		t.Fatalf("GET /api/v1/listings price filter changed DB state: before=%+v after=%+v", snapBefore, snapAfter)
	}
}

func TestListingPriceFilterAPIPaginationCursorBinding(t *testing.T) {
	w := newWorld(t)
	p := func(v int64) *int64 { return &v }
	seedPricedListing(w, w.bob, domain.ListingOffer, "Too cheap", p(100))
	seedPricedListing(w, w.bob, domain.ListingOffer, "Too dear", p(9000))
	for i := 0; i < 4; i++ {
		w.env.Clock.Advance(time.Millisecond)
		seedPricedListing(w, w.bob, domain.ListingOffer, fmt.Sprintf("In range %d", i), p(1000))
	}

	rec1 := w.get(w.aliceT, "/listings?min_price_minor=500&max_price_minor=2000&limit=2")
	wantStatus(t, rec1, 200)
	pg1 := decode[listingPageResp](t, rec1)
	if len(pg1.Data) != 2 || pg1.NextCursor == nil {
		t.Fatalf("page 1 = %+v", pg1)
	}

	// Cursor bound to min_price_minor=500&max_price_minor=2000 cannot be replayed with altered bounds.
	cur := url.QueryEscape(*pg1.NextCursor)
	wantProblem(t, w.get(w.aliceT, "/listings?min_price_minor=600&max_price_minor=2000&limit=2&cursor="+cur), 400, "invalid-cursor")
	wantProblem(t, w.get(w.aliceT, "/listings?limit=2&cursor="+cur), 400, "invalid-cursor")

	// Valid continuation returns remaining 2 in-range items and ends cleanly.
	rec2 := w.get(w.aliceT, "/listings?min_price_minor=500&max_price_minor=2000&limit=2&cursor="+cur)
	wantStatus(t, rec2, 200)
	pg2 := decode[listingPageResp](t, rec2)
	if len(pg2.Data) != 2 || pg2.NextCursor != nil {
		t.Fatalf("page 2 = %+v", pg2)
	}
	for _, it := range append(pg1.Data, pg2.Data...) {
		if it.Title == "Too cheap" || it.Title == "Too dear" {
			t.Errorf("pagination leaked out-of-range item %q", it.Title)
		}
	}
}
