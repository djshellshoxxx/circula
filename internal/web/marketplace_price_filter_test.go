package web

import (
	"fmt"
	"html"
	"net/url"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

func priceFilterListing(w *world, actor domain.Actor, title string, price *int64) {
	testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, actor, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: title, Price: price, IdempotencyKey: w.env.Key(),
	}))
}

// E13: the listings page filters by an inclusive price range in the network's
// minor units; a bad range is explained and filters nothing.
func TestListingPriceFilter(t *testing.T) {
	w := newWorld(t)
	p := func(v int64) *int64 { return &v }
	priceFilterListing(w, w.bob, "Cheap thing", p(500))
	priceFilterListing(w, w.bob, "Middle thing", p(1500))
	priceFilterListing(w, w.bob, "Dear thing", p(5000))
	priceFilterListing(w, w.bob, "Open thing", nil)
	all := []string{"Cheap thing", "Middle thing", "Dear thing", "Open thing"}
	b := w.browser(t)
	b.login("alice@example.org")

	for _, tc := range []struct {
		name  string
		query url.Values
		want  []string
		err   string
	}{
		{"no limits", url.Values{}, all, ""},
		{"range", url.Values{"min_price": {"10"}, "max_price": {"20"}}, []string{"Middle thing"}, ""},
		{"inclusive lower", url.Values{"min_price": {"5.00"}}, []string{"Cheap thing", "Middle thing", "Dear thing"}, ""},
		{"inclusive upper", url.Values{"max_price": {"5"}}, []string{"Cheap thing"}, ""},
		{"zero is a limit", url.Values{"max_price": {"0"}}, nil, ""},
		{"not a number", url.Values{"min_price": {"abc"}}, all, "Price limits were not applied. Enter an amount with up to 2 decimal places"},
		{"too many decimals", url.Values{"max_price": {"1.234"}}, all, "Price limits were not applied. Enter an amount with up to 2 decimal places"},
		{"negative", url.Values{"min_price": {"-1"}}, all, "Price limits were not applied."},
		{"inverted", url.Values{"min_price": {"20"}, "max_price": {"10"}}, all, "The highest price must not be below the lowest price."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pg := b.get(w.base() + "/listings?" + tc.query.Encode())
			if pg.Status != 200 {
				t.Fatalf("status %d", pg.Status)
			}
			body := html.UnescapeString(pg.Body)
			for _, title := range all {
				want := false
				for _, x := range tc.want {
					want = want || x == title
				}
				if got := strings.Contains(body, title); got != want {
					t.Errorf("%q shown=%v, want %v", title, got, want)
				}
			}
			if tc.err != "" && !strings.Contains(body, tc.err) {
				t.Errorf("missing message %q", tc.err)
			}
			if tc.err == "" && strings.Contains(body, "Price limits were not applied") {
				t.Error("unexpected refusal text")
			}
		})
	}

	form := html.UnescapeString(b.get(w.base() + "/listings").Body)
	for _, want := range []string{`for="f-min_price"`, `name="min_price"`, `for="f-max_price"`, `name="max_price"`, `inputmode="decimal"`, "Lowest price", "Highest price"} {
		if !strings.Contains(form, want) {
			t.Errorf("filter form lacks %s", want)
		}
	}
}

// E13: a continuation keeps the validated price limits in canonical form and
// never drifts to rows outside them.
func TestListingPriceFilterPagination(t *testing.T) {
	w := newWorld(t)
	p := func(v int64) *int64 { return &v }
	priceFilterListing(w, w.bob, "Out of range cheap", p(100))
	priceFilterListing(w, w.bob, "Out of range dear", p(9000))
	var oldest string
	for i := 0; i < 51; i++ {
		title := fmt.Sprintf("In range %02d", i)
		if i == 0 {
			oldest = title
		}
		priceFilterListing(w, w.alice, title, p(1000))
	}
	b := w.browser(t)
	b.login("alice@example.org")
	first := b.get(w.base() + "/listings?" + url.Values{"min_price": {"5"}, "max_price": {" 20 "}}.Encode())
	m := nextLinkRe.FindStringSubmatch(first.Body)
	if m == nil {
		t.Fatal("first page omitted continuation")
	}
	next := html.UnescapeString(m[1])
	u, err := url.Parse(next)
	if err != nil {
		t.Fatal(err)
	}
	if u.Query().Get("min_price") != "5.00" || u.Query().Get("max_price") != "20.00" {
		t.Errorf("continuation lost canonical limits: %s", next)
	}
	second := html.UnescapeString(b.get(next).Body)
	if !strings.Contains(second, oldest) {
		t.Error("oldest in-range listing missing on continuation")
	}
	for _, other := range []string{"Out of range cheap", "Out of range dear"} {
		if strings.Contains(second, other) {
			t.Errorf("continuation shows %q outside the limits", other)
		}
	}
}
