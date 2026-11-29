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

// UX-021, UX-047: the real create/edit paths retain a field-associated refusal,
// entered values, and unchanged storage when the service rejects a title.
func TestListingTitleValidationCatalogueHTTP(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")
	l := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Original title", Description: "Original description", IdempotencyKey: w.env.Key(),
	}))
	const description = "Retain literal <em> & 100%"
	for _, action := range []string{"create", "edit"} {
		for _, title := range []struct{ name, value string }{
			{"blank", "   "},
			{"over limit in runes", strings.Repeat("界", 121)},
		} {
			t.Run(action+"/"+title.name, func(t *testing.T) {
				path := w.base() + "/listings/new"
				if action == "edit" {
					path = w.base() + "/listings/" + l.ID + "/edit"
				}
				form := b.get(path)
				if form.Status != http.StatusOK {
					t.Fatalf("form status %d", form.Status)
				}
				invalid := b.post(path, form, url.Values{
					"type": {"offer"}, "title": {title.value}, "description": {description},
					"price": {"1.25"}, "status": {"paused"},
				})
				if invalid.Status != http.StatusUnprocessableEntity {
					t.Fatalf("invalid title status %d: %s", invalid.Status, snippet(invalid.Body))
				}
				wantAll(t, "listing refusal", invalid.Body,
					"Not saved. Fix the problems below. Nothing changed.",
					"Title: must be 1 to 120 characters. Check the value and try again.",
					`href="#f-title"`, `id="e-title"`, `aria-invalid="true"`, `aria-describedby="e-title"`,
					`name="title" type="text" value="`+html.EscapeString(title.value)+`"`,
					html.EscapeString(description), `name="price" type="text" value="1.25"`)
				if action == "edit" {
					wantAll(t, "listing edit refusal", invalid.Body, `value="paused" selected`)
				}
				if strings.Contains(invalid.Body, "Retain literal <em>") {
					t.Fatal("retained description became markup")
				}
				stored := testutil.Must(w.env.Svc.ListListings(w.env.Ctx, w.alice, w.net.ID,
					service.ListingQuery{MemberID: w.aliceM.ID}))
				if len(stored) != 1 || !reflect.DeepEqual(stored[0], l) {
					t.Fatalf("failed %s changed listing storage: %#v", action, stored)
				}
			})
		}
	}
}

// UX-047: only the exact known field/detail pair is application-authored text.
// Unknown details remain literal, including similar wording and markup characters.
func TestListingTitleValidationDetailFallbacks(t *testing.T) {
	for _, f := range []domain.FieldError{
		{Field: "title", Detail: "must be 1 to 120 characters"},
		{Field: "description", Detail: "must be 1 to 120 characters"},
		{Field: "title", Detail: "must be 1 to 120 characters <em> & 100%"},
		{Field: "title", Detail: "must be 1 to 121 characters"},
		{Field: "title", Detail: "must be 1 to 120 characters "},
	} {
		if got := fieldDetail(f); got != f.Detail {
			t.Errorf("%q/%q changed wording: %q", f.Field, f.Detail, got)
		}
	}
}
