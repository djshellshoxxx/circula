package web

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// Check the actual control, its label and its referenced hint, rather than
// accepting an unrelated inputmode or label elsewhere in the rendered page.
func checkMoneyControlAcceptance(t *testing.T, p *pg, name, label, hint, value string, required, invalid bool) {
	t.Helper()
	id := "f-" + name
	controls := regexp.MustCompile(`<input\b[^>]*\bid="`+regexp.QuoteMeta(id)+`"[^>]*>`).FindAllString(p.Body, -1)
	if len(controls) != 1 {
		t.Fatalf("%s: want one amount control, got %d", name, len(controls))
	}
	control := controls[0]
	for key, want := range map[string]string{"id": id, "name": name, "type": "text", "inputmode": "decimal", "value": value} {
		if got := html.UnescapeString(attr(control, key)); got != want {
			t.Errorf("%s %s=%q, want %q", name, key, got, want)
		}
	}
	if got := regexp.MustCompile(`\srequired(?:\s|>)`).MatchString(control); got != required {
		t.Errorf("%s required=%v, want %v", name, got, required)
	}
	for _, text := range []struct{ pattern, want string }{
		{`<label\b[^>]*\bfor="` + regexp.QuoteMeta(id) + `"[^>]*>(.*?)</label>`, label},
		{`<p\b[^>]*\bid="h-` + regexp.QuoteMeta(name) + `"[^>]*>(.*?)</p>`, hint},
	} {
		matches := regexp.MustCompile(text.pattern).FindAllStringSubmatch(p.Body, -1)
		if len(matches) != 1 || strings.TrimSpace(html.UnescapeString(matches[0][1])) != text.want || text.want == "" {
			t.Errorf("%s: want one associated nonempty text %q, got %v", name, text.want, matches)
		}
	}
	describedBy := "h-" + name
	if invalid {
		describedBy += " e-" + name
		if attr(control, "aria-invalid") != "true" || !strings.Contains(p.Body, `href="#`+id+`"`) || !strings.Contains(p.Body, `id="e-`+name+`"`) {
			t.Errorf("%s refusal lost the actual control's error association", name)
		}
	} else if attr(control, "aria-invalid") != "" || strings.Contains(p.Body, `id="e-`+name+`"`) {
		t.Errorf("%s fresh control gained an error", name)
	}
	if got := attr(control, "aria-describedby"); got != describedBy {
		t.Errorf("%s aria-describedby=%q, want %q", name, got, describedBy)
	}
}

// UX-023/022: setup's two money fields keep their numeric keyboard, labelled
// format hints and exact values through real precision refusals. Snapshot omits
// only sessions, api_tokens and person_activity, as documented by testutil.
func TestSetupMoneyControlAcceptanceHTTP(t *testing.T) {
	for _, tc := range []struct{ decimals, excess, valid, zero, correction string }{
		{"0", "1.1", "1250", "0", "up to 0 decimal places, for example 1250."},
		{"1", "1.11", "125.0", "0.0", "up to 1 decimal place, for example 125.0."},
		{"2", "1.111", "12.50", "0.00", "up to 2 decimal places, for example 12.50."},
		{"4", "1.11111", "0.1250", "0.0000", "up to 4 decimal places, for example 0.1250."},
	} {
		t.Run(tc.decimals, func(t *testing.T) {
			w := newWorld(t)
			b := w.browser(t)
			b.login("alice@example.org")
			form := b.get("/setup")
			if form.Status != http.StatusOK {
				t.Fatalf("setup form status %d", form.Status)
			}
			fields := []struct{ name, label, hint, errorLabel string }{
				{"default_credit_limit", "Default credit limit per member", "How far below zero a member's balance may go. Amount in credits, using the decimal places chosen above.", "Default credit limit"},
				{"signup_grant", "Sign-up grant", "Credits given to each new member. Amount in credits, using the decimal places chosen above. Use 0 for none.", "Sign-up grant"},
			}
			checkForms(t, "/setup", form)
			for _, field := range fields {
				checkMoneyControlAcceptance(t, form, field.name, field.label, field.hint, "0.00", true, false)
			}
			values := setupVals("", "money-controls-"+tc.decimals)
			values.Set("decimals", tc.decimals)
			for _, input := range []string{tc.excess, `invalid <amount&"`} {
				values.Set("default_credit_limit", input)
				values.Set("signup_grant", input)
				before := testutil.Snapshot(t, w.env.Store.DB())
				refused := b.post("/setup", form, values)
				if refused.Status != http.StatusUnprocessableEntity {
					t.Fatalf("setup %s at precision %s: status %d", input, tc.decimals, refused.Status)
				}
				checkForms(t, "/setup", refused)
				b.mustContain(refused, `<option value="`+tc.decimals+`" selected>`)
				for _, field := range fields {
					checkMoneyControlAcceptance(t, refused, field.name, field.label, field.hint, input, true, true)
					correction := field.errorLabel + ": enter a number with " + tc.correction
					if strings.Count(refused.Body, correction) != 2 {
						t.Errorf("%s: want selected-precision correction in summary and inline error", field.name)
					}
					if !strings.Contains(refused.Body, `value="`+html.EscapeString(input)+`"`) {
						t.Errorf("%s value was not retained as escaped attribute text", field.name)
					}
				}
				if changed := before.Changed(testutil.Snapshot(t, w.env.Store.DB())); len(changed) != 0 {
					t.Fatalf("refused setup changed nonvolatile storage: %v", changed)
				}
				if hasNetwork(w, values.Get("slug")) {
					t.Fatal("refused setup created a network")
				}
				form = refused
			}
			values.Set("default_credit_limit", tc.valid)
			values.Set("signup_grant", tc.zero)
			done := b.post("/setup", form, values)
			if done.Status != http.StatusOK || done.URL != "/n/"+values.Get("slug")+"/" {
				t.Fatalf("corrected setup status %d %s: %s", done.Status, done.URL, snippet(done.Body))
			}
			info := testutil.Must(w.env.Svc.NetworkBySlug(w.env.Ctx, values.Get("slug")))
			network := testutil.Must(w.env.Svc.GetNetwork(w.env.Ctx, w.alice, info.ID))
			if network.Policy.DefaultCreditLimit != 1250 || network.Policy.SignupGrant != 0 || domain.FormatAmount(1250, network.Policy.Decimals) != tc.valid {
				t.Fatalf("setup correction did not persist exact selected-scale minor units: %#v", network.Policy)
			}
		})
	}
}

