package web

import (
	"html"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// FR-022, UX-022: an edit refusal retains the listing's immutable kind from
// storage. The actual form omits type, and a forged type cannot change its label.
func TestListingEditRefusalKeepsStoredType(t *testing.T) {
	for _, typ := range []domain.ListingType{domain.ListingOffer, domain.ListingRequest} {
		t.Run(string(typ), func(t *testing.T) {
			w := newWorld(t)
			b := w.browser(t)
			b.login("alice@example.org")
			listing := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingInput{
				Type: typ, Title: "Original title", Description: "Original description", IdempotencyKey: w.env.Key(),
			}))
			path := w.base() + "/listings/" + listing.ID + "/edit"
			label, forged := "Offer", "request"
			if typ == domain.ListingRequest {
				label, forged = "Request", "offer"
			}
			form := b.get(path)
			if strings.Contains(form.Body, `name="type"`) {
				t.Fatal("edit form must not make the listing kind editable")
			}
			for _, field := range []string{"price", "title"} {
				for _, typeInput := range []string{"", forged} {
					t.Run(field+"/type="+typeInput, func(t *testing.T) {
						const description = "Retain <em> & 100%"
						values := url.Values{"title": {"Retained title"}, "description": {description}, "price": {"1.25"}, "status": {"paused"}}
						if typeInput != "" {
							values.Set("type", typeInput)
						}
						if field == "price" {
							values.Set("price", "not a price")
						} else {
							values.Set("title", "")
						}
						bad := b.post(path, form, values)
						if bad.Status != http.StatusUnprocessableEntity {
							t.Fatalf("refusal status %d: %s", bad.Status, snippet(bad.Body))
						}
						wantAll(t, "immutable listing kind", bad.Body, `<strong>`+label+`</strong>`,
							`href="#f-`+field+`"`, `id="e-`+field+`"`, html.EscapeString(description), `value="paused" selected`)
						stored := testutil.Must(w.env.Svc.GetListing(w.env.Ctx, w.alice, w.net.ID, listing.ID))
						if !reflect.DeepEqual(stored, listing) {
							t.Fatal("refused edit changed stored listing")
						}
					})
				}
			}
			done := b.post(path, form, url.Values{"type": {forged}, "title": {"Corrected title"}, "description": {"Corrected description"}, "price": {"1.25"}, "status": {"paused"}})
			if done.Status != http.StatusOK {
				t.Fatalf("corrected listing status %d: %s", done.Status, snippet(done.Body))
			}
			stored := testutil.Must(w.env.Svc.GetListing(w.env.Ctx, w.alice, w.net.ID, listing.ID))
			if stored.Type != typ || stored.Title != "Corrected title" || stored.Status != domain.ListingPaused {
				t.Fatalf("corrected listing changed immutable kind or lost edits: %#v", stored)
			}
		})
	}
}