// UX-023/022: create and edit expose the same optional decimal price control.
// Refused prices preserve escaped input and nonvolatile storage; a correction
// stores int64 minor units, while an empty price creates/removes no price.
func TestListingMoneyControlAcceptanceHTTP(t *testing.T) {
	w := newWorld(t)
	b := w.browser(t)
	b.login("alice@example.org")
	originalPrice := int64(500)
	original := testutil.Must(w.env.Svc.CreateListing(w.env.Ctx, w.alice, w.net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Original priced listing", Price: &originalPrice, IdempotencyKey: w.env.Key(),
	}))
	for _, action := range []string{"create", "edit"} {
		t.Run(action, func(t *testing.T) {
			path := w.base() + "/listings/new"
			hint := "Amount in credits, up to the network's decimal places. Leave empty if open to offers."
			freshValue := ""
			if action == "edit" {
				path = w.base() + "/listings/" + original.ID + "/edit"
				hint, freshValue = "Amount in credits, up to the network's decimal places. Empty removes the price.", "5.00"
			}
			form := b.get(path)
			if form.Status != http.StatusOK {
				t.Fatalf("listing form status %d", form.Status)
			}
			checkForms(t, path, form)
			checkMoneyControlAcceptance(t, form, "price", "Price (optional)", hint, freshValue, false, false)
			title := "Corrected " + action + " <em> & 100%"
			const description = "Retain literal <strong> & 100%"
			values := url.Values{"type": {"offer"}, "title": {title}, "description": {description}, "status": {"paused"}}
			for _, input := range []string{"1.234", `invalid <price&"`, "0.00"} {
				values.Set("price", input)
				before := testutil.Snapshot(t, w.env.Store.DB())
				refused := b.post(path, form, values)
				if refused.Status != http.StatusUnprocessableEntity {
					t.Fatalf("%s price %q: status %d", action, input, refused.Status)
				}
				checkForms(t, path, refused)
				checkMoneyControlAcceptance(t, refused, "price", "Price (optional)", hint, input, false, true)
				correction := "Price: enter a positive amount with up to 2 decimal places, for example 12.50."
				if strings.Count(refused.Body, correction) != 2 {
					t.Error("price correction must name the network's precision in summary and inline error")
				}
				for _, retained := range []string{`value="` + html.EscapeString(input) + `"`, html.EscapeString(title), html.EscapeString(description)} {
					if !strings.Contains(refused.Body, retained) {
						t.Errorf("refusal lost escaped value %q", retained)
					}
				}
				if strings.Contains(refused.Body, "<em>") || strings.Contains(refused.Body, "<strong> & 100%") {
					t.Fatal("retained member text became markup")
				}
				if action == "edit" {
					b.mustContain(refused, `value="paused" selected`)
				}
				if changed := before.Changed(testutil.Snapshot(t, w.env.Store.DB())); len(changed) != 0 {
					t.Fatalf("refused %s changed nonvolatile storage: %v", action, changed)
				}
				form = refused
			}
			values.Set("price", "1.25")
			done := b.post(path, form, values)
			if done.Status != http.StatusOK || done.URL != w.base()+"/listings" {
				t.Fatalf("corrected %s status %d %s: %s", action, done.Status, done.URL, snippet(done.Body))
			}
			stored := testutil.Must(w.env.Svc.ListListings(w.env.Ctx, w.alice, w.net.ID, service.ListingQuery{MemberID: w.aliceM.ID}))
			matches := 0
			for _, listing := range stored {
				if listing.Title == title {
					matches++
					if listing.Price == nil || *listing.Price != 125 || listing.Description != description {
						t.Fatalf("corrected listing lost exact price or retained content: %#v", listing)
					}
				}
			}
			if matches != 1 {
				t.Fatalf("corrected %s matched %d stored listings, want one", action, matches)
			}

			// Optional empty input is distinct from the refused numeric zero.
			form = b.get(path)
			values.Del("idem") // A separate create must use the fresh form's idempotency key.
			values.Set("price", "")
			values.Set("title", "Unpriced "+action)
			done = b.post(path, form, values)
			if done.Status != http.StatusOK || done.URL != w.base()+"/listings" {
				t.Fatalf("empty optional price status %d %s", done.Status, done.URL)
			}
			stored = testutil.Must(w.env.Svc.ListListings(w.env.Ctx, w.alice, w.net.ID, service.ListingQuery{MemberID: w.aliceM.ID}))
			matches = 0
			for _, listing := range stored {
				if listing.Title == "Unpriced "+action {
					matches++
					if listing.Price != nil {
						t.Fatalf("empty optional price stored a number: %v", *listing.Price)
					}
				}
			}
			if matches != 1 {
				t.Fatalf("optional %s matched %d stored listings, want one", action, matches)
			}
		})
	}
}
